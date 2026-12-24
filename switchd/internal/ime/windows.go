//go:build windows

package ime

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// WinBackend switches input methods through the classic Win32 keyboard
// layout APIs (user32), the same mechanism AutoHotkey and im-select-class
// tools use. Input-source IDs are 8-hex-digit HKL strings: "04090409" is
// the English (US) keyboard, "08040804" the Chinese (Simplified) language —
// Microsoft Pinyin and the legacy Chinese-US layout share that HKL, and
// third-party IMEs carry their own, e.g. Sogou is "E0200804". Listing
// (/v1/sources) is therefore the source of truth for the IDs configured in
// ~/.switchd/config.json.
type WinBackend struct{}

func NewWindows() *WinBackend { return &WinBackend{} }

func (b *WinBackend) Name() string { return "windows-hkl" }

var (
	user32                       = windows.NewLazySystemDLL("user32.dll")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procGetKeyboardLayout        = user32.NewProc("GetKeyboardLayout")
	procGetKeyboardLayoutList    = user32.NewProc("GetKeyboardLayoutList")
	procPostMessageW             = user32.NewProc("PostMessageW")
)

// WM_INPUTLANGCHANGEREQUEST asks the foreground window's own thread to
// activate a keyboard layout.
const wmInputLangChangeRequest = 0x0050

// focusTarget resolves where the user is actually typing: the keyboard-focus
// window of the foreground thread. Chromium/WebView2 apps (VSCode, OpenIDEA)
// keep the input in a child HWND on another thread than the top-level
// foreground window — that thread's HKL lags behind what the user sees, so
// reading it produced wrong "already on target" verdicts and switches that
// "did not stick". Returns the focus HWND and the thread owning it; falls
// back to the foreground window and its thread when focus can't be queried.
func focusTarget() (uintptr, uintptr) {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return 0, 0
	}
	tid, _, _ := procGetWindowThreadProcessId.Call(hwnd, 0)
	var info windows.GUIThreadInfo
	info.Size = uint32(unsafe.Sizeof(info))
	if err := windows.GetGUIThreadInfo(uint32(tid), &info); err == nil && info.Focus != 0 {
		ftid, _, _ := procGetWindowThreadProcessId.Call(uintptr(info.Focus), 0)
		return uintptr(info.Focus), ftid
	}
	return hwnd, tid
}

func (b *WinBackend) GetActive(ctx context.Context) (string, error) {
	if hkl := foregroundHKL(); hkl != 0 {
		return formatHKL(hkl), nil
	}
	return "", fmt.Errorf("windows: could not read the active keyboard layout")
}

func (b *WinBackend) SetActive(ctx context.Context, id string) error {
	hkl, err := parseHKL(id)
	if err != nil {
		return err
	}
	if !layoutLoaded(hkl) {
		return fmt.Errorf("%w: %s", ErrSourceNotFound, id)
	}
	// ActivateKeyboardLayout would only change OUR thread's layout — a
	// background daemon has none the user types into. Post the request to
	// the focused window and let its own thread switch, then verify like
	// the macOS backend does. The window is generous: Chromium/WebView2
	// apps right after another layout switch can take several hundred ms
	// to apply the request (TSF still settling), and rapid vim i/Esc
	// cycles hit exactly that window.
	const attempts = 6
	var lastRead string
	for i := 0; i < attempts; i++ {
		target, _ := focusTarget()
		if target == 0 {
			return fmt.Errorf("windows: no foreground window to switch the input method for")
		}
		r, _, _ := procPostMessageW.Call(target, wmInputLangChangeRequest, 0, uintptr(hkl))
		if r == 0 {
			// Typically UIPI: the foreground app runs elevated and we don't.
			return fmt.Errorf("windows: PostMessage(WM_INPUTLANGCHANGEREQUEST) to the foreground window failed (elevated app?)")
		}
		time.Sleep(100 * time.Millisecond)
		lastRead, err = b.GetActive(ctx)
		if err == nil && strings.EqualFold(lastRead, id) {
			return nil
		}
	}
	return fmt.Errorf("windows: select %s did not stick (active=%s)", id, lastRead)
}

func (b *WinBackend) ListEnabled(ctx context.Context) ([]Source, error) {
	layouts := loadedLayouts()
	sources := make([]Source, 0, len(layouts))
	for _, hkl := range layouts {
		sources = append(sources, Source{ID: formatHKL(hkl), Name: layoutName(hkl)})
	}
	return sources, nil
}

// foregroundHKL reports the keyboard layout of the thread that owns the
// keyboard focus — the input method the user is actually typing with (see
// focusTarget for why the top-level foreground window's thread is not it).
// With no foreground window (locked screen, desktop only) it falls back to
// our own thread's layout.
func foregroundHKL() uint32 {
	_, tid := focusTarget()
	hkl, _, _ := procGetKeyboardLayout.Call(tid)
	return uint32(hkl)
}

// loadedLayouts enumerates the system's loaded keyboard layouts (the
// per-user input method list in Windows settings).
func loadedLayouts() []uint32 {
	n, _, _ := procGetKeyboardLayoutList.Call(0, 0)
	if n == 0 {
		return nil
	}
	buf := make([]uintptr, n)
	procGetKeyboardLayoutList.Call(n, uintptr(unsafe.Pointer(&buf[0])))
	out := make([]uint32, len(buf))
	for i, p := range buf {
		out[i] = uint32(p)
	}
	return out
}

func layoutLoaded(hkl uint32) bool {
	for _, l := range loadedLayouts() {
		if l == hkl {
			return true
		}
	}
	return false
}

func formatHKL(hkl uint32) string { return fmt.Sprintf("%08X", hkl) }

func parseHKL(id string) (uint32, error) {
	v, err := strconv.ParseUint(strings.TrimSpace(id), 16, 32)
	if err != nil {
		return 0, fmt.Errorf("%w: %q is not an 8-hex-digit layout id (see GET /v1/sources)", ErrSourceNotFound, id)
	}
	return uint32(v), nil
}

// layoutName best-efforts a display name: registry entries are exact for
// third-party IMEs (Sogou registers E0200804 with its own name), the
// built-in table covers the common languages whose standard-layout KLIDs
// ("0000" + language) don't match the HKL string, and the raw ID is the
// last resort. Names are informational only (/v1/sources, tray menu).
func layoutName(hkl uint32) string {
	if name := registryLayoutName(formatHKL(hkl)); name != "" {
		return name
	}
	if name := builtinLanguageName(hkl & 0xFFFF); name != "" {
		return name
	}
	if name := registryLayoutName(fmt.Sprintf("0000%04X", hkl&0xFFFF)); name != "" {
		return name
	}
	return formatHKL(hkl)
}

const keyboardLayoutsKey = `SYSTEM\CurrentControlSet\Control\Keyboard Layouts`

func registryLayoutName(klid string) string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, keyboardLayoutsKey+`\`+klid, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	// Layout DisplayName is often an indirect string ("@%SystemRoot%\...,
	// -5000") we can't resolve cheaply — prefer the plain Layout Text.
	for _, field := range []string{"Layout Text", "Layout DisplayName"} {
		v, _, err := k.GetStringValue(field)
		v = strings.TrimSpace(v)
		if err == nil && v != "" && !strings.HasPrefix(v, "@") {
			return v
		}
	}
	return ""
}

func builtinLanguageName(langID uint32) string {
	names := map[uint32]string{
		0x0409: "英语(美国)",
		0x0804: "中文(简体，中国)",
		0x0404: "中文(繁体，台湾)",
		0x0C04: "中文(香港)",
		0x0809: "英语(英国)",
	}
	return names[langID]
}
