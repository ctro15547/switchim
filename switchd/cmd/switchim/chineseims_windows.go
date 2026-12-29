//go:build windows

package main

import (
	"encoding/binary"
	"image/color"
	"strconv"
	"strings"

	"switchd/internal/ime"
)

// iconColor: Windows tray icons are drawn as-is with no automatic tinting,
// and the default taskbar is dark, so use near-white.
var iconColor = color.RGBA{0xE0, 0xE0, 0xE0, 255}

// iconBytes is what the tray shows. Windows loads tray icons through
// LoadImage(IMAGE_ICON, LR_LOADFROMFILE), which only accepts true .ico
// files — a bare PNG fails to load and the tray shows a blank slot.
func iconBytes() []byte { return icoFromPNGs(16, 32, 48) }

// icoFromPNGs wraps PNG images in an .ico container (ICONDIR + entries +
// embedded PNGs, the Vista+ flavor).
func icoFromPNGs(sizes ...int) []byte {
	images := make([][]byte, len(sizes))
	offset := 6 + 16*len(sizes)
	dir := make([]byte, 0, 16*len(sizes))
	blob := make([]byte, 0, 4*len(sizes)*len(sizes))
	for i, s := range sizes {
		images[i] = drawRingPNG(s)
		entry := make([]byte, 16)
		entry[0], entry[1] = byte(s), byte(s) // width, height (<256)
		entry[4], entry[5] = 1, 32            // planes, bpp
		binary.LittleEndian.PutUint32(entry[8:], uint32(len(images[i])))
		binary.LittleEndian.PutUint32(entry[12:], uint32(offset))
		dir = append(dir, entry...)
		blob = append(blob, images[i]...)
		offset += len(images[i])
	}
	header := make([]byte, 6)
	binary.LittleEndian.PutUint16(header[2:], 1) // type: icon
	binary.LittleEndian.PutUint16(header[4:], uint16(len(sizes)))
	return append(append(header, dir...), blob...)
}

// defaultChineseIMs lists the Chinese input methods the picker falls back
// to when source discovery is unavailable. IDs are 8-hex-digit HKL strings
// (see internal/ime/windows.go): 08040804 is the Chinese (Simplified)
// language = Microsoft Pinyin by default; Sogou is E0200804 once installed.
var defaultChineseIMs = []imChoice{
	{"08040804", "微软拼音"},
	{"E0200804", "搜狗输入法"},
}

// chineseIMsFromSources picks the selectable Chinese input methods out of
// the loaded keyboard layouts (HKLs). The low 16 bits of an HKL are its
// LANGID, whose primary language (low 10 bits) is 0x04 for Chinese; English
// and other layouts are filtered out. Entries without a valid HKL are
// skipped.
func chineseIMsFromSources(sources []ime.Source) []imChoice {
	const langChinese = 0x04
	var out []imChoice
	for _, s := range sources {
		hkl, err := strconv.ParseUint(strings.TrimSpace(s.ID), 16, 32)
		if err != nil {
			continue
		}
		langID := uint32(hkl) & 0xFFFF
		if langID&0x03FF != langChinese {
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
