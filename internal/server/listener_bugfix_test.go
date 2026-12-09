package server

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/db"
)

// stubCloser records whether the registry closed a listener handle.
type stubCloser struct{ closed bool }

func (s *stubCloser) Close() error { s.closed = true; return nil }

// TestListenerUpdateStopsTheOldBind pins the restart ordering. The bind key was
// captured AFTER the request fields were applied to the row, so an address change
// stopped the key nothing was bound to yet and left the previous listener
// running: the row claimed the new address while the old socket stayed bound
// (and reusing that port later failed with "address already in use").
func TestListenerUpdateStopsTheOldBind(t *testing.T) {
	s := newListenerCRUDTestServer(t)
	listener := db.Listener{
		Name: "move-me", Scheme: "http", Type: "http", Protocol: "http",
		Host: "127.0.0.1", Port: 6060, Status: "stopped",
	}
	if err := s.db.Create(&listener).Error; err != nil {
		t.Fatalf("seed listener: %v", err)
	}

	oldKey := listenerKey(&listener)
	handle := &stubCloser{}
	s.extraListeners[oldKey] = handle

	w, c := newJSONRequest(http.MethodPut, "/", `{"host":"127.0.0.9","port":6061}`)
	c.Params = gin.Params{{Key: "id", Value: itoa(int(listener.ID))}}
	s.handleUpdateListener(c)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", w.Code, w.Body.String())
	}

	if !handle.closed {
		t.Fatal("the listener bound at the old address was never closed")
	}
	if _, still := s.extraListeners[oldKey]; still {
		t.Fatalf("old bind %q is still registered after the address change", oldKey)
	}
	var stored db.Listener
	if err := s.db.First(&stored, listener.ID).Error; err != nil {
		t.Fatalf("reload: %v", err)
	}
	if stored.Host != "127.0.0.9" || stored.Port != 6061 {
		t.Fatalf("stored listener = %+v, want the requested address", stored)
	}
}

// TestDeleteListenerCountsOnlyItsOwnTenant: the agent-count guard before a delete
// queried every tenant's agents, so another tenant's hosts refused the delete and
// their number was disclosed in the error message.
func TestDeleteListenerCountsOnlyItsOwnTenant(t *testing.T) {
	s := mustTenantServer(t)
	listener := db.Listener{
		TenantID: 1, Name: "mine", Scheme: "http", Type: "http", Protocol: "http",
		Host: "127.0.0.1", Port: 6100, Status: "stopped",
	}
	if err := s.db.Create(&listener).Error; err != nil {
		t.Fatalf("seed listener: %v", err)
	}
	// Only ANOTHER tenant's agents are attached. With the global count this
	// delete was refused ("2 agents still using this listener") and a foreign
	// tenant's fleet size leaked in the message; with the tenant scope there is
	// nothing of ours attached, so the delete goes through.
	for _, seed := range []struct {
		id       string
		tenantID uint
	}{{"ld-theirs-1", 2}, {"ld-theirs-2", 2}} {
		seedTenantAgent(t, s, seed.id, seed.tenantID)
		if err := s.db.Model(&db.Implant{}).Where("id = ?", seed.id).
			Update("listener_id", listener.ID).Error; err != nil {
			t.Fatalf("attach %s: %v", seed.id, err)
		}
	}

	c, w := tenantScopedAdminContext(s, t, "ln-op", 1)
	c.Params = gin.Params{{Key: "id", Value: itoa(int(listener.ID))}}
	c.Request = httptest.NewRequest(http.MethodDelete, "/", nil)
	s.handleDeleteListener(c)
	if w.Code == http.StatusBadRequest {
		t.Fatalf("a foreign tenant's agents blocked the delete: %s", w.Body.String())
	}
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", w.Code, w.Body.String())
	}
	var remaining int64
	s.db.Model(&db.Listener{}).Where("id = ?", listener.ID).Count(&remaining)
	if remaining != 0 {
		t.Fatal("the listener was not deleted")
	}
}

// TestUDPHealthChecksTheRowsOwnAddress: udpListenerLive answered "alive" for
// every enabled udp row as soon as the MAIN udp socket existed, so a dead extra
// listener reported healthy -- the silent green this probe exists to prevent.
func TestUDPHealthChecksTheRowsOwnAddress(t *testing.T) {
	s := mustTenantServer(t)
	s.extraListeners = map[string]io.Closer{}

	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer pc.Close()
	s.udpConn = pc

	local, ok := pc.LocalAddr().(*net.UDPAddr)
	if !ok {
		t.Fatalf("unexpected local addr %T", pc.LocalAddr())
	}

	own := &db.Listener{ID: 1, Name: "own", Host: "127.0.0.1", Port: local.Port, Scheme: "udp", Enabled: true}
	if h := s.probeListener(context.Background(), own); !h.OK {
		t.Fatalf("the bound UDP row reported dead: %+v", h)
	}

	// Same server, different port: nothing is bound there.
	other := &db.Listener{ID: 2, Name: "other", Host: "127.0.0.1", Port: local.Port + 1, Scheme: "udp", Enabled: true}
	if h := s.probeListener(context.Background(), other); h.OK {
		t.Fatalf("a udp row on a port nothing is bound to reported healthy: %+v", h)
	}
}

// TestEnablingAnAlreadyBoundListenerKeepsRunningStatus: Enable on a listener this
// server already serves probed the port it owns, read "port not available" and
// persisted status "stopped" while the socket kept serving beacons.
func TestEnablingAnAlreadyBoundListenerKeepsRunningStatus(t *testing.T) {
	s := newListenerCRUDTestServer(t)

	// Occupy a real port so the availability probe is honest (the old code path
	// only failed when something actually held the socket).
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	listener := db.Listener{
		Name: "re-enable", Scheme: "http", Type: "http", Protocol: "http",
		Host: "127.0.0.1", Port: port, Status: "running", Enabled: true,
	}
	if err := s.db.Create(&listener).Error; err != nil {
		t.Fatalf("seed listener: %v", err)
	}
	handle := &stubCloser{}
	s.extraListeners[listenerKey(&listener)] = handle

	w, c := newJSONRequest(http.MethodPost, "/", "")
	c.Params = gin.Params{{Key: "id", Value: itoa(int(listener.ID))}}
	s.handleEnableListener(c)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", w.Code, w.Body.String())
	}

	var stored db.Listener
	if err := s.db.First(&stored, listener.ID).Error; err != nil {
		t.Fatalf("reload: %v", err)
	}
	if stored.Status != "running" {
		t.Fatalf("status = %q, want running: the socket this server already holds is not a port conflict", stored.Status)
	}
	if handle.closed {
		t.Fatal("the live handle was closed by a re-enable")
	}
	if _, still := s.extraListeners[listenerKey(&listener)]; !still {
		t.Fatal("the registration was dropped by a re-enable")
	}
}

// TestUpdatingMetadataKeepsALiveListenerRunning: the update path restarted every
// enabled listener, so editing only the notes probed the port the row itself
// holds, read "port not available", and persisted "stopped" over a live
// listener.
func TestUpdatingMetadataKeepsALiveListenerRunning(t *testing.T) {
	s := newListenerCRUDTestServer(t)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	listener := db.Listener{
		Name: "metadata-only", Scheme: "http", Type: "http", Protocol: "http",
		Host: "127.0.0.1", Port: port, Status: "running", Enabled: true,
	}
	if err := s.db.Create(&listener).Error; err != nil {
		t.Fatalf("seed listener: %v", err)
	}
	handle := &stubCloser{}
	s.extraListeners[listenerKey(&listener)] = handle

	w, c := newJSONRequest(http.MethodPut, "/", `{"notes":"touched"}`)
	c.Params = gin.Params{{Key: "id", Value: itoa(int(listener.ID))}}
	s.handleUpdateListener(c)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", w.Code, w.Body.String())
	}
	if handle.closed {
		t.Fatal("a metadata-only update closed the live socket")
	}
	var stored db.Listener
	if err := s.db.First(&stored, listener.ID).Error; err != nil {
		t.Fatalf("reload: %v", err)
	}
	if stored.Status != "running" {
		t.Fatalf("status = %q, want running: nothing restart-relevant changed", stored.Status)
	}
	if stored.Notes != "touched" {
		t.Fatalf("notes = %q, want the edit applied", stored.Notes)
	}
}

// TestCreateListenerReportsTheRealStatus: when the bind fails the handler marked
// the row "stopped" in the database but answered with the pre-bind copy, so the
// console table (which renders exactly that object) showed a dead listener as
// running until the next reload.
func TestCreateListenerReportsTheRealStatus(t *testing.T) {
	s := newListenerCRUDTestServer(t)

	// Occupy the port so the bind genuinely fails.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	body := fmt.Sprintf(`{"name":"no-room","scheme":"http","host":"127.0.0.1","port":%d}`, port)
	w, c := newJSONRequest(http.MethodPost, "/", body)
	s.handleCreateListener(c)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", w.Code, w.Body.String())
	}
	var resp struct {
		Listener db.Listener `json:"listener"`
	}
	unmarshalData(t, w.Body.Bytes(), &resp)
	if resp.Listener.Status != "stopped" {
		t.Fatalf("response status = %q, want stopped: the bind failed", resp.Listener.Status)
	}

	var stored db.Listener
	if err := s.db.First(&stored, resp.Listener.ID).Error; err != nil {
		t.Fatalf("reload: %v", err)
	}
	if stored.Status != "stopped" {
		t.Fatalf("stored status = %q, want stopped", stored.Status)
	}
}

// TestStartExtraListenerRefusesAnInFlightReservation: the duplicate-key guard
// tested `existing != nil`, but the reservation is stored as a nil placeholder,
// so a concurrent start for the same key slipped past it and raced the binder.
func TestStartExtraListenerRefusesAnInFlightReservation(t *testing.T) {
	s := newListenerCRUDTestServer(t)
	key := "tcp://127.0.0.1:9"
	s.extraListeners[key] = nil // in-flight reservation

	err := s.startExtraListener(&db.Listener{Name: "racing", Scheme: "tcp", Host: "127.0.0.1", Port: 9}, key, "tcp")
	if err == nil {
		t.Fatal("a key with an in-flight reservation was started a second time")
	}
	if !strings.Contains(err.Error(), "already") {
		t.Fatalf("error = %v, want the duplicate-key refusal (a raw bind error means the guard was skipped)", err)
	}
	if _, still := s.extraListeners[key]; !still {
		t.Fatal("the refusal dropped the reservation it did not own")
	}
}

// TestStartListenerForRecordTreatsMainAddressAsServed: the create path compared
// host:port literally while the startup path used the wildcard/loopback-aware
// helper, so a listener row spelling the main address differently (0.0.0.0 or
// localhost against a 127.0.0.1 bind) tried to bind a port the main server owns.
func TestStartListenerForRecordTreatsMainAddressAsServed(t *testing.T) {
	s := newListenerCRUDTestServer(t) // main bind: 127.0.0.1:8000

	for _, host := range []string{"0.0.0.0", "localhost", "127.0.0.1"} {
		l := &db.Listener{Name: "main-" + host, Scheme: "http", Type: "http", Host: host, Port: 8000}
		if !s.startListenerForRecord(l, "test") {
			t.Fatalf("host %q on the main port was not recognised as already served", host)
		}
	}
	if len(s.extraListeners) != 0 {
		t.Fatalf("the main address was bound as an extra listener: %v", s.extraListeners)
	}

	// A different port is not the main address, so it must try to bind.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	busy := &db.Listener{Name: "busy", Scheme: "http", Type: "http", Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port}
	if s.startListenerForRecord(busy, "test") {
		t.Fatal("a row on an occupied non-main port reported itself served")
	}
}

// TestAddrServesRow pins the wildcard rules the health check relies on.
func TestAddrServesRow(t *testing.T) {
	cases := []struct {
		name      string
		boundHost string
		boundPort int
		host      string
		port      int
		want      bool
	}{
		{"exact match", "127.0.0.1", 8000, "127.0.0.1", 8000, true},
		{"different port", "127.0.0.1", 8000, "127.0.0.1", 8001, false},
		{"different host", "127.0.0.1", 8000, "10.0.0.5", 8000, false},
		{"wildcard bind serves any host", "0.0.0.0", 8000, "10.0.0.5", 8000, true},
		{"wildcard row matches any bind on the port", "127.0.0.1", 8000, "0.0.0.0", 8000, true},
		{"zero port never matches", "127.0.0.1", 0, "127.0.0.1", 0, false},
	}
	for _, tc := range cases {
		if got := addrServesRow(tc.boundHost, tc.boundPort, tc.host, tc.port); got != tc.want {
			t.Fatalf("%s: addrServesRow(%q,%d,%q,%d) = %v, want %v",
				tc.name, tc.boundHost, tc.boundPort, tc.host, tc.port, got, tc.want)
		}
	}
}

// TestListenersPageIsTenantScoped: the HTML page handler (which also answers
// JSON) listed every tenant's listeners and put global counts in the page data,
// while the API list endpoint next to it was already scoped.
func TestListenersPageIsTenantScoped(t *testing.T) {
	s := mustTenantServer(t)
	for _, seed := range []struct {
		tenantID uint
		name     string
	}{{1, "mine-page"}, {2, "theirs-page"}} {
		if err := s.db.Create(&db.Listener{
			TenantID: seed.tenantID, Name: seed.name, Scheme: "http", Type: "http",
			Protocol: "http", Host: "127.0.0.1", Port: 6200,
		}).Error; err != nil {
			t.Fatalf("seed listener %s: %v", seed.name, err)
		}
	}

	c, w := tenantScopedAdminContext(s, t, "lp-op", 1)
	c.Request = httptest.NewRequest(http.MethodGet, "/listeners", nil)
	s.handleListenersPage(c)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if strings.Contains(body, "theirs-page") {
		t.Fatalf("another tenant's listener leaked into the page: %s", body)
	}
	if !strings.Contains(body, "mine-page") {
		t.Fatalf("the caller's own listener is missing: %s", body)
	}
}
