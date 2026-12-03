package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/config"
)

// TestIsLeaderDefaultsToTrueWithoutCluster pins the single-node contract: a
// deployment that never enables cluster mode must not be treated as a
// follower, or every mutation would answer 503.
func TestIsLeaderDefaultsToTrueWithoutCluster(t *testing.T) {
	if !(&Server{}).isLeader() {
		t.Fatal("a server without cluster state must be the leader")
	}
	s := &Server{cluster: &clusterState{enabled: false}}
	if !s.isLeader() {
		t.Fatal("a server with cluster disabled must be the leader")
	}
	s.cluster.enabled = true
	if s.isLeader() {
		t.Fatal("a cluster node that has not won the lock must not be the leader")
	}
	s.cluster.leader.Store(true)
	if !s.isLeader() {
		t.Fatal("a cluster node holding the lock must be the leader")
	}
}

// TestClusterWriteGateFollowerRefusesMutations proves a follower rejects a
// mutation with 503 but still answers reads and the auth endpoints. Beacons
// are registered outside the gated group, so they never reach this middleware.
func TestClusterWriteGateFollowerRefusesMutations(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := &Server{cluster: &clusterState{enabled: true, nodeID: "follower-1"}}
	gate := s.clusterWriteGate()

	run := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(method, path, nil)
		gate(c)
		return w
	}

	if got := run(http.MethodPost, "/api/agents").Code; got != http.StatusServiceUnavailable {
		t.Fatalf("follower POST /api/agents = %d, want 503", got)
	}
	if got := run(http.MethodDelete, "/api/listeners/1").Code; got != http.StatusServiceUnavailable {
		t.Fatalf("follower DELETE = %d, want 503", got)
	}
	// Reads, sign-in and sign-out keep working on a follower.
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/agents"},
		{http.MethodHead, "/ready"},
		{http.MethodOptions, "/api/agents"},
		{http.MethodPost, "/login"},
		{http.MethodPost, "/api/login"},
		{http.MethodPost, "/logout"},
	} {
		if got := run(tc.method, tc.path).Code; got != http.StatusOK {
			t.Fatalf("follower %s %s = %d, want 200", tc.method, tc.path, got)
		}
	}

	// The leader is never gated.
	s.cluster.leader.Store(true)
	if got := run(http.MethodPost, "/api/agents").Code; got != http.StatusOK {
		t.Fatalf("leader POST = %d, want 200", got)
	}
}

// TestEffectiveProfileNameResolution pins the per-listener precedence: an
// override wins, is sanitized, and an empty override inherits the server-wide
// profile.
func TestEffectiveProfileNameResolution(t *testing.T) {
	s := &Server{cfg: configForProfileTest("global")}
	if got := s.effectiveProfileName(""); got != "global" {
		t.Fatalf("inherit = %q, want global", got)
	}
	if got := s.effectiveProfileName("listener-a"); got != "listener-a" {
		t.Fatalf("override = %q, want listener-a", got)
	}
	if got := s.effectiveProfileName("../etc/passwd"); got != "___etc_passwd" {
		t.Fatalf("unsanitized override = %q", got)
	}
}

// TestRequestListenerProfileHeader proves the beacon path resolves the
// listener's profile from the X-Listener-Id header and ignores an unknown id.
func TestRequestListenerProfileHeader(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := &Server{cfg: configForProfileTest("global")}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/beacon", nil)
	if got := s.requestListenerProfile(c); got != "" {
		t.Fatalf("no header = %q, want empty (inherit)", got)
	}
	c.Request.Header.Set("X-Listener-Id", "not-a-number")
	if got := s.requestListenerProfile(c); got != "" {
		t.Fatalf("bad header = %q, want empty", got)
	}
}

// TestClusterStatusShape pins the /ready payload an operator uses to find the
// leader.
func TestClusterStatusShape(t *testing.T) {
	if (&Server{}).clusterStatus() != nil {
		t.Fatal("non-cluster deployments must report no cluster block")
	}
	s := &Server{cluster: &clusterState{enabled: true, nodeID: "n1"}}
	got := s.clusterStatus()
	if got["leader"] != false || got["node_id"] != "n1" {
		t.Fatalf("cluster status = %#v", got)
	}
	s.cluster.leader.Store(true)
	if got := s.clusterStatus(); got["leader"] != true {
		t.Fatalf("leader status = %#v", got)
	}
}

// configForProfileTest is a tiny helper so the profile tests do not need the
// full config constructor.
func configForProfileTest(profileName string) *config.Config {
	cfg := &config.Config{}
	cfg.Malleable.ProfileName = profileName
	return cfg
}

// TestClusterRelayFilterDerivesFromMessageType pins the cross-node audience
// rule: both nodes must reach the same verdict from the message alone.
func TestClusterRelayFilterDerivesFromMessageType(t *testing.T) {
	sub := wsSubscriber{CanViewTasks: true}
	if allow := filterPredicateForMessage([]byte(`{"type":"task_update"}`), "tenant"); allow == nil || !allow(sub) {
		t.Fatal("task_update must be delivered to a task viewer")
	}
	agentSub := wsSubscriber{CanViewAgents: true}
	if allow := filterPredicateForMessage([]byte(`{"type":"agent_online"}`), "tenant"); allow == nil || !allow(agentSub) {
		t.Fatal("agent_online must be delivered to an agent viewer")
	}
	if allow := filterPredicateForMessage([]byte(`{"type":"screenshot"}`), "fanout"); allow == nil || allow(sub) {
		t.Fatal("a screenshot must not reach a task-only subscriber")
	}
	if allow := filterPredicateForMessage([]byte(`{"type":"something_else"}`), "fanout"); allow != nil {
		t.Fatal("an unknown type must not invent a filter")
	}
	if allow := filterPredicateForMessage([]byte(`not json`), "fanout"); allow != nil {
		t.Fatal("a malformed frame must not invent a filter")
	}
}

// TestClusterPublishIsInertWhenDisabled proves a single-node deployment never
// touches the database from the fan-out path.
func TestClusterPublishIsInertWhenDisabled(t *testing.T) {
	for _, s := range []*Server{{}, {cluster: &clusterState{enabled: false}}} {
		// No db is set: a disabled cluster must return before any query.
		s.clusterPublish("fanout", "", false, []byte(`{"type":"task_update"}`))
	}
}

// TestClusterDeliverSkipsOwnNode proves a frame this node published is not
// delivered a second time when it comes back through its own LISTEN socket.
func TestClusterDeliverSkipsOwnNode(t *testing.T) {
	s := &Server{cluster: &clusterState{enabled: true, nodeID: "node-a"}}
	// If the origin check failed, this would dereference s.db and panic.
	s.clusterDeliver(`{"node":"node-a","kind":"fanout","message":"eyJ0eXBlIjoidGFza191cGRhdGUifQ=="}`)
}
