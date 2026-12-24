//go:build windows

package main

import (
	"errors"
	"log"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// lockHandle stays open for the process lifetime: the lock file is opened
// with no sharing allowed, so a second instance's CreateFile fails with
// ERROR_SHARING_VIOLATION while the OS releases our hold on exit — the same
// crash-safe contract as the macOS flock.
var lockHandle windows.Handle

func acquireSingleInstance() {
	dir, err := configDir()
	if err != nil {
		return
	}
	_ = os.MkdirAll(dir, 0o755)
	p16, err := windows.UTF16PtrFromString(filepath.Join(dir, "switchim.lock"))
	if err != nil {
		log.Printf("single-instance lock: %v", err)
		return
	}
	h, err := windows.CreateFile(p16, windows.GENERIC_WRITE, 0, nil,
		windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		if errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
			log.Printf("another switchim instance is running; exiting")
			os.Exit(0)
		}
		log.Printf("single-instance lock: %v", err)
		return
	}
	lockHandle = h
}
