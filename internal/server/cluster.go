package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lib/pq"

	"github.com/gin-gonic/gin"
)

// ── Multi-node / HA ────────────────────────────────────────────────────────
//
// One deployment may run several teamserver processes against the same
// PostgreSQL database (one leader + read-only followers). Three guarantees
// make that safe, and each is enforced where the failure would otherwise be
// silent:
//
//  1. LEADERSHIP. Exactly one node owns background work that must not run
//     twice (certificate renewal, scheduled automation, one-shot dispatch,
//     backups). It is a PostgreSQL session advisory lock held on a dedicated
//     connection, so the lock disappears the instant that connection dies and
//     a crashed leader cannot wedge the cluster. Followers retry.
//
//  2. WRITE GATE. A follower refuses operator mutations with 503 rather than
//     letting two nodes write divergent state. Beacon ingestion is exempt: any
//     node may process a beacon, because the implant must reach whichever node
//     its transport lands on.
//
//  3. FAN-OUT. Operator WebSocket frames are published with PostgreSQL
//     LISTEN/NOTIFY so a socket held by node A still sees an event raised by
//     node B. A frame that fits in the 8000-byte NOTIFY payload travels inside
//     it; a larger one (a screen frame) is spilled to a small table and the
//     notification carries only its row id. Without this the console would show
//     whichever half of the fleet happened to connect to its own node.
//
// All three are inert for a single node (cluster.enabled=false): no extra
// connection, no LISTEN socket, no schema dependency beyond one unused table.

const (
	// clusterLeaderLockID is a stable 64-bit advisory-lock key. Any number
	// works as long as every node uses the same one; it is derived from the
	// product name so it cannot collide with an application that picked a
	// small number.
	clusterLeaderLockID int64 = 0x536F766572656967 // "Sovereig"

	// clusterLeaderRetry is how often a follower retries the lock, and how
	// often the leader pings its connection. Short enough that failover is
	// measured in seconds, long enough that a partitioned follower costs one
	// query per interval.
	clusterLeaderRetry = 5 * time.Second

	// clusterNotifyChannel is the PostgreSQL NOTIFY channel carrying operator
	// WebSocket frames between nodes.
	clusterNotifyChannel = "sovereign_ws_fanout"

	// clusterMaxNotifyBytes is the largest frame that fits in a single NOTIFY.
	// PostgreSQL caps the payload at 8000 bytes; 7 KiB leaves room for the JSON
	// envelope (node id, kind, agent id) that wraps the message.
	clusterMaxNotifyBytes = 7 << 10

	// clusterRelayTTL drops frames a node never drained (a follower that was
	// down). A node offline longer than this reconnects and resyncs from the
	// operator snapshot, so stale frames are worse than none.
	clusterRelayTTL = 5 * time.Minute

	// clusterElectionQueryTimeout bounds one lock attempt so a hung database
	// cannot stall the election goroutine forever.
	clusterElectionQueryTimeout = 10 * time.Second
)

// clusterState is the process-local view of the cluster.
type clusterState struct {
	enabled bool

	// leader is true only while this process holds the advisory lock.
	leader atomic.Bool

	// lockConn is the dedicated connection that owns the advisory lock. It is
	// intentionally NOT taken from the GORM pool: returning a pooled
	// connection would release the session lock. Closing it (or the process
	// dying) releases the lock server-side.
	lockConn *sql.Conn

	// nodeID identifies this process in logs and in relay rows so a node does
	// not deliver its own frame twice.
	nodeID string

	mu     sync.Mutex
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// clusterEnabled reports whether multi-node mode is on.
func (s *Server) clusterEnabled() bool {
	return s != nil && s.cluster != nil && s.cluster.enabled
}

// isLeader reports whether this node currently owns leader-only work. A
// non-clustered deployment is always the leader (it is the only node).
func (s *Server) isLeader() bool {
	if s == nil || s.cluster == nil || !s.cluster.enabled {
		return true
	}
	return s.cluster.leader.Load()
}

// startCluster starts the election loop and the fan-out relay. Safe to call
// when disabled: it returns immediately.
func (s *Server) startCluster() {
	if s == nil || s.cluster == nil || !s.cluster.enabled {
		return
	}
	if s.db == nil {
		slog.Error("Cluster mode enabled but the database is unavailable; refusing to elect a leader")
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	s.cluster.mu.Lock()
	s.cluster.cancel = cancel
	s.cluster.mu.Unlock()

	s.cluster.wg.Add(1)
	go func() {
		defer s.cluster.wg.Done()
		defer func() {
			if r := recover(); r != nil {
				slog.Error("recovered from panic in cluster election", "err", r, "stack", string(debug.Stack()))
			}
		}()
		s.clusterElectionLoop(ctx)
	}()

	s.cluster.wg.Add(1)
	go func() {
		defer s.cluster.wg.Done()
		defer func() {
			if r := recover(); r != nil {
				slog.Error("recovered from panic in cluster relay", "err", r, "stack", string(debug.Stack()))
			}
		}()
		s.clusterRelayLoop(ctx)
	}()
}

// stopCluster cancels the loops and releases the advisory lock.
func (s *Server) stopCluster() {
	if s == nil || s.cluster == nil {
		return
	}
	s.cluster.mu.Lock()
	cancel := s.cluster.cancel
	s.cluster.cancel = nil
	s.cluster.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	s.cluster.wg.Wait()

	s.cluster.mu.Lock()
	if s.cluster.lockConn != nil {
		// Closing the connection releases the session advisory lock. Do not
		// unlock explicitly: a dropped connection is the whole point.
		if err := s.cluster.lockConn.Close(); err != nil {
			slog.Warn("Failed to close cluster leadership connection", "err", err)
		}
		s.cluster.lockConn = nil
	}
	s.cluster.leader.Store(false)
	s.cluster.mu.Unlock()
}

// clusterElectionLoop attempts to acquire the advisory lock until it succeeds.
func (s *Server) clusterElectionLoop(ctx context.Context) {
	ticker := time.NewTicker(clusterLeaderRetry)
	defer ticker.Stop()

	for {
		if s.tryBecomeLeader(ctx) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// tryBecomeLeader opens a dedicated connection and takes the advisory lock.
func (s *Server) tryBecomeLeader(ctx context.Context) bool {
	if !s.clusterEnabled() {
		return false
	}
	if s.cluster.leader.Load() {
		return true
	}
	sqlDB, err := s.db.DB()
	if err != nil {
		slog.Error("Cluster: cannot reach the database for leadership", "err", err)
		return false
	}
	conn, err := sqlDB.Conn(ctx)
	if err != nil {
		slog.Error("Cluster: cannot open a dedicated leadership connection", "err", err)
		return false
	}

	qctx, cancel := context.WithTimeout(ctx, clusterElectionQueryTimeout)
	defer cancel()
	var got bool
	if err := conn.QueryRowContext(qctx, "SELECT pg_try_advisory_lock($1)", clusterLeaderLockID).Scan(&got); err != nil {
		slog.Warn("Cluster: advisory lock attempt failed", "err", err)
		conn.Close()
		return false
	}
	if !got {
		conn.Close()
		return false
	}

	s.cluster.mu.Lock()
	if old := s.cluster.lockConn; old != nil {
		old.Close()
	}
	s.cluster.lockConn = conn
	s.cluster.leader.Store(true)
	s.cluster.mu.Unlock()

	slog.Info("Cluster: this node is now the leader", "node_id", s.cluster.nodeID)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				slog.Error("recovered from panic in cluster heartbeat", "err", r, "stack", string(debug.Stack()))
			}
		}()
		s.clusterHeartbeat(ctx)
	}()
	return true
}

// clusterHeartbeat keeps the leader honest: it pings the lock connection and,
// on any failure, demotes this node and restarts the election.
func (s *Server) clusterHeartbeat(ctx context.Context) {
	ticker := time.NewTicker(clusterLeaderRetry)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.cluster.mu.Lock()
			conn := s.cluster.lockConn
			s.cluster.mu.Unlock()
			if conn == nil {
				return
			}
			if err := conn.PingContext(ctx); err != nil {
				slog.Warn("Cluster: lost the leadership connection; demoting", "err", err)
				s.cluster.mu.Lock()
				if s.cluster.lockConn != nil {
					s.cluster.lockConn.Close()
					s.cluster.lockConn = nil
				}
				s.cluster.leader.Store(false)
				s.cluster.mu.Unlock()
				go func() {
					defer func() {
						if r := recover(); r != nil {
							slog.Error("recovered from panic in cluster re-election", "err", r, "stack", string(debug.Stack()))
						}
					}()
					s.clusterElectionLoop(ctx)
				}()
				return
			}
		}
	}
}

// ── Cross-node fan-out relay ───────────────────────────────────────────────

// clusterRelayRow is the wire shape of one relayed frame. The frame's
// audience is re-derived on the receiving node from the message type (see
// filterPredicateForMessage), which keeps both nodes' permission rules in one
// place instead of shipping a closure across a process boundary.
type clusterRelayRow struct {
	NodeID   string `json:"node"`
	Kind     string `json:"kind"` // "fanout" or "tenant"
	Message  []byte `json:"message"`
	AgentID  string `json:"agent_id,omitempty"`
	Reliable bool   `json:"reliable,omitempty"`
}

// clusterRelayLoop subscribes to the NOTIFY channel and delivers frames as they
// arrive. It is the read half of the relay for every node, leader included.
func (s *Server) clusterRelayLoop(ctx context.Context) {
	reap := time.NewTicker(clusterRelayTTL)
	defer reap.Stop()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-reap.C:
				s.clusterQueueReaper()
			}
		}
	}()

	for {
		if err := s.clusterListen(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Warn("Cluster relay: LISTEN dropped, reconnecting", "err", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(clusterLeaderRetry):
			}
			continue
		}
		return
	}
}

// clusterDsn rebuilds a lib/pq connection string from the server config. The
// GORM pool speaks the same database, so the operator configures one DSN.
func (s *Server) clusterDsn() string {
	s.configMu.RLock()
	dsn := s.cfg.Database.DSN
	s.configMu.RUnlock()
	if dsn == "" {
		dsn = "host=localhost user=sovereign password=sovereign dbname=sovereign port=5432 sslmode=disable"
	}
	return dsn
}

// clusterListen opens one LISTEN connection and blocks until it fails or the
// context is cancelled. Every notification is handed to clusterDeliver.
func (s *Server) clusterListen(ctx context.Context) error {
	// pq.NewListener allocates its own notification channel (Listener.Notify);
	// the callback only reports connection-state changes.
	listener := pq.NewListener(s.clusterDsn(), 10*time.Second, time.Minute, func(ev pq.ListenerEventType, err error) {
		if err != nil {
			slog.Warn("Cluster relay: LISTEN connection event", "event", int(ev), "err", err)
		}
	})
	defer listener.Close()

	if err := listener.Listen(clusterNotifyChannel); err != nil {
		return err
	}
	slog.Info("Cluster relay listening", "channel", clusterNotifyChannel, "node_id", s.cluster.nodeID)

	// Deliver on the reader goroutine, and keep the connection honest with a
	// ping: pq.Listener reconnects internally, so a dead socket shows up as a
	// ping error (which restarts this loop with a fresh LISTEN).
	ping := time.NewTicker(30 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case n, ok := <-listener.Notify:
			if !ok {
				return nil
			}
			if n != nil {
				s.clusterDeliver(n.Extra)
			}
		case <-ping.C:
			if err := listener.Ping(); err != nil {
				return err
			}
		}
	}
}

// clusterPublish relays one operator frame to the other nodes. The frame travels
// in the NOTIFY payload itself when it fits (PostgreSQL's payload limit is 8000
// bytes); a larger frame is written to the small spill table and the notification
// carries only its row id, so the receiving nodes fetch the bytes.
//
// The spill path exists because a live screen frame routinely exceeds the
// payload limit; without it those frames would silently stay node-local.
func (s *Server) clusterPublish(kind, agentID string, reliable bool, message []byte) {
	if !s.clusterEnabled() || s.db == nil {
		return
	}
	row := clusterRelayRow{NodeID: s.cluster.nodeID, Kind: kind, Message: message, AgentID: agentID, Reliable: reliable}
	raw, err := json.Marshal(row)
	if err != nil {
		return
	}

	if len(raw) <= clusterMaxNotifyBytes {
		if err := s.db.Exec("SELECT pg_notify(?, ?)", clusterNotifyChannel, string(raw)).Error; err != nil {
			slog.Warn("Cluster relay: notify failed", "err", err)
		}
		return
	}

	// Oversized frame: spill the payload and notify with a thin pointer.
	var id int64
	if err := s.db.Raw(
		"INSERT INTO cluster_fanout_queue (node_id, payload, created_at) VALUES (?, ?, ?) RETURNING id",
		row.NodeID, string(raw), time.Now(),
	).Scan(&id).Error; err != nil {
		slog.Warn("Cluster relay: spill insert failed", "err", err)
		return
	}
	pointer, err := json.Marshal(map[string]interface{}{"node": row.NodeID, "spill": id})
	if err != nil {
		return
	}
	if err := s.db.Exec("SELECT pg_notify(?, ?)", clusterNotifyChannel, string(pointer)).Error; err != nil {
		slog.Warn("Cluster relay: spill notify failed", "spill_id", id, "err", err)
	}
}

// clusterDeliver applies a relayed frame to this node's local sockets. A spill
// pointer is resolved through the table before delivery.
func (s *Server) clusterDeliver(raw string) {
	// A pointer payload has no "message"; resolve it first.
	var probe struct {
		NodeID string `json:"node"`
		Spill  int64  `json:"spill"`
		Kind   string `json:"kind"`
	}
	if err := json.Unmarshal([]byte(raw), &probe); err == nil {
		// The origin already delivered locally; skip before fetching a spill.
		if probe.NodeID == s.cluster.nodeID {
			return
		}
	}
	if probe.Spill != 0 {
		// Read without deleting: every listening node must be able to fetch the
		// same oversized frame. The reaper removes it after clusterRelayTTL, so
		// a node that was down when the notification fired simply misses it —
		// and resyncs from the operator snapshot on reconnect.
		var payload string
		if err := s.db.Raw("SELECT payload FROM cluster_fanout_queue WHERE id = ?", probe.Spill).Scan(&payload).Error; err != nil {
			slog.Warn("Cluster relay: spill read failed", "spill_id", probe.Spill, "err", err)
			return
		}
		raw = payload
	}

	var row clusterRelayRow
	if err := json.Unmarshal([]byte(raw), &row); err != nil {
		return
	}
	if row.NodeID == s.cluster.nodeID {
		return // the origin already delivered locally
	}
	allow := filterPredicateForMessage(row.Message, row.Kind)
	switch row.Kind {
	case "tenant":
		s.deliverLocalTenantWhere(row.Message, row.AgentID, row.Reliable, allow)
	default:
		s.deliverLocalFanout(row.Message, row.Reliable, allow)
	}
}

// filterPredicateForMessage maps a frame to the subscriber test it must pass.
// The mapping is derived from the message type, so both nodes apply the exact
// same permission rule without shipping a closure.
func filterPredicateForMessage(message []byte, kind string) func(wsSubscriber) bool {
	var envelope struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(message, &envelope); err != nil {
		return nil
	}
	switch envelope.Type {
	case "task_update", "task_output", "shell_output":
		return func(sub wsSubscriber) bool { return sub.CanViewTasks }
	case "agent_online", "agent_offline", "agent_data", "agent_data_update":
		return func(sub wsSubscriber) bool { return sub.CanViewAgents }
	case "screenshot":
		return func(sub wsSubscriber) bool { return sub.CanViewScreen }
	case "operator_presence":
		return func(sub wsSubscriber) bool { return sub.CanViewPresence }
	default:
		_ = kind
		return nil
	}
}

// clusterQueueReaper drops spill rows a node never fetched (a node that was down
// when the notification fired has no pointer left; the table row is unreachable).
func (s *Server) clusterQueueReaper() {
	if !s.clusterEnabled() || s.db == nil {
		return
	}
	if err := s.db.Exec("DELETE FROM cluster_fanout_queue WHERE created_at < ?", time.Now().Add(-clusterRelayTTL)).Error; err != nil {
		slog.Warn("Cluster relay: spill reaper failed", "err", err)
	}
}

// ── Write gate ─────────────────────────────────────────────────────────────

// followerWriteDenied is the response a follower sends for an operator
// mutation that must go to the leader.
func (s *Server) followerWriteDenied(c interface {
	AbortWithStatusJSON(int, interface{})
}) bool {
	if s.isLeader() {
		return false
	}
	c.AbortWithStatusJSON(503, map[string]interface{}{
		"success": false,
		"error":   "this node is a read-only cluster follower; retry against the leader",
	})
	return true
}

// clusterStatus is reported on /ready so an operator can tell which node is
// the leader without shelling into the host.
func (s *Server) clusterStatus() map[string]interface{} {
	if !s.clusterEnabled() {
		return nil
	}
	return map[string]interface{}{
		"enabled": true,
		"node_id": s.cluster.nodeID,
		"leader":  s.isLeader(),
	}
}

// String makes log lines readable.
func (c *clusterState) String() string {
	if c == nil {
		return "cluster(disabled)"
	}
	return fmt.Sprintf("cluster(node=%s leader=%t)", c.nodeID, c.leader.Load())
}

// defaultClusterNodeID derives a stable label for this process. Hostname plus
// PID: two nodes on one host stay distinguishable, and a restart keeps the
// hostname half so log correlation survives.
func defaultClusterNodeID() string {
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "node"
	}
	return fmt.Sprintf("%s-%d", host, os.Getpid())
}

// clusterWriteGate refuses operator mutations on a follower. Read paths still
// work, so a follower serves the console; a write must go to the leader.
//
// Exemptions, each deliberate:
//   - login/logout/session extend: an operator has to be able to sign in and
//     out on whichever node they reached;
//   - beacon, payload and health paths never reach this group (they are
//     registered outside it), so no implant traffic is gated.
//
// GET/HEAD/OPTIONS are always allowed: they carry reads, and the few mutating
// GETs (e.g. exports) are not state-changing.
func (s *Server) clusterWriteGate() gin.HandlerFunc {
	return func(c *gin.Context) {
		if s.isLeader() {
			c.Next()
			return
		}
		switch c.Request.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			c.Next()
			return
		}
		switch c.Request.URL.Path {
		case "/logout", "/api/logout", "/login", "/api/login":
			c.Next()
			return
		}
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, map[string]interface{}{
			"success": false,
			"error":   "this node is a read-only cluster follower; retry against the leader",
		})
	}
}
