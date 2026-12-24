//go:build darwin

package main

import "image/color"

// iconColor: macOS menu bars tint template-style icons automatically, so
// pure black is correct there.
var iconColor = color.RGBA{0, 0, 0, 255}

// iconBytes is what the tray shows: macOS accepts plain PNG.
func iconBytes() []byte { return drawRingPNG(16) }

// chineseIMs lists the Chinese input methods the picker offers, verified
// default first. Supporting a new input method is a one-line addition here
// (source ID discoverable via GET /v1/sources) plus a rebuild.
var chineseIMs = []imChoice{
	{"com.sogou.inputmethod.sogou.pinyin", "搜狗输入法"},
}
