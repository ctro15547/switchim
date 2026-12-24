//go:build windows

package main

// Registry Run-key "start at login" support. The value points at this
// binary, so it must live at a stable path for auto-start to survive
// reboots.

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows/registry"
)

const (
	runKeyPath    = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValueName  = "SwitchIM"
)

// AutostartEnabled reports whether the Run value exists.
func AutostartEnabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetStringValue(runValueName)
	return err == nil && v != ""
}

// SetAutostart writes/removes the HKCU Run value. We deliberately do not
// spawn anything: the OS starts us at login, which is exactly the
// "start at login" contract.
func SetAutostart(enable bool) error {
	if !enable {
		k, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
		if err != nil {
			if errors.Is(err, registry.ErrNotExist) {
				return nil // no Run key = nothing enabled
			}
			return err
		}
		defer k.Close()
		if err := k.DeleteValue(runValueName); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(runValueName, fmt.Sprintf(`"%s"`, self))
}
