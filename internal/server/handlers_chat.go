package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"time"

	"github.com/r0si/sovereign/internal/db"
	"gorm.io/gorm"
)

// Operator chat is engagement-scoped: a channel belongs to exactly one
// tenant/engagement pair, and every read is checked through the same tenant
// scope as the rest of the operator API. The client never chooses the
// sender, kind or tenant — those come from the authenticated context.

const (
	chatHistoryDefaultLimit = 50
	chatHistoryMaxLimit     = 200
	chatSearchScanCap       = 2000
	chatCustomChannelMax    = 50
)

var (
	chatSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
)

// chatDB avoids passing a nil context into GORM from bare test servers.
func chatDB(s *Server) *gorm.DB {
	if s == nil || s.db == nil {
		return nil
	}
	if s.ctx == nil {
		return s.db.WithContext(context.Background())
	}
	return s.db.WithContext(s.ctx)
}

type chatChannelSpec struct {
	Name string
	Slug string
	Kind string
}

var chatSystemChannels = []chatChannelSpec{
	{Name: "General", Slug: "general", Kind: "general"},
	{Name: "Approvals", Slug: "approvals", Kind: "approvals"},
	{Name: "System", Slug: "system", Kind: "system"},
}

// ensureChatChannelsFor creates the three built-in rooms once. A tenant 0
// engagement of nil is the legacy scope used by the migration.
func ensureChatChannelsFor(database *gorm.DB, tenantID uint, engagementID *uint, creator string) error {
	if database == nil {
		return errors.New("no database for chat channels")
	}
	return database.Transaction(func(tx *gorm.DB) error {
		for _, spec := range chatSystemChannels {
			var channel db.ChatChannel
			query := tx.Where("tenant_id = ? AND slug = ?", tenantID, spec.Slug)
			if engagementID == nil {
				query = query.Where("engagement_id IS NULL")
			} else {
				query = query.Where("engagement_id = ?", *engagementID)
			}
			attrs := db.ChatChannel{
				TenantID:     tenantID,
				EngagementID: engagementID,
				Name:         spec.Name,
				Slug:         spec.Slug,
				Kind:         spec.Kind,
				CreatedBy:    creator,
			}
			if err := query.FirstOrCreate(&channel, attrs).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// ensureChatChannels is called after an engagement is created (and once for
// existing engagements at migration time). It is idempotent, so a retry after
// a partial failure does not duplicate rooms.
func ensureChatChannels(database *gorm.DB, tenantID uint, engagementID uint, creator string) error {
	if engagementID == 0 {
		return errors.New("engagement id is required")
	}
	return ensureChatChannelsFor(database, tenantID, &engagementID, creator)
}

// migrateLegacyChatMessages backfills pre-engagement rows into the tenant 0
// general room. Raw SQL avoids re-running the ChatMessage encryption hook on
// rows that are already encrypted at rest.
func migrateLegacyChatMessages(database *gorm.DB) error {
	if err := ensureChatChannelsFor(database, 0, nil, "system"); err != nil {
		return err
	}
	var general db.ChatChannel
	if err := database.Where("tenant_id = 0 AND engagement_id IS NULL AND slug = ?", "general").First(&general).Error; err != nil {
		return err
	}
	return database.Exec(`UPDATE chat_messages SET tenant_id = 0, engagement_id = NULL, channel_id = ?,
		kind = CASE WHEN kind IS NULL OR kind = '' THEN 'user' ELSE kind END
		WHERE channel_id IS NULL OR channel_id = 0`, general.ID).Error
}

func findChatChannelBySlug(database *gorm.DB, tenantID, engagementID uint, slug string) (db.ChatChannel, error) {
	var channel db.ChatChannel
	query := database.Where("tenant_id = ? AND slug = ?", tenantID, slug)
	if engagementID == 0 {
		query = query.Where("engagement_id IS NULL")
	} else {
		query = query.Where("engagement_id = ?", engagementID)
	}
	err := query.First(&channel).Error
	return channel, err
}

// postSystemChat inserts a system/approval card WITHOUT broadcasting: callers
// on a Server should use postSystemChatToTenant instead. Approval cards are
// keyed by (task_id, kind) so re-delivering the same approval never stacks
// duplicate cards in the channel. The message body is never logged.
func postSystemChat(database *gorm.DB, tenantID, engagementID uint, kind, message string, taskID *uint, metadata string) (*db.ChatMessage, error) {
	if database == nil {
		return nil, errors.New("no database for system chat")
	}
	if kind != "system" && kind != "approval" {
		return nil, fmt.Errorf("invalid system chat kind %q", kind)
	}
	if len(message) > MaxChatMessageBytes {
		return nil, fmt.Errorf("system chat message too long (max %d bytes)", MaxChatMessageBytes)
	}
	if kind == "approval" && taskID == nil {
		return nil, errors.New("approval chat requires a task id")
	}
	var engagementIDValue *uint
	if engagementID != 0 {
		engagementIDValue = &engagementID
	}
	slug := "system"
	if kind == "approval" {
		slug = "approvals"
	}
	channel, err := findChatChannelBySlug(database, tenantID, engagementID, slug)
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		// Main normally calls ensureChatChannels at creation; the fallback
		// keeps system posts from failing on engagements created before chat.
		if err := ensureChatChannelsFor(database, tenantID, engagementIDValue, "system"); err != nil {
			return nil, err
		}
		channel, err = findChatChannelBySlug(database, tenantID, engagementID, slug)
		if err != nil {
			return nil, err
		}
	}

	if kind == "approval" && taskID != nil {
		var existing db.ChatMessage
		err := database.Where("tenant_id = ? AND channel_id = ? AND kind = ? AND task_id = ?", tenantID, channel.ID, kind, *taskID).
			First(&existing).Error
		if err == nil {
			existing.Message = message
			existing.Metadata = metadata
			// Save runs the encryption hook on the plaintext body.
			if err := database.Save(&existing).Error; err != nil {
				return nil, err
			}
			return &existing, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
	}

	entry := db.ChatMessage{
		TenantID:     tenantID,
		EngagementID: engagementIDValue,
		ChannelID:    &channel.ID,
		Username:     "system",
		Message:      message,
		Kind:         kind,
		TaskID:       taskID,
		Metadata:     metadata,
		CreatedAt:    time.Now().UTC(),
	}
	if err := database.Create(&entry).Error; err != nil {
		return nil, err
	}
	// Ids only: the body may contain task parameters and must never enter the audit trail.
	slog.Info("chat_system_message", "kind", kind, "tenant_id", tenantID,
		"engagement_id", engagementID, "channel_id", channel.ID, "message_id", entry.ID, "task_id", taskID)
	return &entry, nil
}

// postSystemChatToTenant is the Server-facing wrapper: persist the card, then
// fan out the plaintext frame to exactly the tenant that owns the engagement.
func (s *Server) postSystemChatToTenant(tenantID, engagementID uint, kind, message string, taskID *uint, metadata string) error {
	if s == nil || s.db == nil {
		return errors.New("no database for system chat")
	}
	entry, err := postSystemChat(s.db, tenantID, engagementID, kind, message, taskID, metadata)
	if err != nil {
		return err
	}
	channelSlug := "system"
	if kind == "approval" {
		channelSlug = "approvals"
	}
	frame := map[string]interface{}{
		"type":          "chat",
		"id":            entry.ID,
		"tenant_id":     entry.TenantID,
		"engagement_id": engagementID,
		"channel_id":    *entry.ChannelID,
		"channel_slug":  channelSlug,
		"user_id":       entry.UserID,
		"kind":          entry.Kind,
		"message":       message,
		"task_id":       entry.TaskID,
		"metadata":      metadata,
		"username":      entry.Username,
		"created_at":    entry.CreatedAt.UTC().Format(time.RFC3339),
	}
	if taskID != nil {
		frame["task_id"] = *taskID
	}
	if payload, ok := marshalJSONSafe(frame); ok {
		s.broadcastToTenantID(payload, tenantID, true)
	}
	return nil
}
