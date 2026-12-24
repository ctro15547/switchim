//go:build windows

package config

// defaultIM binds the logical targets to the stock Windows input methods:
// the English (US) keyboard and the Chinese (Simplified) language, whose
// HKL covers Microsoft Pinyin. IDs are 8-hex-digit HKL strings — see
// internal/ime/windows.go and GET /v1/sources. Sogou ("E0200804") can be
// selected in the tray menu or edited here once installed.
func defaultIM() map[string]string {
	return map[string]string{
		"en": "04090409",
		"zh": "08040804",
	}
}

// defaultBlur enables the foreground watcher for the OpenIDEA client: on
// leaving OpenIDEA the input method switches to Chinese (the usual context
// outside the editor), and returning restores what was recorded at leave
// time. "openidea.exe" is OpenIDEA's product executable (Tauri).
func defaultBlur() BlurConfig {
	return BlurConfig{
		Enable:      true,
		Watch:       []string{"openidea.exe"},
		LeaveTarget: "zh",
	}
}
