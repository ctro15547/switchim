//go:build windows

// The Windows side of the foreground watcher: the shared poll loop lives in
// watcher.go; this file only resolves the foreground window's process
// executable to a lowercase basename ("openidea.exe").

package daemon

import (
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32                       = windows.NewLazySystemDLL("user32.dll")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
)

// foregroundExe resolves the foreground window's process executable to a
// lowercase basename ("openidea.exe"). ok is false when there is no
// foreground window or the name cannot be read; the caller keeps its
// previous state and retries on the next tick.
func foregroundExe() (exe string, ok bool) {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return "", false
	}
	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return "", false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", false
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil || size == 0 {
		return "", false
	}
	return strings.ToLower(filepath.Base(windows.UTF16ToString(buf[:size]))), true
}
