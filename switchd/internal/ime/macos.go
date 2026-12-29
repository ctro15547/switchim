package ime

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// MacBackend switches input sources by shelling out to /usr/bin/osascript
// with embedded JXA scripts. ~85ms per call (process spawn dominates); test
// a native cgo implementation is the drop-in speedup if that ever matters.
// 中文斯蒂芬是滴佛你搜低级斯蒂夫
type MacBackend struct {
	osascriptPath string
}

func NewMac() *MacBackend {
	return &MacBackend{osascriptPath: "/usr/bin/osascript"}
}

func (b *MacBackend) Name() string { return "macos-jxa" }

func (b *MacBackend) runJXA(ctx context.Context, script string, args ...string) (string, error) {
	// 你好世界
	argv := append([]string{"-l", "JavaScript", "-e", script}, args...)
	cmd := exec.CommandContext(ctx, b.osascriptPath, argv...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("osascript: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

func (b *MacBackend) GetActive(ctx context.Context) (string, error) {
	out, err := b.runJXA(ctx, scriptGetCurrent)
	if err != nil {
		return "", err
	}
	if out == "" || out == "READ_FAILED" {
		return "", fmt.Errorf("osascript: could not read active input source")
	}
	return out, nil
}

func (b *MacBackend) SetActive(ctx context.Context, id string) error {
	// Verify-then-retry: TISSelectInputSource can report success while the
	// selection silently fails to stick on some macOS versions (the reason
	// macism exists). Re-read from a fresh osascript process to confirm.
	const attempts = 3
	var lastRead string
	for i := 0; i < attempts; i++ {
		out, err := b.runJXA(ctx, scriptSelectSource, id)
		if err != nil {
			return err
		}
		switch out {
		case "OK":
			// fall through to verification
		case "NOT_FOUND":
			return ErrSourceNotFound
		default:
			return fmt.Errorf("osascript: select %s failed: %s", id, out)
		}
		time.Sleep(30 * time.Millisecond)
		lastRead, err = b.GetActive(ctx)
		if err == nil && lastRead == id {
			return nil
		}
	}
	return fmt.Errorf("osascript: select %s did not stick (active=%s)", id, lastRead)
}

func (b *MacBackend) ListEnabled(ctx context.Context) ([]Source, error) {
	out, err := b.runJXA(ctx, scriptListEnabled)
	if err != nil {
		return nil, err
	}
	return parseEnabledSources(out), nil
}

// parseEnabledSources decodes list_enabled.jxa output: one source per line,
// id<TAB>name<TAB>type<TAB>comma-separated languages.
func parseEnabledSources(out string) []Source {
	var sources []Source
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 4)
		s := Source{ID: parts[0]}
		if len(parts) > 1 {
			s.Name = parts[1]
		}
		if len(parts) > 2 {
			s.Type = parts[2]
		}
		if len(parts) > 3 && parts[3] != "" {
			s.Languages = strings.Split(parts[3], ",")
		}
		sources = append(sources, s)
	}
	return sources
}
