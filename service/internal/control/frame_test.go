package control

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestFrameRoundTrip(t *testing.T) {
	payloads := [][]byte{
		{},
		[]byte("x"),
		[]byte(`{"id":7,"method":"GET","path":"/api/v1/health"}`),
		bytes.Repeat([]byte{0xAB}, MaxFrameSize), // exactly at the cap
	}
	for _, p := range payloads {
		var buf bytes.Buffer
		if err := WriteFrame(&buf, p); err != nil {
			t.Fatalf("WriteFrame(%d bytes): %v", len(p), err)
		}
		got, err := ReadFrame(&buf, MaxFrameSize)
		if err != nil {
			t.Fatalf("ReadFrame(%d bytes): %v", len(p), err)
		}
		if !bytes.Equal(got, p) {
			t.Fatalf("roundtrip mismatch for %d bytes", len(p))
		}
	}
}

func TestWriteFrameTooLarge(t *testing.T) {
	err := WriteFrame(io.Discard, make([]byte, MaxFrameSize+1))
	if !errors.Is(err, ErrFrameTooLarge) {
		t.Fatalf("want ErrFrameTooLarge, got %v", err)
	}
}

func TestReadFrameTooLarge(t *testing.T) {
	var buf bytes.Buffer
	var head [4]byte
	binary.LittleEndian.PutUint32(head[:], uint32(MaxFrameSize+1))
	buf.Write(head[:])
	_, err := ReadFrame(&buf, MaxFrameSize)
	if !errors.Is(err, ErrFrameTooLarge) {
		t.Fatalf("want ErrFrameTooLarge, got %v", err)
	}
}

func TestReadFrameTruncated(t *testing.T) {
	payload := []byte(strings.Repeat("a", 100))
	var buf bytes.Buffer
	if err := WriteFrame(&buf, payload); err != nil {
		t.Fatal(err)
	}
	// Drop the last byte of the payload.
	truncated := buf.Bytes()[:buf.Len()-1]
	_, err := ReadFrame(bytes.NewReader(truncated), MaxFrameSize)
	if !errors.Is(err, ErrShortFrame) {
		t.Fatalf("want ErrShortFrame, got %v", err)
	}
}

func TestReadFrameCleanEOF(t *testing.T) {
	if _, err := ReadFrame(bytes.NewReader(nil), MaxFrameSize); !errors.Is(err, io.EOF) {
		t.Fatalf("want io.EOF on empty stream, got %v", err)
	}
}

func TestReadFrameZeroLength(t *testing.T) {
	var buf bytes.Buffer
	var head [4]byte // zero length
	buf.Write(head[:])
	got, err := ReadFrame(&buf, MaxFrameSize)
	if err != nil {
		t.Fatalf("zero-length frame: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("want empty payload, got %d bytes", len(got))
	}
}
