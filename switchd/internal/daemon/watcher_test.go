package daemon

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"switchd/internal/config"
	"switchd/internal/decision"
	"switchd/internal/ime"
	"switchd/internal/server"
)

// The rule: returning to a watched app always restores (watched-to-watched
// included), leaving one for an unwatched app records-and-leaves, and
// transitions between unwatched apps are none of the watcher's business.
func TestBlurDecide(t *testing.T) {
	if got := blurDecide(true, false); got != blurLeave {
		t.Fatalf("openidea -> wechat: want blurLeave, got %v", got)
	}
	if got := blurDecide(false, true); got != blurRestore {
		t.Fatalf("wechat -> openidea: want blurRestore, got %v", got)
	}
	if got := blurDecide(false, false); got != blurNone {
		t.Fatalf("wechat -> browser: want blurNone, got %v", got)
	}
	if got := blurDecide(true, true); got != blurRestore {
		t.Fatalf("openidea -> vscode (both watched): want blurRestore, got %v", got)
	}
}

func TestWatchSetNormalizesExeNames(t *testing.T) {
	got := watchSet([]string{"OpenIDEA.exe", " code.exe ", "", "  "})
	if len(got) != 2 {
		t.Fatalf("want 2 entries after normalization, got %v", got)
	}
	if !got["openidea.exe"] || !got["code.exe"] {
		t.Fatalf("lowercase basename matching broken: %v", got)
	}
}

func TestWatchSetEmptyDisables(t *testing.T) {
	if got := watchSet([]string{"", " "}); len(got) != 0 {
		t.Fatalf("whitespace-only list must normalize to empty, got %v", got)
	}
}

const (
	imEN = "com.apple.keylayout.ABC"
	imZH = "com.sogou.inputmethod.sogou.pinyin"
)

// fakeIME records every SetActive so transitions can be asserted against.
type fakeIME struct {
	current string
	set     []string
}

func (f *fakeIME) Name() string { return "fake" }
func (f *fakeIME) GetActive(_ context.Context) (string, error) {
	return f.current, nil
}
func (f *fakeIME) SetActive(_ context.Context, id string) error {
	f.current = id
	f.set = append(f.set, id)
	return nil
}
func (f *fakeIME) ListEnabled(_ context.Context) ([]ime.Source, error) { return nil, nil }

// newBlurWatcher wires the shared watcher core against a fake backend and a
// real server, so transition() runs exactly the code the daemon runs.
func newBlurWatcher(t *testing.T) (*focusWatcher, *fakeIME, *server.Server, *httptest.Server) {
	t.Helper()
	cfg := config.Defaults()
	cfg.IM = map[string]string{"en": imEN, "zh": imZH}
	backend := &fakeIME{current: imEN}
	srv := server.New(cfg, backend, decision.NewEngine(true, true, 0.3, cfg.Strategy.FileTypes, "en"), "test")
	w := newFocusWatcher(config.BlurConfig{
		Enable:      true,
		Watch:       []string{"openidea"},
		LeaveTarget: "zh",
	}, backend, srv)
	if w == nil {
		t.Fatal("newFocusWatcher returned nil for an enabled config")
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return w, backend, srv, ts
}

func postJSON(t *testing.T, url, body string) {
	t.Helper()
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("POST %s: http %d: %s", url, resp.StatusCode, b)
	}
}

// Leaving a watched app records the source the editor was on and switches
// to the leave target; returning resumes the exact recorded source.
func TestBlurLeaveRecordsAndReturnRestores(t *testing.T) {
	w, backend, _, _ := newBlurWatcher(t)

	w.transition("openidea", "wechat")
	if len(backend.set) != 1 || backend.set[0] != imZH {
		t.Fatalf("leave: set=%v, want a single switch to zh", backend.set)
	}
	w.mu.Lock()
	saved := w.saved
	w.mu.Unlock()
	if saved != imEN {
		t.Fatalf("leave recorded %q, want the editor's %q", saved, imEN)
	}

	w.transition("wechat", "openidea")
	if len(backend.set) != 2 || backend.set[1] != imEN {
		t.Fatalf("return: set=%v, want a restore to the recorded en", backend.set)
	}
	w.mu.Lock()
	saved = w.saved
	w.mu.Unlock()
	if saved != "" {
		t.Fatalf("restore must consume the recorded source, got %q", saved)
	}
}

// A return with nothing recorded (daemon started while on the watched app,
// or the leave was skipped) must not switch.
func TestBlurReturnWithoutSavedNoAction(t *testing.T) {
	w, backend, _, _ := newBlurWatcher(t)
	w.transition("wechat", "openidea")
	if len(backend.set) != 0 {
		t.Fatalf("unrecorded return must not switch, set=%v", backend.set)
	}
}

// Unwatched-to-unwatched transitions are none of the watcher's business.
func TestBlurIgnoresUnwatchedTransitions(t *testing.T) {
	w, backend, _, _ := newBlurWatcher(t)
	w.transition("wechat", "browser")
	w.transition("browser", "finder")
	if len(backend.set) != 0 {
		t.Fatalf("unwatched transitions must not switch, set=%v", backend.set)
	}
}

// A manual override forces a target until cleared: the watcher stands down
// entirely — no record on leave, no restore on return — so it never fights
// the user's explicit choice.
func TestBlurStandsDownDuringOverride(t *testing.T) {
	w, backend, _, ts := newBlurWatcher(t)

	postJSON(t, ts.URL+"/v1/override", `{"target":"zh"}`)
	w.transition("openidea", "wechat")
	w.transition("wechat", "openidea")
	if len(backend.set) != 0 {
		t.Fatalf("override active: watcher must yield, set=%v", backend.set)
	}

	// Clearing the override resumes normal watching: the return below has
	// nothing recorded (the leave was skipped), so still no switch.
	postJSON(t, ts.URL+"/v1/override", `{"target":"auto"}`)
	w.transition("openidea", "wechat")
	if len(backend.set) != 1 || backend.set[0] != imZH {
		t.Fatalf("after clear: leave must switch to zh, set=%v", backend.set)
	}
}

// The blur config defaults must produce a live watcher on platforms with an
// implementation; a disabled or watch-less config must produce nil.
func TestNewFocusWatcherGating(t *testing.T) {
	_, backend, srv, _ := newBlurWatcher(t)
	if newFocusWatcher(config.BlurConfig{Enable: true}, backend, srv) != nil {
		t.Fatal("empty watch list must disable the watcher")
	}
	if newFocusWatcher(config.BlurConfig{Watch: []string{"openidea"}}, backend, srv) != nil {
		t.Fatal("disabled blur must yield nil watcher")
	}
}
