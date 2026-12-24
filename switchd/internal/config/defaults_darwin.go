//go:build darwin

package config

// defaultIM binds the logical targets to this machine's verified input
// sources: ABC for English, Sogou Pinyin for Chinese.
func defaultIM() map[string]string {
	return map[string]string{
		"en": "com.apple.keylayout.ABC",
		"zh": "com.sogou.inputmethod.sogou.pinyin",
	}
}

// defaultBlur enables the foreground watcher for the OpenIDEA client: on
// leaving OpenIDEA the input method switches to Chinese (the usual context
// outside the editor), and returning restores what was recorded at leave
// time. "openidea" is OpenIDEA's product executable (Tauri, macOS build).
func defaultBlur() BlurConfig {
	return BlurConfig{
		Enable:      true,
		Watch:       []string{"openidea"},
		LeaveTarget: "zh",
	}
}
