//go:build darwin

package daemon

import (
	"os"
	"path/filepath"
	"strings"
)

// writePlatformShims publishes ~/.switchd/bin/vim-im-get and vim-im-switch,
// sh scripts that exec this binary. VSCodeVim's obtainIMCmd/switchIMCmd
// need plain executable paths and the daemon lives wherever the user put it.
func writePlatformShims(self, bin string) error {
	selfQuoted := "'" + strings.ReplaceAll(self, "'", `'\''`) + "'"
	shims := map[string]string{
		"vim-im-get":    "#!/bin/sh\nexec " + selfQuoted + " im get \"$@\"\n",
		"vim-im-switch": "#!/bin/sh\nexec " + selfQuoted + " im switch \"$@\"\n",
	}
	for name, content := range shims {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(content), 0o755); err != nil {
			return err
		}
	}
	return nil
}
