package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"switchd/internal/config"
	"switchd/internal/decision"
	"switchd/internal/ime"
)

type fakeBackend struct {
	current  string
	setCalls []string
}

func (f *fakeBackend) Name() string { return "fake" }
func (f *fakeBackend) GetActive(_ context.Context) (string, error) {
	return f.current, nil
}
func (f *fakeBackend) SetActive(_ context.Context, id string) error {
	f.current = id
	f.setCalls = append(f.setCalls, id)
	return nil
}
func (f *fakeBackend) ListEnabled(_ context.Context) ([]ime.Source, error) { return nil, nil }

const (
	imEN = "com.apple.keylayout.ABC"
	imZH = "com.sogou.inputmethod.sogou.pinyin"
)

func newTestServer(t *testing.T) (*Server, *fakeBackend, *httptest.Server) {
	t.Helper()
	cfg := config.Defaults()
	// Pin the bindings to the test constants: Defaults() is per-platform
	// and these tests must behave identically on every OS.
	cfg.IM = map[string]string{"en": imEN, "zh": imZH}
	backend := &fakeBackend{current: imEN}
	srv := New(cfg, backend, decision.NewEngine(true, true, 0.3, cfg.Strategy.FileTypes, "en"), "test")
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, backend, ts
}

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

func post(t *testing.T, url, body string) (int, string) {
	t.Helper()
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func phaseOf(t *testing.T, ts *httptest.Server) (string, float64) {
	t.Helper()
	code, body := get(t, ts.URL+"/v1/phase")
	if code != 200 {
		t.Fatalf("phase http %d: %s", code, body)
	}
	var p struct {
		Phase string  `json:"phase"`
		Seq   float64 `json:"seq"`
	}
	if err := json.Unmarshal([]byte(body), &p); err != nil {
		t.Fatal(err)
	}
	return p.Phase, p.Seq
}

// The full vim conversation for one enter/leave cycle with an English
// previous IM — the case vanilla vim is silent about and the reason the
// pending-marker handshake exists.
func TestVimCycleWithEnglishPreviousIM(t *testing.T) {
	_, backend, ts := newTestServer(t)

	// Leave insert: obtain always fires, marks normal, returns the marker.
	code, body := get(t, ts.URL+"/v1/obtain")
	if code != 200 || strings.TrimSpace(body) != pendingMarker {
		t.Fatalf("obtain: http %d body %q", code, body)
	}
	if phase, _ := phaseOf(t, ts); phase != PhaseNormal {
		t.Fatalf("after obtain: phase=%s, want normal", phase)
	}
	// switchToDefaultIM re-issues switch(ABC); already on ABC -> no-op.
	code, body = post(t, ts.URL+"/v1/switch", `{"id":"`+imEN+`","source":"vim"}`)
	if code != 200 {
		t.Fatalf("switch en: http %d %s", code, body)
	}

	// Enter insert on a Chinese line: vim resumes savedIMKey (the marker)
	// even though the previous IM was English — this is the signal that
	// used to be missing.
	code, body = post(t, ts.URL+"/v1/switch", `{"id":"`+pendingMarker+`","source":"vim"}`)
	if code != 200 {
		t.Fatalf("switch marker: http %d %s", code, body)
	}
	phase, seq := phaseOf(t, ts)
	if phase != PhaseInsert {
		t.Fatalf("after marker: phase=%s, want insert", phase)
	}
	if seq != 1 {
		t.Fatalf("seq=%v, want 1 (normal->insert transition)", seq)
	}
	// No real switch may happen for the marker itself.
	if len(backend.setCalls) != 0 {
		t.Fatalf("marker must not switch IM, setCalls=%v", backend.setCalls)
	}

	// The extension's refinement then decides and switches.
	code, body = post(t, ts.URL+"/v1/decide", `{"event":"enter-insert","features":{"inComment":true,"commentHasCJK":true}}`)
	if code != 200 {
		t.Fatalf("decide: http %d %s", code, body)
	}
	var d struct {
		Target string `json:"target"`
	}
	json.Unmarshal([]byte(body), &d)
	if d.Target != decision.TargetZH || backend.current != imZH {
		t.Fatalf("refinement: target=%s current=%s, want zh/%s", d.Target, backend.current, imZH)
	}

	// Leave again: obtain (normal) then switch-to-default (no-op skip).
	get(t, ts.URL+"/v1/obtain")
	post(t, ts.URL+"/v1/switch", `{"id":"`+imEN+`","source":"vim"}`)
	if phase, seq2 := phaseOf(t, ts); phase != PhaseNormal || seq2 != 2 {
		t.Fatalf("second leave: phase=%s seq=%v, want normal/2", phase, seq2)
	}
}

func TestVimCycleWithChinesePreviousIM(t *testing.T) {
	_, backend, ts := newTestServer(t)
	backend.current = imZH

	// Enter insert while previous IM was Chinese: vim switch(zh) directly.
	code, _ := post(t, ts.URL+"/v1/switch", `{"id":"`+imZH+`","source":"vim"}`)
	if code != 200 {
		t.Fatalf("switch zh: http %d", code)
	}
	if phase, _ := phaseOf(t, ts); phase != PhaseInsert {
		t.Fatalf("phase=%s, want insert", phase)
	}

	// Refinement on an English line switches back.
	post(t, ts.URL+"/v1/decide", `{"event":"enter-insert","features":{"fileType":"go","lineText":"const x = 1;"}}`)
	if backend.current != imEN {
		t.Fatalf("current=%s, want en after refinement", backend.current)
	}
}

func TestDecideSkipsWhenAlreadyOnTarget(t *testing.T) {
	_, backend, ts := newTestServer(t)
	backend.current = imEN
	_, body := post(t, ts.URL+"/v1/decide", `{"event":"enter-insert","features":{}}`)
	var d struct {
		Switched bool `json:"switched"`
	}
	json.Unmarshal([]byte(body), &d)
	if d.Switched {
		t.Fatalf("decide should skip when already on target, body=%s", body)
	}
	if len(backend.setCalls) != 0 {
		t.Fatalf("no SetActive expected, got %v", backend.setCalls)
	}
}

func TestOverrideWinsOverStrategies(t *testing.T) {
	_, backend, ts := newTestServer(t)
	backend.current = imEN
	post(t, ts.URL+"/v1/override", `{"target":"zh"}`)
	_, body := post(t, ts.URL+"/v1/decide", `{"event":"enter-insert","features":{"fileType":"go"}}`)
	var d struct {
		Reason string `json:"reason"`
	}
	json.Unmarshal([]byte(body), &d)
	if d.Reason != "override" {
		t.Fatalf("reason=%s, want override", d.Reason)
	}
}

func TestDecideAcceptsDerivedSignals(t *testing.T) {
	_, backend, ts := newTestServer(t)
	backend.current = imEN
	code, body := post(t, ts.URL+"/v1/decide", `{"event":"enter-insert","features":{"fileType":"go","inComment":true,"commentHasCJK":true,"signals":{"lineEmpty":false,"lineHasCJK":true}}}`)
	if code != 200 {
		t.Fatalf("decide signals: http %d %s", code, body)
	}
	var d struct {
		Target string `json:"target"`
		Reason string `json:"reason"`
	}
	json.Unmarshal([]byte(body), &d)
	if d.Target != decision.TargetZH || d.Reason != "comment-cjk" {
		t.Fatalf("signals decide: target=%s reason=%s", d.Target, d.Reason)
	}
	if backend.current != imZH {
		t.Fatalf("current=%s, want zh", backend.current)
	}
}

// The foreground watcher switches with source "blur", which must never
// move the vim phase — the phase belongs to VSCodeVim's own hook chain.
func TestSwitchLogicalBlurKeepsPhaseAndSkips(t *testing.T) {
	srv, backend, ts := newTestServer(t)
	phase, seq := phaseOf(t, ts)

	switched, err := srv.SwitchLogical("zh", "blur")
	if err != nil || !switched {
		t.Fatalf("switch zh: switched=%v err=%v", switched, err)
	}
	if backend.current != imZH {
		t.Fatalf("current=%s, want zh", backend.current)
	}
	if p, s := phaseOf(t, ts); p != phase || s != seq {
		t.Fatalf("phase changed on blur switch: %s/%v -> %s/%v", phase, seq, p, s)
	}

	// Already on target: pure skip, no SetActive round trip.
	switched, err = srv.SwitchLogical("zh", "blur")
	if err != nil || switched {
		t.Fatalf("second switch should skip: switched=%v err=%v", switched, err)
	}
	if len(backend.setCalls) != 1 {
		t.Fatalf("setCalls=%v, want a single switch", backend.setCalls)
	}
}

// HKL-style ids may differ in case from the config; the skip comparison is
// case-insensitive (the Windows backend's own verify loop matches that).
func TestSwitchLogicalSkipIsCaseInsensitive(t *testing.T) {
	srv, backend, _ := newTestServer(t)
	srv.cfg.IM["zh"] = "E0200804"
	backend.current = "e0200804"
	switched, err := srv.SwitchLogical("zh", "blur")
	if err != nil || switched {
		t.Fatalf("case-variant id must skip: switched=%v err=%v", switched, err)
	}
	if len(backend.setCalls) != 0 {
		t.Fatalf("setCalls=%v, want none", backend.setCalls)
	}
}

func TestSwitchLogicalUnboundTarget(t *testing.T) {
	srv, backend, _ := newTestServer(t)
	if _, err := srv.SwitchLogical("fr", "blur"); err == nil {
		t.Fatal("unbound logical target must error")
	}
	if len(backend.setCalls) != 0 {
		t.Fatalf("setCalls=%v, want none", backend.setCalls)
	}
}

// The restore path switches by concrete input-source id — the recorded one
// may not be bound to any logical target at all.
func TestSwitchSourceResumesRecordedID(t *testing.T) {
	srv, backend, _ := newTestServer(t)
	switched, err := srv.SwitchSource("E0200804", "blur")
	if err != nil || !switched {
		t.Fatalf("restore: switched=%v err=%v", switched, err)
	}
	if backend.current != "E0200804" {
		t.Fatalf("current=%s, want the recorded id", backend.current)
	}
}
