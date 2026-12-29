// switchd is a tiny local daemon that reads and switches the input method
// for IDE vim plugins (VSCodeVim today, IdeaVim later). It owns the
// platform-specific IME backend and the cross-IDE decision brain; IDE
// plugins are thin clients of its /v1 HTTP API on 127.0.0.1.
//
// The binary also serves the im-select-style CLI that VSCodeVim's
// autoSwitchInputMethod invokes (see internal/imcli):
//
//	switchd im get            print the active input-source ID
//	switchd im switch <id>    switch to <id> (records the vim phase)
package main

import (
	"errors"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"

	"switchd/internal/daemon"
	"switchd/internal/imcli"
)

const version = "0.3.6"

func main() {
	daemon.Version = version
	if len(os.Args) > 1 && os.Args[1] == "im" {
		imcli.Run(os.Args[2:])
		return
	}
	runDaemon()
}

func runDaemon() {
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	portFlag := flag.Int("port", 0, "listen port (0 = config value, default 41110)")
	cfgFlag := flag.String("config", "", "config path (default ~/.switchd/config.json)")
	flag.Parse()

	d, err := daemon.New(daemon.Options{ConfigPath: *cfgFlag, Port: *portFlag})
	if err != nil {
		log.Fatalf("%v", err)
	}
	if err := d.Start(); err != nil {
		if errors.Is(err, daemon.ErrAlreadyRunning) {
			log.Printf("switchd already running on 127.0.0.1:%d; exiting (singleton)", d.Port())
			return
		}
		log.Fatalf("%v", err)
	}

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
	d.Stop()
	d.Wait()
	log.Printf("switchd stopped")
}
