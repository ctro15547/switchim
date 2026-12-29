//go:build darwin

package main

import (
	"image/color"
	"strings"

	"switchd/internal/ime"
)

// iconColor: macOS menu bars tint template-style icons automatically, so
// pure black is correct there.
var iconColor = color.RGBA{0, 0, 0, 255}

// iconBytes is what the tray shows: macOS accepts plain PNG.
func iconBytes() []byte { return drawRingPNG(16) }

// defaultChineseIMs is the picker fallback when the platform source list
// cannot be read (osascript failure). The picker itself is populated from
// the enabled input sources; see chineseIMsFromSources.
var defaultChineseIMs = []imChoice{
	{"com.sogou.inputmethod.sogou.pinyin", "搜狗输入法"},
}

// chineseIMsFromSources picks the selectable Chinese input methods out of
// the enabled TIS sources: keyboard input modes (not plain keyboard layouts,
// system palettes such as 表情与符号, or the non-selectable parent
// "…ModeEnabled" rows that mirror an input method's name) whose declared
// languages include Chinese. Entries without language metadata are kept.
func chineseIMsFromSources(sources []ime.Source) []imChoice {
	var out []imChoice
	for _, s := range sources {
		if !isChineseInputMode(s) {
			continue
		}
		name := s.Name
		if name == "" {
			name = s.ID
		}
		out = append(out, imChoice{ID: s.ID, Name: name})
	}
	return out
}

func isChineseInputMode(s ime.Source) bool {
	switch s.Type {
	case "TISTypeKeyboardInputMode", "TISTypeKeyboardInputMethodWithoutModes":
	default:
		return false
	}
	if len(s.Languages) == 0 {
		return true
	}
	for _, lang := range s.Languages {
		if lang == "zh" || strings.HasPrefix(lang, "zh-") ||
			lang == "yue" || strings.HasPrefix(lang, "yue-") {
			return true
		}
	}
	return false
}
