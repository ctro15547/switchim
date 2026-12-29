//go:build darwin

package main

import (
	"reflect"
	"testing"

	"switchd/internal/ime"
)

// Only selectable Chinese input modes belong in the 中文输入法 picker:
// keyboard layouts, palettes (表情与符号), the non-selectable parent rows
// that mirror an input method's name, and non-Chinese input modes are out.
func TestChineseIMsFromSources(t *testing.T) {
	sources := []ime.Source{
		{ID: "com.apple.keylayout.ABC", Name: "ABC", Type: "TISTypeKeyboardLayout", Languages: []string{"en"}},
		{ID: "com.apple.CharacterPaletteIM", Name: "表情与符号", Type: "TISTypeCharacterPalette", Languages: []string{"en"}},
		{ID: "com.apple.inputmethod.EmojiFunctionRowItem", Name: "EmojiFunctionRowIM_Extension", Type: "TISTypeCharacterPalette", Languages: []string{"en"}},
		{ID: "com.sogou.inputmethod.sogou", Name: "搜狗拼音", Type: "TISTypeKeyboardInputMethodModeEnabled", Languages: []string{"en"}},
		{ID: "com.sogou.inputmethod.sogou.pinyin", Name: "搜狗拼音", Type: "TISTypeKeyboardInputMode", Languages: []string{"zh-Hans"}},
		{ID: "com.apple.inputmethod.SCIM.ITABC", Name: "简体拼音", Type: "TISTypeKeyboardInputMode", Languages: []string{"zh-Hans"}},
		{ID: "com.apple.inputmethod.TYIM.Phonetic", Name: "粤语拼音", Type: "TISTypeKeyboardInputMode", Languages: []string{"yue-Hant"}},
		{ID: "com.apple.inputmethod.Kotoeri.RomajiTyping.Japanese", Name: "平假名", Type: "TISTypeKeyboardInputMode", Languages: []string{"ja"}},
		{ID: "custom.singlemode", Name: "单模式输入法", Type: "TISTypeKeyboardInputMethodWithoutModes"},
		{ID: "custom.unnamed", Type: "TISTypeKeyboardInputMode", Languages: []string{"zh"}},
	}
	got := chineseIMsFromSources(sources)
	want := []imChoice{
		{ID: "com.sogou.inputmethod.sogou.pinyin", Name: "搜狗拼音"},
		{ID: "com.apple.inputmethod.SCIM.ITABC", Name: "简体拼音"},
		{ID: "com.apple.inputmethod.TYIM.Phonetic", Name: "粤语拼音"},
		{ID: "custom.singlemode", Name: "单模式输入法"},
		{ID: "custom.unnamed", Name: "custom.unnamed"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}
