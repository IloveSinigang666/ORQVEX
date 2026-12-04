//go:build windows

package control

import (
	"fmt"
	"net"

	"github.com/Microsoft/go-winio"
)

// ListenPipe opens the named control pipe. The default DACL restricts
// access to the creating user and administrators; Phase 6 replaces this
// with an explicit SDDL.
func ListenPipe(name string) (net.Listener, error) {
	ln, err := winio.ListenPipe(name, nil)
	if err != nil {
		return nil, fmt.Errorf("control: listen %s: %w", name, err)
	}
	return ln, nil
}
