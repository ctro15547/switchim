//go:build darwin

package main

// LaunchAgent-based "start at login" support. The agent points at this
// binary inside the .app bundle, so the bundle must live at a stable path
// (drag to /Applications) for auto-start to survive reboots.

import (
	"fmt"
	"os"
	"path/filepath"
)

const agentLabel = "com.switchim.app"

func agentPlistPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents", agentLabel+".plist")
}

// AutostartEnabled reports whether the LaunchAgent plist exists.
func AutostartEnabled() bool {
	_, err := os.Stat(agentPlistPath())
	return err == nil
}

// SetAutostart writes/removes the LaunchAgent plist. We deliberately do
// NOT launchctl load it: RunAtLoad would immediately spawn a second menu
// bar icon. macOS reads LaunchAgents at login, which is exactly the
// "start at login" contract.
func SetAutostart(enable bool) error {
	path := agentPlistPath()
	if !enable {
		err := os.Remove(path)
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
	<array>
		<string>%s</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
</dict>
</plist>
`, agentLabel, self)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(plist), 0o644); err != nil {
		return err
	}
	return nil
}
