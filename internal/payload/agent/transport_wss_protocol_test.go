//go:build linux || windows || darwin
// +build linux windows darwin

package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func gzipWSSFrame(t *testing.T, data []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	if _, err := zw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestDecodeWSSBeaconFrame(t *testing.T) {
	response := []byte(`{"c":"Y2lwaGVydGV4dA=="}`)
	control := []byte(`{"type":"future_control","data":{"x":1}}`)
	batch, err := json.Marshal(wsBatchEnvelope{Messages: []json.RawMessage{control, response}})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name  string
		frame []byte
		want  [][]byte
	}{
		{name: "plain", frame: response, want: [][]byte{response}},
		{name: "gzip", frame: gzipWSSFrame(t, response), want: [][]byte{response}},
		{name: "batch", frame: batch, want: [][]byte{control, response}},
		{name: "gzip batch", frame: gzipWSSFrame(t, batch), want: [][]byte{control, response}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decodeWSSBeaconFrame(tc.frame, maxBeaconResponseBytes)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("decoded %d messages, want %d", len(got), len(tc.want))
			}
			for i := range got {
				if !bytes.Equal(got[i], tc.want[i]) {
					t.Fatalf("message %d = %s, want %s", i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestDecodeWSSBeaconFrameRejectsInvalidInput(t *testing.T) {
	response := []byte(`{"c":"YQ=="}`)
	oversize := []byte(`{"c":"` + strings.Repeat("x", 1024) + `"}`)
	tests := []struct {
		name  string
		frame []byte
		limit int
	}{
		{name: "empty", frame: nil, limit: 4096},
		{name: "not json", frame: []byte("not-json"), limit: 4096},
		{name: "plain oversize", frame: oversize, limit: 1024},
		{name: "gzip bomb", frame: gzipWSSFrame(t, bytes.Repeat([]byte("x"), 2048)), limit: 1024},
		{name: "corrupt gzip", frame: []byte{0x1f, 0x8b, 0x00}, limit: 4096},
		{name: "null batch", frame: []byte(`{"messages":null}`), limit: 4096},
		{name: "empty batch", frame: []byte(`{"messages":[]}`), limit: 4096},
		{name: "invalid batch member", frame: []byte(`{"messages":[{"c":"YQ=="},null]}`), limit: 4096},
		{name: "zero limit", frame: response, limit: 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := decodeWSSBeaconFrame(tc.frame, tc.limit); err == nil || got != nil {
				t.Fatalf("invalid frame: got=%v err=%v", got, err)
			}
		})
	}
}

func TestWSSBeaconResponseClassification(t *testing.T) {
	for _, raw := range []string{
		`{"c":"YQ=="}`,
		`{"seq":4,"ecdh_pub":"key","mac":"tag"}`,
		`{"seq":4,"ecdh_pub":"key","mac":"tag","last_seq":9}`,
	} {
		if !isWSSBeaconResponse([]byte(raw)) {
			t.Fatalf("envelope not recognized: %s", raw)
		}
	}
	for _, raw := range []string{
		`{"type":"remote_input","input_type":"move","data":{"x":1}}`,
		`{"type":"future_control"}`,
		`{}`,
	} {
		if isWSSBeaconResponse([]byte(raw)) {
			t.Fatalf("control misclassified as envelope: %s", raw)
		}
	}
}

func TestWSSRoundTripDemuxesControlsAndCompressedBatch(t *testing.T) {
	wssInvalidate()
	oldSkip, oldPin := SkipTLSVerify, pinnedCertSHA256
	SkipTLSVerify, pinnedCertSHA256 = true, nil
	t.Cleanup(func() {
		wssInvalidate()
		SkipTLSVerify, pinnedCertSHA256 = oldSkip, oldPin
	})
	response := []byte(`{"c":"cmVzcG9uc2U="}`)
	batch, err := json.Marshal(wsBatchEnvelope{Messages: []json.RawMessage{
		json.RawMessage(`{"type":"remote_input","input_type":"","data":{}}`),
		json.RawMessage(response),
	}})
	if err != nil {
		t.Fatal(err)
	}
	compressedBatch := gzipWSSFrame(t, batch)
	serverErr := make(chan error, 1)
	upgrader := websocket.Upgrader{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			serverErr <- err
			return
		}
		defer conn.Close()
		if _, _, err := conn.ReadMessage(); err != nil {
			serverErr <- err
			return
		}
		if err := conn.WriteMessage(websocket.BinaryMessage, []byte(`{"type":"future_control"}`)); err != nil {
			serverErr <- err
			return
		}
		if err := conn.WriteMessage(websocket.BinaryMessage, compressedBatch); err != nil {
			serverErr <- err
			return
		}
		serverErr <- nil
	}))
	defer srv.Close()

	wsURL := "wss" + strings.TrimPrefix(srv.URL, "https")
	got, err := wssRoundTrip(wsURL, []byte(`{"c":"cmVxdWVzdA=="}`))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, response) {
		t.Fatalf("response = %s, want %s", got, response)
	}
	select {
	case err := <-serverErr:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("WebSocket server did not finish")
	}
}

func TestWSSRoundTripPlainWebSocket(t *testing.T) {
	wssInvalidate()
	t.Cleanup(wssInvalidate)
	response := []byte(`{"c":"cGxhaW4="}`)
	upgrader := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		if _, _, err := conn.ReadMessage(); err != nil {
			return
		}
		_ = conn.WriteMessage(websocket.BinaryMessage, response)
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	got, err := wssRoundTrip(wsURL, []byte(`{"c":"cmVxdWVzdA=="}`))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, response) {
		t.Fatalf("response = %s, want %s", got, response)
	}
}
