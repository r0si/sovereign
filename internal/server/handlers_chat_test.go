package server

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	forgecrypto "github.com/r0si/sovereign/internal/crypto"
	"github.com/r0si/sovereign/internal/db"
	"github.com/r0si/sovereign/internal/server/middleware"
)

type chatChannelViewResult struct {
	ID          uint `json:"id"`
	UnreadCount int  `json:"unread_count"`
	Muted       bool `json:"muted"`
}

// chatTestFixtures builds two tenants, each with one engagement and its three
// built-in rooms, plus operators whose roles/tenants mirror the auth middleware.
// The list/send handlers that once used it are gone; the system-chat and
// legacy-backfill tests still build their data through it.
type chatTestFixtures struct {
	s     *Server
	users map[string]db.User
	engs  map[uint]db.Engagement
	chans map[uint]map[string]db.ChatChannel
}

func newChatTestFixtures(t *testing.T) *chatTestFixtures {
	forgecrypto.InitLootEncryption(tenantVisibilityMasterHex)
	t.Helper()
	s := mustTenantServer(t)
	f := &chatTestFixtures{s: s, users: map[string]db.User{}, engs: map[uint]db.Engagement{}, chans: map[uint]map[string]db.ChatChannel{}}
	for _, u := range []db.User{
		{Username: "op1", TenantID: 1, Role: db.RoleAdmin, IsActive: true},
		{Username: "op2", TenantID: 2, Role: db.RoleAdmin, IsActive: true},
		{Username: "legacy", TenantID: 0, Role: db.RoleAdmin, IsActive: true},
		{Username: "viewer1", TenantID: 1, Role: "user", IsActive: true},
		{Username: "owner1", TenantID: 1, Role: "user", IsActive: true},
		{Username: "flood", TenantID: 1, Role: db.RoleAdmin, IsActive: true},
	} {
		if err := s.db.Create(&u).Error; err != nil {
			t.Fatalf("seed user %s: %v", u.Username, err)
		}
		f.users[u.Username] = u
	}
	now := time.Now().UTC()
	for _, e := range []db.Engagement{
		{TenantID: 1, Name: "eng-one", CreatedBy: "owner1", StartsAt: now, EndsAt: now.Add(time.Hour)},
		{TenantID: 2, Name: "eng-two", CreatedBy: "op2", StartsAt: now, EndsAt: now.Add(time.Hour)},
	} {
		if err := s.db.Create(&e).Error; err != nil {
			t.Fatalf("seed engagement: %v", err)
		}
		if err := ensureChatChannels(s.db, e.TenantID, e.ID, e.CreatedBy); err != nil {
			t.Fatalf("ensure channels: %v", err)
		}
		f.engs[e.TenantID] = e
		f.chans[e.TenantID] = map[string]db.ChatChannel{}
		for _, slug := range []string{"general", "approvals", "system"} {
			ch, err := findChatChannelBySlug(s.db, e.TenantID, e.ID, slug)
			if err != nil {
				t.Fatalf("find %s: %v", slug, err)
			}
			f.chans[e.TenantID][slug] = ch
		}
	}
	resetChatRateLimiter()
	return f
}

func (f *chatTestFixtures) ctx(t *testing.T, username, method, target, body string) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	user, ok := f.users[username]
	if !ok {
		t.Fatalf("unknown chat test user %q", username)
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(method, target, strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("user", username)
	c.Set("user_id", user.ID)
	c.Set("user_role", user.Role)
	c.Set(middleware.TenantIDContextKey, user.TenantID)
	// Gin's test context does not route, so bind /chat/channels/:id/... by hand.
	parts := strings.Split(target, "/")
	if len(parts) >= 4 && parts[1] == "chat" && parts[2] == "channels" {
		if id, err := strconv.ParseUint(parts[3], 10, 64); err == nil {
			c.Params = gin.Params{{Key: "id", Value: strconv.FormatUint(id, 10)}}
		}
	}
	return c, w
}

func TestApprovalChatUpsertAndTenantFanout(t *testing.T) {
	f := newChatTestFixtures(t)
	eng := f.engs[1]
	taskID := uint(77)
	summary := "task 77 | cred_check | host-1"
	metadata := `{"task_id":77,"type":"cred_check"}`
	if _, err := postSystemChat(f.s.db, 1, eng.ID, "approval", summary, &taskID, metadata); err != nil {
		t.Fatalf("post approval: %v", err)
	}
	if _, err := postSystemChat(f.s.db, 1, eng.ID, "approval", "changed-"+summary, &taskID, `{"task_id":77,"status":"approved"}`); err != nil {
		t.Fatalf("repost approval: %v", err)
	}
	var approvals []db.ChatMessage
	if err := f.s.db.Where("kind = ? AND task_id = ?", "approval", taskID).Find(&approvals).Error; err != nil {
		t.Fatalf("query approvals: %v", err)
	}
	if len(approvals) != 1 {
		t.Fatalf("approval cards = %d, want 1", len(approvals))
	}
	if approvals[0].Message != "changed-"+summary || !strings.Contains(approvals[0].Metadata, "approved") {
		t.Fatalf("approval not refreshed: %+v", approvals[0])
	}
	ch, err := findChatChannelBySlug(f.s.db, 1, eng.ID, "approvals")
	if err != nil || approvals[0].ChannelID == nil || *approvals[0].ChannelID != ch.ID {
		t.Fatalf("approval channel = %+v (%v), want %d", approvals[0].ChannelID, err, ch.ID)
	}
	var raw string
	if err := f.s.db.Raw("SELECT message FROM chat_messages WHERE id = ?", approvals[0].ID).Scan(&raw).Error; err != nil {
		t.Fatalf("raw approval: %v", err)
	}
	if !strings.HasPrefix(raw, "FC2ENC:") {
		t.Fatalf("approval body stored in plaintext: %q", raw)
	}

	// A chat frame must reach only legacy and the owning tenant, both on /ws.
	clients := map[*websocket.Conn]*wsClientConn{}
	queues := map[uint]chan []byte{}
	for _, tid := range []uint{0, 1, 2} {
		conn := &websocket.Conn{}
		queues[tid] = make(chan []byte, 4)
		clients[conn] = &wsClientConn{conn: conn, tenantID: tid, ch: queues[tid], done: make(chan struct{})}
	}
	f.s.wsMutex.Lock()
	f.s.wsClients = clients
	f.s.wsMutex.Unlock()
	if err := f.s.postSystemChatToTenant(1, eng.ID, "system", "engagement window warning", nil, `{}`); err != nil {
		t.Fatalf("broadcast system chat: %v", err)
	}
	for _, tid := range []uint{0, 1} {
		select {
		case frame := <-queues[tid]:
			var decoded map[string]interface{}
			if err := json.Unmarshal(frame, &decoded); err != nil {
				t.Fatalf("frame decode: %v", err)
			}
			if decoded["type"] != "chat" || decoded["tenant_id"] != float64(1) ||
				decoded["engagement_id"] != float64(eng.ID) || decoded["channel_slug"] != "system" ||
				decoded["id"] == nil || decoded["channel_id"] == nil || decoded["metadata"] == nil {
				t.Fatalf("unexpected frame: %s", frame)
			}
			if !strings.Contains(fmt.Sprint(decoded["message"]), "engagement window warning") {
				t.Fatalf("frame carries ciphertext or wrong body: %s", frame)
			}
		case <-time.After(time.Second):
			t.Fatalf("tenant %d did not receive chat frame", tid)
		}
	}
	select {
	case frame := <-queues[2]:
		t.Fatalf("foreign tenant received chat frame: %s", frame)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestChatLegacyBackfillIsIdempotent(t *testing.T) {
	s := mustTenantServer(t)
	database := s.db
	if err := database.Exec(`INSERT INTO chat_messages (username, message, kind, created_at) VALUES (?, ?, ?, ?)`,
		"legacy", "FC2ENC:old", "user", time.Now().UTC()).Error; err != nil {
		t.Fatalf("seed legacy row: %v", err)
	}
	if err := migrateLegacyChatMessages(database); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := migrateLegacyChatMessages(database); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	var rows []db.ChatMessage
	if err := database.Where("username = ?", "legacy").Find(&rows).Error; err != nil {
		t.Fatalf("query backfilled rows: %v", err)
	}
	if len(rows) != 1 || rows[0].ChannelID == nil || rows[0].TenantID != 0 {
		t.Fatalf("backfill = %+v", rows)
	}
	var raw string
	if err := database.Raw("SELECT message FROM chat_messages WHERE id = ?", rows[0].ID).Scan(&raw).Error; err != nil {
		t.Fatalf("raw: %v", err)
	}
	if raw != "FC2ENC:old" {
		t.Fatalf("migration re-encrypted stored message: %q", raw)
	}
	var general int64
	if err := database.Model(&db.ChatChannel{}).Where("tenant_id = 0 AND engagement_id IS NULL AND slug = ?", "general").Count(&general).Error; err != nil || general != 1 {
		t.Fatalf("legacy general channels = %d (%v)", general, err)
	}
}
