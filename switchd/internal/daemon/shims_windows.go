//go:build windows

package daemon

import (
	"io"
	"os"
	"path/filepath"
	"strings"
)

// writePlatformShims copies this binary to ~/.switchd/bin/vim-im.exe so
// VSCodeVim can point at a stable path regardless of where the daemon
// lives. Plain .exe + argv is the only form Node's child_process reliably
// spawns for obtainIMCmd/switchIMCmd (recent Node refuses shell-less .cmd
// launch), and VSCodeVim splits the configured command on spaces before
// exec'ing it, so the settings read:
//
//	"vim.autoSwitchInputMethod.obtainIMCmd": "<home>\\.switchd\\bin\\vim-im.exe im get",
//	"vim.autoSwitchInputMethod.switchIMCmd": "<home>\\.switchd\\bin\\vim-im.exe im switch {im}"
func writePlatformShims(self, bin string) error {
	target := filepath.Join(bin, "vim-im.exe")
	if strings.EqualFold(self, target) {
		return nil
	}
	src, err := os.Open(self)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	defer dst.Close()
	_, err = io.Copy(dst, src)
	return err
}
