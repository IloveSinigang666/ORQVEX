package control

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// TokenIssuer mints the per-request JWT injected into every bridged call
// (locked rule 1: HTTP-over-pipe bridge with a per-request injected JWT;
// auto-session, no login screen).
type TokenIssuer func() (string, error)

// Bridge serves framed requests through a real http.Handler.
type Bridge struct {
	Handler http.Handler
	// IssueToken, when set, injects "Authorization: Bearer <token>" on
	// every request before it reaches the handler chain.
	IssueToken TokenIssuer
}

// maxResponseBytes mirrors the frame cap; handlers can stream but the bridge
// buffers up to this much of the body.
const maxResponseBytes = MaxFrameSize

// Serve converts one request frame into an http.Request, runs the real
// handler chain, and captures the response into a response frame.
func (b *Bridge) Serve(ctx context.Context, req *Request) *Response {
	if req.Method == "" {
		req.Method = http.MethodGet
	}
	// The pipe carries absolute paths only; http.NewRequest requires a
	// full URL, so pin a scheme/host that never leaves this process.
	url := "http://pipe.soar.local" + req.Path
	if !strings.HasPrefix(req.Path, "/") {
		url = "http://pipe.soar.local/" + req.Path
	}

	var body io.Reader
	if req.Body != "" {
		body = strings.NewReader(req.Body)
	}
	httpReq, err := http.NewRequestWithContext(ctx, req.Method, url, body)
	if err != nil {
		return errorResponse(req.ID, http.StatusBadRequest, "bad request frame: "+err.Error())
	}
	for k, v := range req.Headers {
		// Canonicalize like net/http does for real wire requests.
		httpReq.Header.Set(k, v)
	}
	httpReq.RemoteAddr = "127.0.0.1:0" // the caller is always this machine

	if b.IssueToken != nil {
		tok, err := b.IssueToken()
		if err != nil {
			return errorResponse(req.ID, http.StatusServiceUnavailable, "session token unavailable: "+err.Error())
		}
		httpReq.Header.Set("Authorization", "Bearer "+tok)
	}

	rw := &captureWriter{header: make(http.Header)}
	b.Handler.ServeHTTP(rw, httpReq)

	resp := Response{ID: req.ID, Status: rw.status, Header: flattenHeaders(rw.header)}
	if rw.body.Len() > maxResponseBytes {
		return errorResponse(req.ID, http.StatusInsufficientStorage, "response exceeds 1 MiB frame limit")
	}
	resp.Body = rw.body.String()
	return &resp
}

func errorResponse(id uint64, status int, msg string) *Response {
	return &Response{
		ID:     id,
		Status: status,
		Body:   fmt.Sprintf(`{"error":%q}`, msg),
		Header: map[string]string{"Content-Type": "application/json"},
	}
}

func flattenHeaders(h http.Header) map[string]string {
	out := make(map[string]string, len(h))
	for k, vs := range h {
		if len(vs) > 0 {
			out[k] = strings.Join(vs, ", ")
		}
	}
	return out
}

// captureWriter is a buffered ResponseWriter for one bridged request.
type captureWriter struct {
	header http.Header
	body   bytes.Buffer
	status int
	wrote  bool
}

func (w *captureWriter) Header() http.Header { return w.header }

func (w *captureWriter) WriteHeader(status int) {
	if w.wrote {
		return
	}
	w.status = status
	w.wrote = true
}

func (w *captureWriter) Write(p []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return w.body.Write(p)
}

// Flush implements http.Flusher as a no-op: streaming endpoints finish
// before the frame is written anyway.
func (w *captureWriter) Flush() {}
