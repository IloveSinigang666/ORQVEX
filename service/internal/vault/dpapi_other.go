//go:build !windows

package vault

import "errors"

// DPAPIProvider is Windows-only; non-Windows hosts (CI unit tests) never
// construct it in production paths.
type DPAPIProvider struct{ Dir string }

func NewDPAPIProvider(dir string) DPAPIProvider { return DPAPIProvider{Dir: dir} }

var _ interface{ MasterKey() ([]byte, error) } = DPAPIProvider{}

func (p DPAPIProvider) MasterKey() ([]byte, error) {
	return nil, errors.New("vault: DPAPI requires windows")
}
