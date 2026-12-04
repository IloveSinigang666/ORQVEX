package control

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// fakeAuth mimics the lab middleware contract: bearer required, claims read
// from the token string (no crypto in the unit test — session_test covers
// real minting/verification).
func fakeAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token-1" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"missing bearer token"}`))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func testMux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.HandleFunc("GET /api/v1/auth/me", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"u-1","name":"Administrator","role":"admin"}`))
	})
	mux.HandleFunc("POST /api/v1/echo", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", r.Header.Get("Content-Type"))
		_, _ = w.Write(body)
	})
	return fakeAuth(mux)
}

func newTestBridge() *Bridge {
	return &Bridge{
		Handler:    testMux(),
		IssueToken: func() (string, error) { return "test-token-1", nil },
	}
}

func callBridge(t *testing.T, b *Bridge, req *Request) *Response {
	t.Helper()
	resp := b.Serve(context.Background(), req)
	if resp == nil {
		t.Fatal("nil response")
	}
	return resp
}

func TestBridgeInjectsTokenAndRoutes(t *testing.T) {
	b := newTestBridge()
	resp := callBridge(t, b, &Request{ID: 1, Method: "GET", Path: "/api/v1/health"})
	if resp.Status != 200 {
		t.Fatalf("health status = %d, body %q", resp.Status, resp.Body)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(resp.Body), &body); err != nil {
		t.Fatalf("health body not json: %v", err)
	}
	if body["status"] != "ok" {
		t.Fatalf("health body = %v", body)
	}
	if resp.Header["Content-Type"] != "application/json" {
		t.Fatalf("content-type header missing: %v", resp.Header)
	}
}

func TestBridgeAuthRejectsWithoutInjection(t *testing.T) {
	b := &Bridge{Handler: testMux()} // no token issuer
	resp := callBridge(t, b, &Request{ID: 2, Method: "GET", Path: "/api/v1/auth/me"})
	if resp.Status != http.StatusUnauthorized {
		t.Fatalf("want 401 without token issuer, got %d", resp.Status)
	}
}

func TestBridgeTokenIssuerError(t *testing.T) {
	b := &Bridge{
		Handler:    testMux(),
		IssueToken: func() (string, error) { return "", context.DeadlineExceeded },
	}
	resp := callBridge(t, b, &Request{ID: 3, Method: "GET", Path: "/api/v1/auth/me"})
	if resp.Status != http.StatusServiceUnavailable {
		t.Fatalf("want 503 when issuer fails, got %d", resp.Status)
	}
}

func TestBridgePOSTBodyAndContentType(t *testing.T) {
	b := newTestBridge()
	resp := callBridge(t, b, &Request{
		ID:      4,
		Method:  "POST",
		Path:    "/api/v1/echo",
		Headers: map[string]string{"Content-Type": "application/json"},
		Body:    `{"hello":"world"}`,
	})
	if resp.Status != 200 {
		t.Fatalf("echo status = %d: %s", resp.Status, resp.Body)
	}
	if resp.Body != `{"hello":"world"}` {
		t.Fatalf("echo body = %q", resp.Body)
	}
}

func TestBridgeQueryStringsSurvive(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/q", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(r.URL.Query().Get("severity")))
	})
	b := &Bridge{Handler: mux}
	resp := callBridge(t, b, &Request{ID: 5, Method: "GET", Path: "/api/v1/q?severity=high"})
	if resp.Body != "high" {
		t.Fatalf("query param lost: %q", resp.Body)
	}
}

func TestBridgeUnknownRoute404(t *testing.T) {
	b := newTestBridge()
	resp := callBridge(t, b, &Request{ID: 6, Method: "GET", Path: "/api/v1/nope"})
	if resp.Status != http.StatusNotFound {
		t.Fatalf("want 404, got %d", resp.Status)
	}
}

func TestBridgeMethodMismatch405(t *testing.T) {
	b := newTestBridge()
	resp := callBridge(t, b, &Request{ID: 7, Method: "DELETE", Path: "/api/v1/health"})
	if resp.Status != http.StatusMethodNotAllowed {
		t.Fatalf("want 405, got %d", resp.Status)
	}
}

func TestBridgeDefaultsMethodGET(t *testing.T) {
	b := newTestBridge()
	resp := callBridge(t, b, &Request{ID: 8, Path: "/api/v1/health"})
	if resp.Status != 200 {
		t.Fatalf("default method should route GET, got %d", resp.Status)
	}
}

func TestDecodeRequestMalformed(t *testing.T) {
	_, resp := decodeRequest([]byte("not json"))
	if resp == nil || resp.Status != 400 {
		t.Fatalf("malformed frame should yield 400, got %+v", resp)
	}
	if !strings.Contains(resp.Body, "malformed") {
		t.Fatalf("error body should mention malformed: %q", resp.Body)
	}
}
