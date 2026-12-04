package control

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"sync"
	"time"
)

// DefaultPipeName is the control pipe the desktop UI talks to.
const DefaultPipeName = `\\.\pipe\soar-control`

// Server accepts framed control connections. Each connection carries exactly
// one request → one response → close; concurrency comes from the named pipe
// server handing out fresh instances (the UI dials per call).
type Server struct {
	ln     net.Listener
	bridge *Bridge
	log    *slog.Logger

	mu      sync.Mutex
	closed  bool
	pending sync.WaitGroup
}

// NewServer wraps an already-listening socket (named pipe on Windows,
// net.Pipe/unix socket in tests).
func NewServer(ln net.Listener, bridge *Bridge, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	return &Server{ln: ln, bridge: bridge, log: log}
}

// Serve blocks accepting connections until the listener is closed.
func (s *Server) Serve() error {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			s.mu.Lock()
			closed := s.closed
			s.mu.Unlock()
			if closed {
				s.pending.Wait()
				return nil
			}
			return err
		}
		s.pending.Add(1)
		go s.handleConn(conn)
	}
}

// Go serves in a background goroutine; errors are logged.
func (s *Server) Go(ctx context.Context) {
	go func() {
		if err := s.Serve(); err != nil && ctx.Err() == nil {
			s.log.Error("control pipe server stopped", "err", err)
		}
	}()
}

// Close stops accepting and waits for in-flight frames to finish.
func (s *Server) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.mu.Unlock()
	return s.ln.Close()
}

func (s *Server) handleConn(conn net.Conn) {
	defer s.pending.Done()
	defer conn.Close()

	// Idle guard: a client that connects but never sends a full frame
	// must not hold a pipe instance forever.
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))

	raw, err := ReadFrame(conn, MaxFrameSize)
	if err != nil {
		if !errors.Is(err, io.EOF) {
			s.log.Debug("control: read frame", "err", err)
		}
		return
	}

	req, resp := decodeRequest(raw)
	if resp != nil {
		_ = WriteFrame(conn, mustJSON(resp))
		return
	}
	_ = conn.SetDeadline(time.Now().Add(5 * time.Minute)) // long polls / runs

	out := s.bridge.Serve(context.Background(), req)
	_ = WriteFrame(conn, mustJSON(out))
}
