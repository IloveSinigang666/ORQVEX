//go:build !windows

package control

import (
	"errors"
	"net"
)

// ListenPipe is Windows-only; non-Windows hosts (CI unit tests) use
// net.Pipe pairs directly and never take this path in production.
func ListenPipe(name string) (net.Listener, error) {
	return nil, errors.New("control: named pipes require windows")
}
