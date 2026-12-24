//go:build !darwin && !windows

package ime

// NewDefault returns the platform backend used by both consumers (daemon
// and imcli) so neither hardcodes an OS choice. nil means the platform has
// no backend yet (Linux ibus/fcitx is on the roadmap) — consumers must
// treat nil as an assembly error.
func NewDefault() Backend { return nil }
