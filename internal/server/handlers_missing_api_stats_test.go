package server

import (
	"net/http"
	"testing"
	"time"

	"github.com/r0si/sovereign/internal/db"
)

func TestAPIMeshTopology(t *testing.T) {
	s := mustTenantServer(t)
	seedMissingAPIAdmin(t, s)
	for _, id := range []string{"mesh-a", "mesh-b", "mesh-c"} {
		seedTenantAgent(t, s, id, 1)
	}
	now := time.Now()
	for _, p := range []db.MeshPeer{
		{AgentID: "mesh-a", PeerID: "mesh-b", PeerAddr: "10.0.0.2:4444", Latency: 12, LastSeen: now},
		{AgentID: "mesh-b", PeerID: "mesh-c", PeerAddr: "10.0.0.3:4444", Latency: 30, LastSeen: now},
	} {
		if err := s.db.Create(&p).Error; err != nil {
			t.Fatalf("seed mesh peer: %v", err)
		}
	}

	c, w := missingAPICtx(http.MethodGet, "/api/mesh/topology", "", nil)
	s.handleAPIMeshTopology(c)
	if w.Code != http.StatusOK {
		t.Fatalf("mesh topology = %d %s", w.Code, w.Body.String())
	}
	var out struct {
		Nodes []struct {
			ID        string `json:"id"`
			PeerCount int    `json:"peer_count"`
			P2PMode   string `json:"p2p_mode"`
		} `json:"nodes"`
		Edges []struct {
			From string `json:"from"`
			To   string `json:"to"`
		} `json:"edges"`
	}
	unmarshalData(t, w.Body.Bytes(), &out)
	if len(out.Nodes) != 3 {
		t.Fatalf("nodes = %+v, want the 3 distinct agents", out.Nodes)
	}
	if len(out.Edges) != 2 {
		t.Fatalf("edges = %+v, want 2", out.Edges)
	}
	seen := map[string]bool{}
	for _, n := range out.Nodes {
		seen[n.ID] = true
		if n.P2PMode != "relay" {
			t.Fatalf("node mode = %q", n.P2PMode)
		}
	}
	for _, id := range []string{"mesh-a", "mesh-b", "mesh-c"} {
		if !seen[id] {
			t.Fatalf("node %q missing from %+v", id, out.Nodes)
		}
	}
	pairs := map[string]bool{}
	for _, e := range out.Edges {
		pairs[e.From+"->"+e.To] = true
	}
	if !pairs["mesh-a->mesh-b"] || !pairs["mesh-b->mesh-c"] {
		t.Fatalf("edges = %+v", out.Edges)
	}
}
