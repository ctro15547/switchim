// Package config loads the switchd JSON config from ~/.switchd/config.json,
// creating a documented default on first run. Client code (VSCode, IDEA)
// never edits this file; it is the single shared source of truth for all IDEs.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// StrategyConfig tunes the decision chain. Strategies run in a fixed order:
// manual override > comment CJK > line CJK density > file type > default.
type StrategyConfig struct {
	// CharBeforeCursor enables the "last non-space char before the cursor is
	// CJK" strategy (the macOS-style continue-what-is-there signal).
	CharBeforeCursor bool `json:"charBeforeCursor"`
	// CommentCJK enables the "cursor is in a comment containing Chinese" strategy.
	CommentCJK bool `json:"commentCJK"`
	// LineCJKThreshold is the fraction of CJK chars (of non-space chars) on the
	// current line above which we switch to Chinese. 0 disables the strategy.
	LineCJKThreshold float64 `json:"lineCJKThreshold"`
	// FileTypes maps a VSCode languageId (lowercased) to a logical target.
	FileTypes map[string]string `json:"fileTypes"`
	// DefaultTarget is the fallback logical input method ("en").
	DefaultTarget string `json:"defaultTarget"`
}

// BlurConfig drives the Windows foreground watcher: when the foreground
// window leaves a watched application the input method switches to
// LeaveTarget, and returning to a watched application restores the input
// method recorded at leave time (resume semantics — the editor resumes what
// it was doing, insert-mode Chinese included). LeaveTarget is a logical
// target from the decision engine's vocabulary ("en", "zh"), so no new
// input-source bindings are introduced.
type BlurConfig struct {
	// Enable turns the foreground watcher on (where implemented: Windows,
	// macOS; see the daemon package for the per-platform mechanics).
	Enable bool `json:"enable"`
	// Watch lists the watched applications as lowercase executable
	// basenames — "openidea.exe" on Windows, "openidea" on macOS.
	Watch []string `json:"watch"`
	// LeaveTarget is the logical input method to switch to when the
	// foreground window leaves a watched application.
	LeaveTarget string `json:"leaveTarget"`
}

// Config is the on-disk configuration.
type Config struct {
	// IM maps logical names to platform input-source IDs. The decision
	// engine speaks only logical names ("en", "zh"); this map binds them
	// to whatever the current platform uses.
	IM       map[string]string `json:"im"`
	Strategy StrategyConfig    `json:"strategy"`
	Blur     BlurConfig        `json:"blur"`
	Port     int               `json:"port"`
}

// Dir is the well-known state directory.
func Dir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".switchd"), nil
}

// Path returns the default config file path.
func Path() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

// Defaults describe a stock setup per platform (darwin: ABC + Sogou,
// windows: English US keyboard + Microsoft Pinyin; see defaults_*.go) with
// the strategy chain tuned as verified by probe.
func Defaults() *Config {
	return &Config{
		IM: defaultIM(),
		Strategy: StrategyConfig{
			CharBeforeCursor: true,
			CommentCJK:       true,
			LineCJKThreshold: 0.3,
			FileTypes: map[string]string{
				"markdown":  "zh",
				"txt":       "zh",
				"plaintext": "zh",
			},
			DefaultTarget: "en",
		},
		Blur: defaultBlur(),
		Port: 41110,
	}
}

// Load reads cfgPath (or the default path when empty). A missing file is
// created with defaults; fields absent from an existing file keep their
// defaults, so the config can shrink to just the lines you care about.
func Load(cfgPath string) (*Config, string, error) {
	if cfgPath == "" {
		var err error
		cfgPath, err = Path()
		if err != nil {
			return nil, "", err
		}
	}
	cfg := Defaults()
	data, err := os.ReadFile(cfgPath)
	if os.IsNotExist(err) {
		if err := Save(cfgPath, cfg); err != nil {
			return nil, cfgPath, fmt.Errorf("write default config: %w", err)
		}
		return cfg, cfgPath, nil
	}
	if err != nil {
		return nil, cfgPath, err
	}
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, cfgPath, fmt.Errorf("parse %s: %w", cfgPath, err)
	}
	return cfg, cfgPath, nil
}

// Save writes cfg as indented JSON, creating parent directories.
func Save(cfgPath string, cfg *Config) error {
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(cfgPath, append(data, '\n'), 0o644)
}
