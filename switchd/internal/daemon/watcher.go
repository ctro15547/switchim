// The foreground watcher implements the blur feature: when the frontmost
// application leaves a watched application (OpenIDEA by default) the input
// method switches to the configured leave target, and returning to a watched
// application restores the input source recorded at leave time — the editor
// resumes what it was doing, insert-mode Chinese included. There is no focus
// event source reachable from Go on either platform without extra machinery
// (Windows SetWinEventHook needs a message pump, macOS NSWorkspace needs an
// AppKit run loop), so the watcher polls the frontmost application on a
// ticker instead; 500ms reacts fast enough for IM switching and naturally
// debounces quick round trips (a leave-and-return inside one tick is no
// action at all).

package daemon

import (
	"context"
	"log"
	"sync"
	"time"

	"switchd/internal/config"
	"switchd/internal/ime"
	"switchd/internal/server"
)

// blurPollInterval balances reaction speed against churn. Both backends'
// SetActive verify loops take a few hundred ms, so a faster poll would not
// make switches land sooner.
const blurPollInterval = 500 * time.Millisecond

// blurReadTimeout bounds the GetActive round trip when recording the input
// source at leave time; shorter than a switch since nothing is posted.
const blurReadTimeout = time.Second

// focusWatcher watches foreground transitions between watched and
// unwatched applications. All methods are safe for concurrent use; Start
// and Stop may alternate any number of times (the tray app toggles the
// daemon off and on).
type focusWatcher struct {
	leave   string          // logical target when leaving a watched app
	watch   map[string]bool // lowercase executable basenames
	backend ime.Backend
	srv     *server.Server

	mu    sync.Mutex
	saved string // input source recorded when leaving a watched app
	stop  chan struct{}
	done  chan struct{}
}

// newFocusWatcher assembles the watcher from the blur config; nil means
// disabled or unsupported, and the daemon then runs exactly as before.
func newFocusWatcher(cfg config.BlurConfig, backend ime.Backend, srv *server.Server) *focusWatcher {
	if !cfg.Enable || backend == nil || srv == nil {
		return nil
	}
	watch := watchSet(cfg.Watch)
	if len(watch) == 0 {
		return nil
	}
	return &focusWatcher{
		leave:   cfg.LeaveTarget,
		watch:   watch,
		backend: backend,
		srv:     srv,
	}
}

func (w *focusWatcher) watched(exe string) bool {
	return exe != "" && w.watch[exe]
}

// Start launches the poll loop. Starting twice without Stop is a no-op.
func (w *focusWatcher) Start() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stop != nil {
		return
	}
	w.stop = make(chan struct{})
	w.done = make(chan struct{})
	go w.loop(w.stop, w.done)
}

// Stop ends the poll loop and waits for it to finish, so a daemon Stop
// never races a switch in flight.
func (w *focusWatcher) Stop() {
	w.mu.Lock()
	stop, done := w.stop, w.done
	w.stop, w.done = nil, nil
	w.mu.Unlock()
	if stop == nil {
		return
	}
	close(stop)
	<-done
}

func (w *focusWatcher) loop(stop <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	ticker := time.NewTicker(blurPollInterval)
	defer ticker.Stop()
	var prev string // foreground exe basename; only ever a resolved name
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
		}
		// Unresolvable or absent frontmost applications (locked screen,
		// login window) carry no information: keep the previous state so an
		// unlock does not replay a spurious leave.
		cur, ok := foregroundExe()
		if !ok || cur == prev {
			continue
		}
		w.transition(prev, cur)
		prev = cur
	}
}

// blurAction is what the watcher does on a foreground transition; the rule
// itself lives in blur.go, platform-neutral and unit-tested everywhere.

// transition applies the rule for a foreground change; only called when
// cur differs from prev and both are resolved names. A leave that cannot
// record the current input source does not switch at all — an unrecorded
// state would leave the return path with nothing to resume, and keeping
// the input method unchanged needs no resume. A manual override forces a
// target until cleared, so the watcher stands down entirely then: no
// record, no switch, no restore, nothing to fight the user's choice.
func (w *focusWatcher) transition(prev, cur string) {
	if w.srv.Override() != "auto" {
		return
	}
	switch blurDecide(w.watched(prev), w.watched(cur)) {
	case blurLeave:
		ctx, cancel := context.WithTimeout(context.Background(), blurReadTimeout)
		saved, err := w.backend.GetActive(ctx)
		cancel()
		if err != nil {
			log.Printf("blur: leaving %s, could not record the input source, skipping: %v", prev, err)
			return
		}
		w.mu.Lock()
		w.saved = saved
		w.mu.Unlock()
		if switched, err := w.srv.SwitchLogical(w.leave, "blur"); err != nil {
			log.Printf("blur: leaving %s, switch to %q failed: %v", prev, w.leave, err)
		} else if switched {
			log.Printf("blur: left %s, switched to %s", prev, w.leave)
		}
	case blurRestore:
		w.mu.Lock()
		saved := w.saved
		w.saved = ""
		w.mu.Unlock()
		if saved == "" {
			return
		}
		switched, err := w.srv.SwitchSource(saved, "blur")
		if err != nil {
			log.Printf("blur: returning to %s, restore of %s failed: %v", cur, saved, err)
			return
		}
		if switched {
			log.Printf("blur: returned to %s, restored %s", cur, saved)
		}
	}
}
