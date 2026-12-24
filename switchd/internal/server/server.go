// Package server exposes switchd's versioned HTTP API on 127.0.0.1.
// All IDE clients (VSCode today, IDEA later) talk to these endpoints.
//
// Endpoints:
//
//	GET  /v1/health    -> {"ok":true,"version":...,"backend":...}
//	GET  /v1/current   -> {"id":...,"logical":"zh"}
//	GET  /v1/phase     -> {"phase":"insert"|"normal","seq":N}
//	GET  /v1/sources   -> {"sources":[{"id","name"}...]}
//	POST /v1/switch    {"logical":"zh"} | {"id":"..."}  -> {"ok":true,...}
//	POST /v1/decide    {"event":"enter-insert","features":{...}} -> {"target","reason","id","switched"}
//	POST /v1/override  {"target":"zh"|"en"|"auto"}      -> {"override":...}
//
// /v1/decide is the main entry point: it runs the strategy chain and, by
// default, performs the switch in the same call so clients pay one round trip.
package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"switchd/internal/config"
	"switchd/internal/decision"
	"switchd/internal/ime"
)

const maxDecideTimeout = 3 * time.Second

type Server struct {
	cfg     *config.Config
	backend ime.Backend
	engine  *decision.Engine
	version string

	mu       sync.Mutex // serializes override reads/writes and switching
	override string     // "auto", "zh" or "en"
	phase    string     // vim phase as inferred from VSCodeVim's own switch calls
	phaseSeq uint64     // bumped on every phase transition; clients poll this

	imMu sync.RWMutex // guards the cfg.IM map: handlers read while the menu bar app rebinds
}

// Vim phases are tracked from VSCodeVim's autoSwitchInputMethod calls:
//
//   - GET /v1/obtain (vim's obtainIMCmd, called on EVERY leave-insert)
//     marks the leave: phase -> normal, and returns pendingMarker instead
//     of the real input-source ID.
//   - vim stores that marker as its savedIMKey, and since the marker never
//     equals defaultIM, its resumeIM() calls switchIMCmd with the marker on
//     EVERY enter-insert — even when the previous IM was the English layout
//     (a case where vanilla vim issues no call at all). POST /v1/switch
//     with the marker means "entered insert": phase -> insert, and the
//     extension's refinement decides zh/en from there.
//
// Context keys like vim.mode are not readable from extension code, so this
// turn of vim's own machinery is our only complete mode-change signal.
const pendingMarker = "__switchd_pending__"

const (
	PhaseNormal = "normal"
	PhaseInsert = "insert"
)

func New(cfg *config.Config, backend ime.Backend, engine *decision.Engine, version string) *Server {
	return &Server{cfg: cfg, backend: backend, engine: engine, version: version, override: "auto", phase: PhaseNormal}
}

// setPhase transitions the phase, bumping seq when it actually changes.
func (s *Server) setPhase(next string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if next != s.phase {
		s.phase = next
		s.phaseSeq++
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", s.handleHealth)
	mux.HandleFunc("GET /v1/current", s.handleCurrent)
	mux.HandleFunc("GET /v1/obtain", s.handleObtain)
	mux.HandleFunc("GET /v1/phase", s.handlePhase)
	mux.HandleFunc("GET /v1/sources", s.handleSources)
	mux.HandleFunc("POST /v1/switch", s.handleSwitch)
	mux.HandleFunc("POST /v1/decide", s.handleDecide)
	mux.HandleFunc("POST /v1/override", s.handleOverride)
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decodeJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	return dec.Decode(v)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"version": s.version,
		"backend": s.backend.Name(),
	})
}

// IMBinding returns the input-source ID bound to a logical target
// ("en", "zh"); "" when unbound.
func (s *Server) IMBinding(logical string) string {
	s.imMu.RLock()
	defer s.imMu.RUnlock()
	return s.cfg.IM[logical]
}

// SetIMBinding rebinds a logical target to a platform input-source ID in the
// live config. The change takes effect on the next switch; no restart needed.
func (s *Server) SetIMBinding(logical, id string) {
	s.imMu.Lock()
	defer s.imMu.Unlock()
	s.cfg.IM[logical] = id
}

func (s *Server) logicalFor(id string) string {
	s.imMu.RLock()
	defer s.imMu.RUnlock()
	for logical, mapped := range s.cfg.IM {
		if mapped == id {
			return logical
		}
	}
	return ""
}

func (s *Server) handleCurrent(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), maxDecideTimeout)
	defer cancel()
	id, err := s.backend.GetActive(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": id, "logical": s.logicalFor(id)})
}

func (s *Server) handleSources(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), maxDecideTimeout)
	defer cancel()
	sources, err := s.backend.ListEnabled(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sources": sources})
}

type switchRequest struct {
	Logical string `json:"logical"`
	ID      string `json:"id"`
	// Source marks requests coming from VSCodeVim's autoSwitchInputMethod
	// hooks ("vim"); only those update the vim phase.
	Source string `json:"source,omitempty"`
}

func (s *Server) handlePhase(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"phase": s.phase,
		"seq":   s.phaseSeq,
	})
}

// handleObtain serves vim's obtainIMCmd: it marks the leave-insert and
// returns the pending marker (plain text) that vim will hand back to
// switchIMCmd on the next enter-insert.
func (s *Server) handleObtain(w http.ResponseWriter, _ *http.Request) {
	s.setPhase(PhaseNormal)
	w.Header().Set("Content-Type", "text/plain")
	_, _ = w.Write([]byte(pendingMarker))
}

// trackPhase infers the vim phase from a real input-source switch (used by
// direct switch calls and kept for compatibility with the old inference).
func (s *Server) trackPhase(id string) {
	target := s.logicalFor(id)
	if target == "" {
		target = id
	}
	next := PhaseInsert
	if target == decision.TargetEN {
		next = PhaseNormal
	}
	s.setPhase(next)
}

// Override returns the current manual override ("auto", "zh" or "en").
// The foreground watcher checks it so that a manually forced target is
// never fought over by automatic switching.
func (s *Server) Override() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.override
}

// switchTo activates id (logical is informational, for responses and phase
// tracking), skipping when already on the target: vim re-issues
// switch-to-default on every leave-insert even when nothing needs to
// change, and the watcher fires on focus changes that may not require a
// switch either. Serialized on s.mu; bounded by its own timeout so both
// the HTTP handlers and the watcher can call it safely. source marks the
// caller: only "vim" updates the vim phase ("blur" and others never do).
// HKLs compare case-insensitively — a user config may hold "e0200804".
// Phase tracking happens after s.mu is released: setPhase takes the same
// non-reentrant mutex.
func (s *Server) switchTo(id, logical, source string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), maxDecideTimeout)
	defer cancel()
	s.mu.Lock()
	current, err := s.backend.GetActive(ctx)
	if err == nil && strings.EqualFold(current, id) {
		s.mu.Unlock()
		if source == "vim" {
			s.trackPhase(id)
		}
		return false, nil
	}
	err = s.backend.SetActive(ctx, id)
	s.mu.Unlock()
	if err != nil {
		return false, err
	}
	if source == "vim" {
		s.trackPhase(id)
	}
	return true, nil
}

// SwitchLogical switches to the input source bound to a logical target
// ("en", "zh"). It is the foreground watcher's entry point, kept off the
// HTTP mux so watcher switches cannot be triggered externally.
func (s *Server) SwitchLogical(logical, source string) (bool, error) {
	id := s.IMBinding(logical)
	if id == "" {
		return false, fmt.Errorf("config: no input source bound to logical target %q", logical)
	}
	return s.switchTo(id, logical, source)
}

// SwitchSource activates a concrete input-source id; the foreground
// watcher's restore path uses it to resume the exact source recorded at
// leave time, which may not be bound to any logical target.
func (s *Server) SwitchSource(id, source string) (bool, error) {
	if id == "" {
		return false, fmt.Errorf("server: empty input-source id")
	}
	return s.switchTo(id, s.logicalFor(id), source)
}

func (s *Server) setActive(w http.ResponseWriter, id, logical, source string) {
	switched, err := s.switchTo(id, logical, source)
	if err != nil {
		status := http.StatusInternalServerError
		if err == ime.ErrSourceNotFound {
			status = http.StatusBadRequest
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id, "logical": logical, "switched": switched})
}

func (s *Server) handleSwitch(w http.ResponseWriter, r *http.Request) {
	var req switchRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad json: "+err.Error())
		return
	}
	id, logical := req.ID, req.Logical
	if logical != "" {
		if id = s.IMBinding(logical); id == "" {
			writeError(w, http.StatusBadRequest, "unknown logical target: "+logical)
			return
		}
	}
	if id == "" {
		writeError(w, http.StatusBadRequest, "need \"logical\" or \"id\"")
		return
	}
	// The pending marker from vim's resumeIM means "entered insert" — no
	// switch happens here; the extension's refinement picks the target.
	if id == pendingMarker {
		s.setPhase(PhaseInsert)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id, "logical": "", "pending": true})
		return
	}
	if logical == "" {
		logical = s.logicalFor(id)
	}
	s.setActive(w, id, logical, req.Source)
}

type decideRequest struct {
	Event    string            `json:"event"`
	Features decision.Features `json:"features"`
	Switch   *bool             `json:"switch,omitempty"` // default true
}

func (s *Server) handleDecide(w http.ResponseWriter, r *http.Request) {
	var req decideRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad json: "+err.Error())
		return
	}
	if req.Event != decision.EventEnterInsert && req.Event != decision.EventLeaveInsert {
		writeError(w, http.StatusBadRequest, "event must be \"enter-insert\" or \"leave-insert\"")
		return
	}

	s.mu.Lock()
	override := s.override
	s.mu.Unlock()

	var result decision.Result
	if override == decision.TargetZH || override == decision.TargetEN {
		result = decision.Result{Target: override, Reason: "override"}
	} else {
		result = s.engine.Decide(req.Event, req.Features)
	}

	id := s.IMBinding(result.Target)
	if id == "" {
		writeError(w, http.StatusInternalServerError, "config: no input source bound to logical target \""+result.Target+"\"")
		return
	}

	switched := false
	if req.Switch == nil || *req.Switch {
		ctx, cancel := context.WithTimeout(r.Context(), maxDecideTimeout)
		defer cancel()
		s.mu.Lock()
		// Skip when already on target: the common enter-insert refinement
		// agrees with VSCodeVim's restore, and a redundant osascript round
		// trip is pure latency.
		current, err := s.backend.GetActive(ctx)
		if err == nil && current == id {
			s.mu.Unlock()
			writeJSON(w, http.StatusOK, map[string]any{
				"target":   result.Target,
				"reason":   result.Reason,
				"id":       id,
				"switched": false,
			})
			return
		}
		err = s.backend.SetActive(ctx, id)
		s.mu.Unlock()
		if err != nil {
			status := http.StatusInternalServerError
			if err == ime.ErrSourceNotFound {
				status = http.StatusBadRequest
			}
			writeError(w, status, err.Error())
			return
		}
		switched = true
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"target":   result.Target,
		"reason":   result.Reason,
		"id":       id,
		"switched": switched,
	})
}

func (s *Server) handleOverride(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Target string `json:"target"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "bad json: "+err.Error())
		return
	}
	if req.Target != "auto" && req.Target != decision.TargetZH && req.Target != decision.TargetEN {
		writeError(w, http.StatusBadRequest, "target must be \"zh\", \"en\" or \"auto\"")
		return
	}
	s.mu.Lock()
	s.override = req.Target
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]string{"override": req.Target})
}
