//go:build !windows && !darwin

package daemon

// Platforms without a foreground implementation (linux etc.): the shared
// watcher core in watcher.go still compiles here so its transition logic
// stays unit-testable on every OS, but the watcher is disabled by default
// (defaults_other.go) and this stub never resolves a foreground app, so a
// force-enabled watcher would poll without ever acting.

// foregroundExe never resolves: no foreground source is implemented here.
func foregroundExe() (exe string, ok bool) {
	return "", false
}
