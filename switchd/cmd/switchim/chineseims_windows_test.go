//go:build windows

package main

import (
	"reflect"
	"testing"

	"switchd/internal/ime"
)

// The Windows picker lists loaded HKLs whose LANGID belongs to Chinese
// (primary language 0x04) and drops English/other layouts plus malformed
// IDs. Names fall back to the ID when the backend did not resolve one.
func TestChineseIMsFromSources(t *testing.T) {
	sources := []ime.Source{
		{ID: "04090409", Name: "英语(美国)"},
		{ID: "08040804", Name: "微软拼音"},
		{ID: "E0200804", Name: "搜狗输入法"},
		{ID: "04040404", Name: "中文(繁体，台湾)"},
		{ID: "0C040C04", Name: "中文(香港)"},
		{ID: "08090809", Name: "英语(英国)"},
		{ID: "04110411", Name: "日语"},
		{ID: "00000804"},
		{ID: "not-an-hkl", Name: "坏条目"},
	}
	got := chineseIMsFromSources(sources)
	want := []imChoice{
		{ID: "08040804", Name: "微软拼音"},
		{ID: "E0200804", Name: "搜狗输入法"},
		{ID: "04040404", Name: "中文(繁体，台湾)"},
		{ID: "0C040C04", Name: "中文(香港)"},
		{ID: "00000804", Name: "00000804"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}
