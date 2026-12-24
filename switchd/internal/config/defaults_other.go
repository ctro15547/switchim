//go:build !darwin && !windows

package config

// defaultIM: no backend on this platform yet, so no working bindings.
func defaultIM() map[string]string {
	return map[string]string{}
}

// defaultBlur: the foreground watcher is Windows-only so far.
func defaultBlur() BlurConfig {
	return BlurConfig{Enable: false}
}
