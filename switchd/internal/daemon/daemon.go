// Package daemon assembles and runs the switchd HTTP service. It is shared
// by the switchd CLI and the switchim menu bar app so both drive exactly the
// same wiring: config load, engine, server, singleton check, endpoint file
// and vim hook shims.
package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"time"

	"switchd/internal/config"
	"switchd/internal/decision"
	"switchd/internal/ime"
	"switchd/internal/server"
)

// ErrAlreadyRunning is returned by Start when another switchd instance
// already owns the port and answers health checks.
var ErrAlreadyRunning = errors.New("daemon: another instance is already running")

const DefaultPort = 41110

// Options configures a Daemon. Zero values mean "from config file".
type Options struct {
	ConfigPath string
	Port       int // 0 = config value, then DefaultPort
}

// Daemon is one assembled service instance.
type Daemon struct {
	cfg     *config.Config
	cfgPath string
	port    int
	backend ime.Backend
	srv     *server.Server
	watcher *focusWatcher // nil when the blur feature is disabled or unsupported
	hs      *http.Server
	ln      net.Listener

	mu      sync.Mutex
	running bool
	done    chan struct{}
}

// New loads configuration and assembles the service without binding.
func New(opts Options) (*Daemon, error) {
	cfg, cfgPath, err := config.Load(opts.ConfigPath)
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	backend := ime.NewDefault()
	if backend == nil {
		return nil, fmt.Errorf("no ime backend for %s", runtime.GOOS)
	}
	port := opts.Port
	if port == 0 {
		port = cfg.Port
	}
	if port == 0 {
		port = DefaultPort
	}
	engine := decision.NewEngine(
		cfg.Strategy.CharBeforeCursor,
		cfg.Strategy.CommentCJK,
		cfg.Strategy.LineCJKThreshold,
		cfg.Strategy.FileTypes,
		cfg.Strategy.DefaultTarget,
	)
	srv := server.New(cfg, backend, engine, Version)
	return &Daemon{
		cfg:     cfg,
		cfgPath: cfgPath,
		port:    port,
		backend: backend,
		srv:     srv,
		watcher: newFocusWatcher(cfg.Blur, backend, srv),
	}, nil
}

// Port is the port Start will bind (or has bound).
func (d *Daemon) Port() int { return d.port }

// IMBinding returns the input-source ID currently bound to a logical target
// ("en", "zh"); "" when unbound.
func (d *Daemon) IMBinding(logical string) string { return d.srv.IMBinding(logical) }

// ListSources returns the platform input sources currently enabled on this
// machine. It talks to the backend directly, so it works even when another
// process owns the HTTP port (the tray app attaches to a running CLI).
func (d *Daemon) ListSources(ctx context.Context) ([]ime.Source, error) {
	return d.backend.ListEnabled(ctx)
}

// SetIMBinding rebinds a logical target to a platform input-source ID: the
// running server picks it up in place and the change is persisted to the
// config file, so it survives restarts. The next switch to that logical
// target uses the new source.
func (d *Daemon) SetIMBinding(logical, id string) error {
	if id == "" {
		return errors.New("daemon: empty input-source id")
	}
	d.srv.SetIMBinding(logical, id)
	if err := config.Save(d.cfgPath, d.cfg); err != nil {
		return fmt.Errorf("save config: %w", err)
	}
	return nil
}

// Start performs the singleton check, binds, publishes the endpoint file
// and vim shims, then serves in the background. Use Stop or Wait afterwards.
func (d *Daemon) Start() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.running {
		return nil
	}
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(d.port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		if probeHealth(d.port) {
			return ErrAlreadyRunning
		}
		return fmt.Errorf("listen %s: %w", addr, err)
	}
	d.ln = ln
	d.hs = &http.Server{Handler: d.srv.Handler(), ReadHeaderTimeout: 2 * time.Second}
	if err := writeEndpoint(d.port); err != nil {
		log.Printf("warn: write endpoint file: %v", err)
	}
	if err := writeShims(); err != nil {
		log.Printf("warn: write vim shims: %v", err)
	}
	warnMissingEnglishKeyboard(d.backend)
	if d.watcher != nil {
		d.watcher.Start()
		log.Printf("blur: watching %v (leave -> %s, return restores what was left)",
			d.cfg.Blur.Watch, d.cfg.Blur.LeaveTarget)
	}
	d.running = true
	d.done = make(chan struct{})
	go func() {
		defer close(d.done)
		if err := d.hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("serve: %v", err)
		}
		d.mu.Lock()
		d.running = false
		d.mu.Unlock()
		removeEndpoint()
	}()
	log.Printf("switchd %s listening on %s (config: %s, backend: %s)", Version, addr, d.cfgPath, d.backend.Name())
	return nil
}

// Stop shuts the service down gracefully and cleans the endpoint file.
func (d *Daemon) Stop() {
	d.mu.Lock()
	hs, ln, running := d.hs, d.ln, d.running
	d.mu.Unlock()
	if !running {
		return
	}
	// Stop the watcher first: no blur switch should race the HTTP shutdown.
	if d.watcher != nil {
		d.watcher.Stop()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = hs.Shutdown(ctx)
	_ = ln.Close()
	select {
	case <-d.done:
	case <-time.After(3 * time.Second):
	}
}

// Wait blocks until the service has stopped.
func (d *Daemon) Wait() {
	d.mu.Lock()
	done := d.done
	d.mu.Unlock()
	if done != nil {
		<-done
	}
}

// Running reports whether an instance currently serves this port.
func (d *Daemon) Running() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.running
}

// Running checks whether any switchd answers on the well-known port.
func Running() bool {
	return probeHealth(EndpointPort())
}

// Version is overridden at build time of the consumers; keep in sync.
var Version = "dev"

// EndpointPort resolves the daemon port: endpoint file first, default second.
func EndpointPort() int {
	if path, err := endpointPath(); err == nil {
		if data, err := os.ReadFile(path); err == nil {
			var ep struct {
				Port int `json:"port"`
			}
			if json.Unmarshal(data, &ep) == nil && ep.Port > 0 {
				return ep.Port
			}
		}
	}
	return DefaultPort
}

// URL is the base URL of the (assumed running) daemon.
func URL() string { return "http://127.0.0.1:" + strconv.Itoa(EndpointPort()) }

func endpointPath() (string, error) {
	dir, err := config.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "endpoint.json"), nil
}

// writeShims generates stable-path executables for VSCodeVim's settings:
// obtainIMCmd/switchIMCmd must be plain executable paths, and the daemon
// binary lives wherever the user put it — so we publish something under
// ~/.switchd/bin/ that dispatches to this binary (sh scripts on macOS, a
// binary copy on Windows; see shims_*.go).
func writeShims() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	self, err = filepath.Abs(self)
	if err != nil {
		return err
	}
	dir, err := config.Dir()
	if err != nil {
		return err
	}
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		return err
	}
	return writePlatformShims(self, bin)
}

func writeEndpoint(port int) error {
	path, err := endpointPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, _ := json.MarshalIndent(map[string]any{"port": port, "pid": os.Getpid(), "version": Version}, "", "  ")
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

func removeEndpoint() {
	if path, err := endpointPath(); err == nil {
		_ = os.Remove(path)
	}
}

// probeHealth reports whether a switchd answers on the given port.
func probeHealth(port int) bool {
	client := &http.Client{Timeout: 500 * time.Millisecond}
	resp, err := client.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/v1/health")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var body struct {
		OK bool `json:"ok"`
	}
	return json.NewDecoder(resp.Body).Decode(&body) == nil && body.OK
}
