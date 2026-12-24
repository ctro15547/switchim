//go:build darwin

// The macOS side of the foreground watcher: the shared poll loop lives in
// watcher.go; this file only resolves the frontmost application's
// executable to a lowercase basename ("openidea"). It shells out to
// lsappinfo — two short-lived spawns per tick measured at ~7ms total, far
// below the 500ms interval — which talks to LaunchServices directly and
// needs no Accessibility or Automation permission prompts.

package daemon

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// lsappinfoPath is absolute: the daemon runs from launchd with a minimal
// PATH, and a resolved path cannot regress with the user's shell profile.
var lsappinfoPath = "/usr/bin/lsappinfo"

// blurExecTimeout bounds one foreground resolution (both lsappinfo spawns
// share it); on timeout the tick resolves to ok=false and the loop keeps
// its previous state. Bounding matters for Stop: the loop can only reach
// its stop channel between ticks, so an unbounded spawn would stall the
// tray app's daemon toggle.
const blurExecTimeout = time.Second

// foregroundExe resolves the frontmost application's executable to a
// lowercase basename ("openidea"). ok is false when there is no frontmost
// application (locked screen) or the name cannot be read; the caller keeps
// its previous state and retries on the next tick. A resolvable loginwindow
// counts as an unwatched application: leaving the editor for the lock
// screen records-and-switches like any other leave, and unlocking back
// into the editor restores — the same resume semantics as a normal leave.
func foregroundExe() (exe string, ok bool) {
	ctx, cancel := context.WithTimeout(context.Background(), blurExecTimeout)
	defer cancel()

	out, err := exec.CommandContext(ctx, lsappinfoPath, "front").Output()
	if err != nil {
		return "", false
	}
	asn := strings.TrimSpace(string(out))
	if asn == "" {
		return "", false
	}
	info, err := exec.CommandContext(ctx, lsappinfoPath, "info", asn).Output()
	if err != nil {
		return "", false
	}
	path, ok := exePathFromInfo(string(info))
	if !ok {
		return "", false
	}
	return strings.ToLower(filepath.Base(path)), true
}

// exePathFromInfo extracts the executable path from lsappinfo's output
// line `executable path="/Applications/OpenIDEA.app/Contents/MacOS/openidea"`.
// Plain text parsing rather than -only attribute queries keeps it working
// across macOS versions whose attribute keys differ.
func exePathFromInfo(info string) (string, bool) {
	const key = `executable path="`
	i := strings.Index(info, key)
	if i < 0 {
		return "", false
	}
	rest := info[i+len(key):]
	j := strings.IndexByte(rest, '"')
	if j < 0 {
		return "", false
	}
	if path := rest[:j]; path != "" {
		return path, true
	}
	return "", false
}
