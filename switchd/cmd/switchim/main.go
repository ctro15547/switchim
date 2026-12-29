// switchim is the tray face of switchd: a double-clickable app (menu bar on
// macOS, taskbar tray on Windows) that runs the same daemon core as the
// switchd CLI, shows live status and offers start/stop plus a launch-at-
// login toggle.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"fyne.io/systray"
	"switchd/internal/daemon"
	"switchd/internal/imcli"
)

const appVersion = "0.2.5"

var (
	d        *daemon.Daemon
	menuMu   sync.Mutex
	mStatus  *systray.MenuItem
	mIM      *systray.MenuItem
	mIMPick  *systray.MenuItem
	mIMItems []imItem
	mToggle  *systray.MenuItem
	mAuto    *systray.MenuItem
	logFile  *os.File
	logDay   string     // "2006-01-02" the open log file belongs to
	oldLogs  []*os.File // rotated-out files, closed on exit
	logMu    sync.Mutex // guards the three above
	hclient  = &http.Client{Timeout: 1200 * time.Millisecond}
)

// Logs go to one file per day (switchim-2006-01-02.log in ~/.switchd/),
// rolled over shortly after midnight, and files from before the last
// logKeepDays days are removed on startup and at every rollover.
const (
	logDateLayout = "2006-01-02"
	logKeepDays   = 7
)

// imChoice is one entry of the 中文输入法 picker: the input-source ID bound
// to the "zh" target and its menu title. The concrete list is discovered
// from the platform's enabled input sources (filtered in chineseims_*.go).
type imChoice struct {
	ID   string
	Name string
}

// imItem pairs a submenu row with the choice it represents so the check
// marks can follow the active binding when the submenu is rebuilt.
type imItem struct {
	choice imChoice
	item   *systray.MenuItem
}

func main() {
	daemon.Version = "switchim " + appVersion
	// The vim hook shims exec THIS binary with `im get`/`im switch <id>` —
	// they must short-circuit before the single-instance lock, which the
	// running menu bar app already holds.
	if len(os.Args) > 1 && os.Args[1] == "im" {
		imcli.Run(os.Args[2:])
		return
	}
	setupLogging()
	acquireSingleInstance()

	var err error
	d, err = daemon.New(daemon.Options{})
	if err != nil {
		log.Fatalf("%v", err)
	}
	// Best effort start; if another instance (CLI or a second click) owns
	// the port, just show it in the menu.
	if err := d.Start(); err != nil {
		log.Printf("daemon: %v (attaching to running instance)", err)
	}

	systray.Run(onReady, onExit)
}

func setupLogging() {
	dir, err := configDir()
	if err != nil {
		return
	}
	_ = os.MkdirAll(dir, 0o755)
	f := openLogFile(dir, time.Now())
	if f == nil {
		return
	}
	logMu.Lock()
	logFile, logDay = f, time.Now().Format(logDateLayout)
	logMu.Unlock()
	log.SetOutput(f)
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	removeOldLogs(dir, time.Now())
	go rollLogDaily(dir)
}

// openLogFile opens today's switchim-YYYY-MM-DD.log for appending; nil means
// it could not be opened and logging falls back to stderr.
func openLogFile(dir string, now time.Time) *os.File {
	name := "switchim-" + now.Format(logDateLayout) + ".log"
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil
	}
	return f
}

// rollLogDaily reopens the log file when the calendar day changes. A ticker
// rather than a sleep-to-midnight: it survives clock adjustments and system
// sleep, and one wake per minute costs nothing next to the blur watcher.
// All writes go through the std log package, so swapping the output is safe
// against concurrent logging; the rotated-out file is parked for onExit to
// close instead of being closed here, so an in-flight write never hits a
// closed file.
func rollLogDaily(dir string) {
	for range time.Tick(time.Minute) {
		now := time.Now()
		today := now.Format(logDateLayout)
		logMu.Lock()
		if logFile == nil || logDay == today {
			logMu.Unlock()
			continue
		}
		f := openLogFile(dir, now)
		if f == nil {
			logMu.Unlock()
			continue
		}
		old := logFile
		logFile, logDay = f, today
		oldLogs = append(oldLogs, old)
		logMu.Unlock()
		log.SetOutput(f)
		log.Printf("log: rolled over to %s", filepath.Base(f.Name()))
		removeOldLogs(dir, now)
	}
}

// removeOldLogs deletes switchim-YYYY-MM-DD.log files from before the
// logKeepDays days that end at `now`'s midnight (the boundary day is kept).
// Names that do not match the pattern — the legacy switchim.log among them —
// are left alone.
func removeOldLogs(dir string, now time.Time) {
	cutoff := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -logKeepDays)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "switchim-") || !strings.HasSuffix(name, ".log") {
			continue
		}
		day, err := time.ParseInLocation(logDateLayout, strings.TrimSuffix(strings.TrimPrefix(name, "switchim-"), ".log"), now.Location())
		if err != nil || !day.Before(cutoff) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, name)); err == nil {
			log.Printf("log: removed old log %s", name)
		}
	}
}

func configDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".switchd"), nil
}

func onReady() {
	systray.SetIcon(iconBytes())
	systray.SetTooltip("SwitchIM — vim 输入法自动切换")

	mStatus = systray.AddMenuItem("", "switchd 状态")
	mStatus.Disable()
	mIM = systray.AddMenuItem("", "")
	mIM.Disable()
	mIMPick = systray.AddMenuItem("中文输入法", "选择切中文时使用的输入法")
	populateChineseIMs()
	systray.AddSeparator()
	mToggle = systray.AddMenuItem("", "")
	mAuto = systray.AddMenuItemCheckbox("开机自启", "登录时自动启动 SwitchIM", AutostartEnabled())
	systray.AddSeparator()
	mQuit := systray.AddMenuItem("退出", "停止服务并退出")

	refreshToggleMenu()
	go pollIM(mIM)

	for {
		select {
		case <-mToggle.ClickedCh:
			toggleDaemon()
		case <-mAuto.ClickedCh:
			toggleAutostart()
		case <-mQuit.ClickedCh:
			systray.Quit()
			return
		}
	}
}

func onExit() {
	if d != nil {
		d.Stop()
	}
	logMu.Lock()
	files := append([]*os.File{}, oldLogs...)
	if logFile != nil {
		files = append(files, logFile)
	}
	logMu.Unlock()
	for _, f := range files {
		_ = f.Close()
	}
}

func toggleDaemon() {
	menuMu.Lock()
	defer menuMu.Unlock()
	if d.Running() {
		d.Stop()
		log.Printf("daemon: stopped from the tray")
	} else {
		if err := d.Start(); err != nil {
			log.Printf("start: %v", err)
		}
	}
	refreshToggleMenuLocked()
}

func toggleAutostart() {
	next := !AutostartEnabled()
	if err := SetAutostart(next); err != nil {
		log.Printf("autostart: %v", err)
	}
	menuMu.Lock()
	defer menuMu.Unlock()
	if AutostartEnabled() {
		mAuto.Check()
	} else {
		mAuto.Uncheck()
	}
}

// populateChineseIMs (re)builds the 中文输入法 submenu from the input methods
// currently enabled on this machine, so any installed Chinese IME shows up
// without a rebuild.
func populateChineseIMs() {
	menuMu.Lock()
	defer menuMu.Unlock()
	populateChineseIMsLocked()
}

func populateChineseIMsLocked() {
	for _, it := range mIMItems {
		it.item.Remove()
	}
	mIMItems = nil
	zh := d.IMBinding("zh")
	for _, choice := range availableChineseIMs() {
		item := mIMPick.AddSubMenuItemCheckbox(choice.Name, "切中文时使用 "+choice.Name, choice.ID == zh)
		mIMItems = append(mIMItems, imItem{choice: choice, item: item})
		go func(c imChoice, it *systray.MenuItem) {
			for range it.ClickedCh {
				pickChineseIM(c)
			}
		}(choice, item)
	}
}

// availableChineseIMs discovers the enabled Chinese input methods, falling
// back to the platform defaults when the backend cannot be read.
func availableChineseIMs() []imChoice {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	sources, err := d.ListSources(ctx)
	if err != nil {
		log.Printf("list input sources: %v", err)
		return defaultChineseIMs
	}
	choices := chineseIMsFromSources(sources)
	if len(choices) == 0 {
		return defaultChineseIMs
	}
	return choices
}

// pickChineseIM rebinds "zh" to the picked source and persists config.json.
// When the service is running and the system is sitting on the just-unbound
// source, it follows the switch immediately so the change is felt at once;
// otherwise it simply applies from the next automatic switch on.
func pickChineseIM(choice imChoice) {
	menuMu.Lock()
	defer menuMu.Unlock()
	old := d.IMBinding("zh")
	if old == choice.ID {
		return
	}
	if err := d.SetIMBinding("zh", choice.ID); err != nil {
		log.Printf("rebind zh -> %s: %v", choice.ID, err)
		return
	}
	for _, it := range mIMItems {
		if it.choice.ID == choice.ID {
			it.item.Check()
		} else {
			it.item.Uncheck()
		}
	}
	if d.Running() {
		followActiveIM(old, choice.ID)
	}
}

// followActiveIM moves the system's active input source from old to next when
// it is still on old, via the running daemon's HTTP API.
func followActiveIM(old, next string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, daemon.URL()+"/v1/current", nil)
	if err != nil {
		return
	}
	resp, err := hclient.Do(req)
	if err != nil {
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	err = json.NewDecoder(resp.Body).Decode(&body)
	resp.Body.Close()
	if err != nil || body.ID != old {
		return
	}
	payload, _ := json.Marshal(map[string]string{"id": next})
	req, err = http.NewRequestWithContext(ctx, http.MethodPost, daemon.URL()+"/v1/switch", bytes.NewReader(payload))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if resp, err = hclient.Do(req); err == nil {
		resp.Body.Close()
	}
}

// refreshToggleMenu updates the status and start/stop rows. Callers that
// already hold menuMu use refreshToggleMenuLocked — menuMu is not reentrant,
// and toggleDaemon used to deadlock by calling this while holding it.
func refreshToggleMenu() {
	menuMu.Lock()
	defer menuMu.Unlock()
	refreshToggleMenuLocked()
}

func refreshToggleMenuLocked() {
	if d.Running() {
		mStatus.SetTitle("● 服务运行中  127.0.0.1:" + itoa(d.Port()))
		mToggle.SetTitle("停止服务")
	} else {
		mStatus.SetTitle("○ 服务已停止")
		mToggle.SetTitle("启动服务")
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// pollIM keeps the "当前输入法" row fresh from the daemon.
func pollIM(m *systray.MenuItem) {
	for {
		title := "输入法: --"
		if d.Running() {
			if logical := currentLogical(); logical != "" {
				title = "输入法: " + logical
			}
		}
		m.SetTitle(title)
		time.Sleep(2 * time.Second)
	}
}

func currentLogical() string {
	resp, err := hclient.Get(daemon.URL() + "/v1/current")
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var body struct {
		Logical string `json:"logical"`
	}
	if json.NewDecoder(resp.Body).Decode(&body) != nil {
		return ""
	}
	switch body.Logical {
	case "zh":
		return "中文"
	case "en":
		return "英文"
	default:
		return ""
	}
}

// drawRingPNG renders a template-style ring plus a switch mark at the given
// size as PNG bytes. The stroke color is per-platform (see chineseims_*.go):
// macOS tints template icons, Windows draws them as-is on the taskbar. The
// per-platform iconBytes() wraps this for the tray (PNG on macOS, ICO on
// Windows).
func drawRingPNG(size int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.Draw(img, img.Bounds(), &image.Uniform{color.RGBA{0, 0, 0, 0}}, image.Point{}, draw.Src)
	cx, cy := float64(size)/2, float64(size)/2
	outer, inner := float64(size)/2-1, float64(size)/2-3.5
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dx, dy := float64(x)+0.5-cx, float64(y)+0.5-cy
			r2 := dx*dx + dy*dy
			if r2 <= outer*outer && r2 >= inner*inner {
				img.Set(x, y, iconColor)
			}
		}
	}
	// vertical bar through the ring center: the "switch" mark
	for y := 3; y < size-3; y++ {
		for x := size/2 - 1; x <= size/2; x++ {
			img.Set(x, y, iconColor)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}
