// Package control implements the desktop control pipe:
// \\.\pipe\soar-control, carrying 4-byte LE length-prefixed JSON frames.
//
// Frames tunnel the platform's HTTP API (locked rule: UI over pipe, never
// TCP). A request frame is {id, method, path, headers, body}; the service
// routes it through the real http.Handler and answers with
// {id, status, body}.
package control

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// MaxFrameSize caps a single frame (request or response) at 1 MiB — same
// body ceiling as the HTTP ingest path.
const MaxFrameSize = 1 << 20

var (
	// ErrFrameTooLarge is returned when a peer sends an oversized frame.
	ErrFrameTooLarge = errors.New("control: frame exceeds 1 MiB limit")
	// ErrShortFrame is returned when the peer closes mid-frame.
	ErrShortFrame = errors.New("control: connection closed mid-frame")
)

// WriteFrame writes one length-prefixed frame: 4-byte LE length + payload.
func WriteFrame(w io.Writer, payload []byte) error {
	if len(payload) > MaxFrameSize {
		return ErrFrameTooLarge
	}
	var head [4]byte
	binary.LittleEndian.PutUint32(head[:], uint32(len(payload)))
	if _, err := w.Write(head[:]); err != nil {
		return fmt.Errorf("control: write length: %w", err)
	}
	if _, err := w.Write(payload); err != nil {
		return fmt.Errorf("control: write payload: %w", err)
	}
	return nil
}

// ReadFrame reads one length-prefixed frame. max caps the accepted size
// (pass MaxFrameSize unless a caller intentionally allows more).
func ReadFrame(r io.Reader, max int) ([]byte, error) {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, io.EOF // clean close before any bytes is normal
		}
		return nil, fmt.Errorf("control: read length: %w", err)
	}
	n := binary.LittleEndian.Uint32(head[:])
	if n == 0 {
		return []byte{}, nil
	}
	if int(n) > max {
		return nil, ErrFrameTooLarge
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, ErrShortFrame
		}
		return nil, fmt.Errorf("control: read payload: %w", err)
	}
	return buf, nil
}
