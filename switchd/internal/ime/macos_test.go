package ime

import (
	"reflect"
	"testing"
)

// parseEnabledSources reads list_enabled.jxa's four-column format
// (id, name, TIS type, comma-separated languages) and tolerates the older
// two-column lines.
func TestParseEnabledSources(t *testing.T) {
	out := "com.apple.keylayout.ABC\tABC\tTISTypeKeyboardLayout\ten,fr\n" +
		"com.sogou.inputmethod.sogou.pinyin\t搜狗拼音\tTISTypeKeyboardInputMode\tzh-Hans\n" +
		"legacy\tOld\n" +
		"\n"
	got := parseEnabledSources(out)
	want := []Source{
		{ID: "com.apple.keylayout.ABC", Name: "ABC", Type: "TISTypeKeyboardLayout", Languages: []string{"en", "fr"}},
		{ID: "com.sogou.inputmethod.sogou.pinyin", Name: "搜狗拼音", Type: "TISTypeKeyboardInputMode", Languages: []string{"zh-Hans"}},
		{ID: "legacy", Name: "Old"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}
