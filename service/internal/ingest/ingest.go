// Package ingest owns the loopback-only HTTP listener that EDRs and other
// tools PUSH alerts into (locked rule 2: real HTTP listener, bound to
// 127.0.0.1 ONLY — never LAN-exposed; the UI stays pipe-only).
package ingest

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"time"
)

// DefaultPort is the ingest port; the address is always forced to loopback.
const DefaultPort = 8080

// Listener is the running ingest listener.
type Listener struct {
	ln   net.Listener
	srv  *http.Server
	addr string
	log  *slog.Logger
}

// NewListener binds http://127.0.0.1:<port> with the given handler mux.
// The loopback host is enforced by code, not by configuration: any
// non-loopback bind address is rejected.
func NewListener(port int, handler http.Handler, log *slog.Logger) (*Listener, error) {
	if log == nil {
		log = slog.Default()
	}
	if port < 0 || port > 65535 {
		return nil, fmt.Errorf("ingest: invalid port %d", port)
	}
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("ingest: bind %s: %w", addr, err)
	}
	tcp, ok := ln.Addr().(*net.TCPAddr)
	if !ok || !tcp.IP.IsLoopback() {
		_ = ln.Close()
		return nil, fmt.Errorf("ingest: refused non-loopback bind %s", ln.Addr())
	}
	// Report the BOUND address (port 0 binds are ephemeral).
	addr = ln.Addr().String()
	return &Listener{
		ln:   ln,
		srv:  &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second},
		addr: addr,
		log:  log,
	}, nil
}

// Addr returns the bound loopback address (for status + tests).
func (l *Listener) Addr() string { return l.addr }

// Go serves in a background goroutine.
func (l *Listener) Go(ctx context.Context) {
	go func() {
		if err := l.srv.Serve(l.ln); err != nil && !errors.Is(err, http.ErrServerClosed) && ctx.Err() == nil {
			l.log.Error("ingest listener stopped", "err", err)
		}
	}()
	l.log.Info("ingest listener ready (loopback only)", "addr", l.addr)
}

// Stop shuts the listener down gracefully.
func (l *Listener) Stop(ctx context.Context) error {
	return l.srv.Shutdown(ctx)
}
