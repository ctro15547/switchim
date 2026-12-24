//go:build darwin

package daemon

import "testing"

// exePathFromInfo must survive the shapes lsappinfo actually emits: the
// executable path line, paths with spaces, and apps whose info lacks the
// line entirely.
func TestExePathFromInfo(t *testing.T) {
	info := `"ZCode" ASN:0x0-0xedaeda: (in front)
    bundleID="dev.zcode.app"
    bundle path="/Applications/ZCode.app"
    executable path="/Applications/ZCode.app/Contents/MacOS/ZCode"
    pid = 20707 type="Foreground"`
	got, ok := exePathFromInfo(info)
	if !ok || got != "/Applications/ZCode.app/Contents/MacOS/ZCode" {
		t.Fatalf("want the quoted executable path, got %q (ok=%v)", got, ok)
	}

	got, ok = exePathFromInfo(`executable path="/Applications/My Apps/OpenIDEA.app/Contents/MacOS/openidea"`)
	if !ok || got != "/Applications/My Apps/OpenIDEA.app/Contents/MacOS/openidea" {
		t.Fatalf("quoted path with spaces must survive, got %q (ok=%v)", got, ok)
	}

	if _, ok := exePathFromInfo(`"exe"=[ NULL ]`); ok {
		t.Fatal("info without an executable path line must report not-ok")
	}
	if _, ok := exePathFromInfo(`executable path=""`); ok {
		t.Fatal("an empty path must report not-ok")
	}
}
