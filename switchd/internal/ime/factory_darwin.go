//go:build darwin

package ime

// NewDefault returns the platform backend used by both consumers (daemon
// and imcli) so neither hardcodes an OS choice.
func NewDefault() Backend { return NewMac() }
