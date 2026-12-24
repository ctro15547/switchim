// The blur decision rule for the foreground watcher, kept platform-neutral
// and unit-tested like package decision: everything here is pure logic over
// names and states, no platform plumbing.
package daemon

import "strings"

// blurAction is what the watcher does on a foreground transition.
type blurAction int

const (
	blurNone    blurAction = iota // no watched app involved
	blurLeave                     // left a watched app: record + switch to leave target
	blurRestore                   // back on a watched app: restore the recorded source
)

// blurDecide maps a transition between watched/unwatched states to an
// action. Watched-to-watched counts as a return (resume what the other
// watched app was left using).
func blurDecide(prevWatched, curWatched bool) blurAction {
	switch {
	case curWatched:
		return blurRestore
	case prevWatched:
		return blurLeave
	default:
		return blurNone
	}
}

// watchSet normalizes configured executable names to a lowercase basename
// set, dropping empties.
func watchSet(exes []string) map[string]bool {
	watch := make(map[string]bool, len(exes))
	for _, exe := range exes {
		if exe = strings.ToLower(strings.TrimSpace(exe)); exe != "" {
			watch[exe] = true
		}
	}
	return watch
}
