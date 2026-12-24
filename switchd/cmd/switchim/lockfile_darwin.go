//go:build darwin

package main

import (
	"log"
	"os"
	"path/filepath"
	"syscall"
)

// lockFile stays open for the process lifetime; the kernel releases the
// flock on exit, so no stale lock survives a crash.
var lockFile *os.File

func acquireSingleInstance() {
	dir, err := configDir()
	if err != nil {
		return
	}
	_ = os.MkdirAll(dir, 0o755)
	f, err := os.OpenFile(filepath.Join(dir, "switchim.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		log.Printf("single-instance lock: %v", err)
		return
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		log.Printf("another switchim instance is running; exiting")
		os.Exit(0)
	}
	lockFile = f
}
