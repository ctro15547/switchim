//go:build !windows

package daemon

import "switchd/internal/ime"

// warnMissingEnglishKeyboard only matters on Windows, where a stock machine
// may carry no English layout at all (macOS always has ABC).
func warnMissingEnglishKeyboard(backend ime.Backend) {}
