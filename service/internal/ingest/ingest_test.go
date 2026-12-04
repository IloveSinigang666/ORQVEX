package ingest

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestListenerBindsLoopbackOnly(t *testing.T) {
	l, err := NewListener(0 /* ephemeral */, Handler(nil), slog.Default())
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	defer l.Stop(context.Background())

	tcp, err := net.ResolveTCPAddr("tcp", l.Addr())
	if err != nil {
		t.Fatal(err)
	}
	if !tcp.IP.IsLoopback() {
		t.Fatalf("listener bound to non-loopback %s", l.Addr())
	}
	if tcp.IP.String() != "127.0.0.1" {
		t.Fatalf("listener host = %s, want 127.0.0.1", tcp.IP.String())
	}
}

func TestListenerRefusesWildcardBind(t *testing.T) {
	// Defense in depth: even if someone passes a port, the host is forced
	// to 127.0.0.1. This test proves the bind never lands on 0.0.0.0.
	l, err := NewListener(DefaultPort, Handler(nil), slog.Default())
	if err != nil {
		t.Skipf("port 8080 busy: %v", err)
	}
	defer l.Stop(context.Background())

	// A second bind on 0.0.0.0:8080 would normally conflict with a
	// 127.0.0.1 bind on Windows unless SO_REUSEADDR semantics allow it;
	// either way the ingest listener itself must report loopback.
	if got := l.Addr(); !isLoopbackHost(hostOf(got)) {
		t.Fatalf("ingest addr %s is not loopback", got)
	}
}

func TestHealthOverLoopback(t *testing.T) {
	l, err := NewListener(0, Handler(func() any {
		return map[string]any{"pid": 1, "ready": true}
	}), slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l.Go(ctx)

	client := &http.Client{Timeout: 2 * time.Second}

	// GET /api/v1/health
	resp, err := client.Get("http://" + l.Addr() + "/api/v1/health")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body map[string]string
	_ = json.NewDecoder(resp.Body).Decode(&body)
	if resp.StatusCode != 200 || body["status"] != "ok" {
		t.Fatalf("health: %d %v", resp.StatusCode, body)
	}

	// GET /api/v1/service/status
	resp2, err := client.Get("http://" + l.Addr() + "/api/v1/service/status")
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	raw, _ := io.ReadAll(resp2.Body)
	if resp2.StatusCode != 200 {
		t.Fatalf("service status: %d %s", resp2.StatusCode, raw)
	}

	// POST webhook stub → 501 until Phase 1
	resp3, err := client.Post("http://"+l.Addr()+"/api/v1/ingest/webhook/demo", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp3.Body.Close()
	if resp3.StatusCode != http.StatusNotImplemented {
		t.Fatalf("webhook stub: want 501, got %d", resp3.StatusCode)
	}
}

func hostOf(addr string) string {
	h, _, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	return h
}

func isLoopbackHost(h string) bool {
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}
