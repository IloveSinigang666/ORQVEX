//go:build windows

package control

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// dialPipe opens a named pipe with ERROR_PIPE_BUSY retry — the exact
// client behavior the Tauri shell implements.
func dialPipe(t *testing.T, name string) *os.File {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		conn, err := os.OpenFile(name, os.O_RDWR, 0)
		if err == nil {
			return conn
		}
		// ERROR_PIPE_BUSY (231): all instances busy — retry.
		if !strings.Contains(err.Error(), "busy") && !strings.Contains(err.Error(), "231") {
			t.Fatalf("dial %s: %v", name, err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("dial %s: still busy after 5s: %v", name, err)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// dialControl connects to a named pipe and performs one framed call.
func dialControl(t *testing.T, name string, req *Request) *Response {
	t.Helper()
	conn := dialPipe(t, name)
	defer conn.Close()

	raw, _ := json.Marshal(req)
	if err := WriteFrame(conn, raw); err != nil {
		t.Fatalf("write frame: %v", err)
	}
	raw, err := ReadFrame(conn, MaxFrameSize)
	if err != nil {
		t.Fatalf("read frame: %v", err)
	}
	var resp Response
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return &resp
}

func TestNamedPipeEndToEnd(t *testing.T) {
	name := fmt.Sprintf(`\\.\pipe\soar-test-%d`, os.Getpid())

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	bridge := &Bridge{
		Handler:    mux,
		IssueToken: func() (string, error) { return "t", nil },
	}

	ln, err := ListenPipe(name)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	srv := NewServer(ln, bridge, nil)
	done := make(chan struct{})
	go func() {
		_ = srv.Serve()
		close(done)
	}()
	t.Cleanup(func() {
		_ = srv.Close()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Log("server did not stop in time")
		}
	})

	// Sequential calls over fresh connections — the UI's calling pattern.
	for i := 0; i < 3; i++ {
		resp := dialControl(t, name, &Request{ID: uint64(i + 1), Method: "GET", Path: "/api/v1/health"})
		if resp.Status != 200 || resp.Body != `{"status":"ok"}` {
			t.Fatalf("call %d: status=%d body=%q", i, resp.Status, resp.Body)
		}
		if resp.ID != uint64(i+1) {
			t.Fatalf("call %d: response id mismatch: %d", i, resp.ID)
		}
	}

	// Concurrent calls — pipe server must hand out parallel instances.
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		go func(n int) {
			resp := dialControl(t, name, &Request{ID: uint64(n), Method: "GET", Path: "/api/v1/health"})
			if resp.Status != 200 {
				errs <- fmt.Errorf("call %d: status %d", n, resp.Status)
			}
			errs <- nil
		}(i)
	}
	for i := 0; i < 8; i++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
}

// TestServerRejectsMalformedFrame ensures a garbage frame gets a 400 frame
// back rather than killing the connection silently.
func TestServerRejectsMalformedFrame(t *testing.T) {
	name := fmt.Sprintf(`\\.\pipe\soar-test-bad-%d`, os.Getpid())
	ln, err := ListenPipe(name)
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(ln, &Bridge{Handler: http.NewServeMux()}, nil)
	go srv.Serve()
	t.Cleanup(func() { _ = srv.Close() })

	conn := dialPipe(t, name)
	defer conn.Close()
	if err := WriteFrame(conn, []byte("garbage")); err != nil {
		t.Fatalf("write: %v", err)
	}
	raw, err := ReadFrame(conn, MaxFrameSize)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var resp Response
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Status != 400 {
		t.Fatalf("want 400 for malformed frame, got %d", resp.Status)
	}
	_ = filepath.Base // keep filepath import stable if assertions change
}
