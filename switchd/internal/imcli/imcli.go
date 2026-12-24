// Package imcli implements the im-select-style CLI that VSCodeVim's
// autoSwitchInputMethod invokes. Both entry points (switchd and the
// switchim menu bar app) must serve it: the vim hook shims generated at
// daemon startup point at whichever binary the daemon is running from.
package imcli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"switchd/internal/daemon"
	"switchd/internal/ime"
)

// Run executes `im get` or `im switch <id>`. When the daemon is unreachable
// it falls back to talking to the OS directly, so vim's switching keeps
// working (without text-awareness) across daemon restarts.
func Run(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: switchd im get | switch <id>")
		os.Exit(2)
	}
	backend := ime.NewDefault()
	if backend == nil {
		fmt.Fprintln(os.Stderr, "im:", "no ime backend for this platform")
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	switch args[0] {
	case "get":
		// vim's obtainIMCmd. When the daemon is up we return the pending
		// marker: vim stores it as savedIMKey and hands it back to
		// switchIMCmd on every enter-insert (even when the previous IM was
		// the English layout, where vanilla vim stays silent), giving the
		// daemon a complete enter/leave signal. Daemonless fallback returns
		// the real ID, degrading to plain im-select behavior.
		if text, err := getText(daemon.URL() + "/v1/obtain"); err == nil && strings.TrimSpace(text) != "" {
			fmt.Println(strings.TrimSpace(text))
			return
		}
		id, err := backend.GetActive(ctx)
		if err != nil {
			fmt.Fprintln(os.Stderr, "im get:", err)
			os.Exit(1)
		}
		fmt.Println(id)
	case "switch":
		if len(args) < 2 || strings.TrimSpace(args[1]) == "" {
			// VSCodeVim may call this with an empty {im} before the first
			// obtain; nothing to do.
			return
		}
		body := map[string]any{"id": args[1], "source": "vim"}
		if err := postJSON(daemon.URL()+"/v1/switch", body, nil); err != nil {
			if err := backend.SetActive(ctx, args[1]); err != nil {
				fmt.Fprintln(os.Stderr, "im switch:", err)
				os.Exit(1)
			}
		}
	default:
		fmt.Fprintln(os.Stderr, "unknown subcommand:", args[0])
		os.Exit(2)
	}
}

func getText(url string) (string, error) {
	client := &http.Client{Timeout: 1500 * time.Millisecond}
	resp, err := client.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("http %d from %s", resp.StatusCode, url)
	}
	data, err := io.ReadAll(resp.Body)
	return string(data), err
}

func postJSON(url string, body any, out any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 3500 * time.Millisecond}
	resp, err := client.Post(url, "application/json", bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("http %d from %s: %s", resp.StatusCode, url, strings.TrimSpace(string(raw)))
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}
