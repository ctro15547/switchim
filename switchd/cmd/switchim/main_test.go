package main

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The retention rule: files strictly older than logKeepDays before `now`'s
// midnight are removed; the boundary day and anything newer stay, and names
// that do not match the daily pattern (the legacy switchim.log, other files)
// are never touched.
func TestRemoveOldLogs(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 13, 21, 30, 0, 0, time.Local)

	write := func(name string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("log"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// 7 days before today's midnight: the boundary, kept ("7 天（不含）前").
	kept := []string{
		"switchim-2026-11-13.log", // today
		"switchim-2026-11-06.log", // exactly logKeepDays back
		"switchim.log",            // legacy single file
		"config.json",             // not ours
	}
	// anything older than the boundary goes
	removed := []string{"switchim-2026-11-05.log", "switchim-2026-10-31.log", "switchim-2025-11-13.log"}
	for _, name := range append(kept, removed...) {
		write(name)
	}

	log.SetOutput(io.Discard)
	removeOldLogs(dir, now)

	for _, name := range kept {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("%s must be kept, got removed: %v", name, err)
		}
	}
	for _, name := range removed {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("%s must be removed", name)
		}
	}
}

// The daily file name: appends to the same file within one day instead of
// creating a new one per open.
func TestOpenLogFileName(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 13, 8, 0, 0, 0, time.Local)

	f := openLogFile(dir, now)
	if f == nil {
		t.Fatal("openLogFile returned nil")
	}
	want := filepath.Join(dir, "switchim-2026-11-13.log")
	if f.Name() != want {
		t.Fatalf("name %q, want %q", f.Name(), want)
	}
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("file not created: %v", err)
	}

	later := openLogFile(dir, now.Add(time.Hour))
	if later.Name() != want {
		t.Fatalf("same day must reuse the file name, got %q", later.Name())
	}
	f.Close()
	later.Close()
}
