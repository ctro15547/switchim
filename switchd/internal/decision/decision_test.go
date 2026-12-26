package decision

import (
	"strings"
	"testing"
)

func engine() *Engine {
	return NewEngine(true, true, 0.3, map[string]string{"markdown": "zh", "plaintext": "zh"}, "en")
}

func TestLeaveInsertAlwaysEnglish(t *testing.T) {
	e := engine()
	got := e.Decide(EventLeaveInsert, Features{LineText: "这是一整行中文注释"})
	if got.Target != TargetEN || got.Reason != "leave-insert" {
		t.Fatalf("leave-insert: got %+v, want en/leave-insert", got)
	}
}

func TestCharBeforeCursorCJK(t *testing.T) {
	e := engine()
	// Cursor inside a Chinese string literal: about to continue typing Chinese.
	got := e.Decide(EventEnterInsert, Features{
		FileType:         "go",
		BeforeCursorText: `const s = "你好世界`,
	})
	if got.Target != TargetZH || got.Reason != "char-before-cursor" {
		t.Fatalf("char-before-cursor: got %+v", got)
	}
	// Cursor after the closing quote: back to code context, stays English.
	got = e.Decide(EventEnterInsert, Features{
		FileType:         "go",
		BeforeCursorText: `const s = "你好世界"`,
	})
	if got.Target != TargetEN {
		t.Fatalf("after closing quote: got %+v, want en", got)
	}
}

func TestCharBeforeCursorSkipsWhitespace(t *testing.T) {
	e := engine()
	got := e.Decide(EventEnterInsert, Features{BeforeCursorText: "// 这是中文注释   "})
	if got.Target != TargetZH || got.Reason != "char-before-cursor" {
		t.Fatalf("whitespace skip: got %+v", got)
	}
}

func TestCharBeforeCursorASCIIFallsThrough(t *testing.T) {
	e := engine()
	got := e.Decide(EventEnterInsert, Features{BeforeCursorText: "const x = 1; // ", LineText: "const x = 1; // "})
	if got.Target != TargetEN {
		t.Fatalf("ascii before cursor: got %+v, want en", got)
	}
}

func TestCharBeforeCursorContinuationAcrossLines(t *testing.T) {
	// Empty line truncates the walk-back on the client; whatever text the
	// client sends is what we judge. Non-empty previous line tail counts.
	e := engine()
	got := e.Decide(EventEnterInsert, Features{BeforeCursorText: "上一行是中文段落的内容\n"})
	if got.Target != TargetZH || got.Reason != "char-before-cursor" {
		t.Fatalf("cross-line continuation: got %+v", got)
	}
}

func TestCharBeforeCursorBeatsLineDensity(t *testing.T) {
	// Prefix density is high but the char right before the cursor is ASCII
	// (e.g. cursor placed after a closing paren): falls through density to
	// default rather than switching on stale density. Wait — density runs
	// after char strategy, so ASCII char -> density still applies. This
	// test documents that ordering: density wins when char is ASCII.
	e := engine()
	got := e.Decide(EventEnterInsert, Features{
		LineText:         "这一行几乎全是中文字符",
		BeforeCursorText: "这一行几乎全是中文字符)",
	})
	if got.Target != TargetZH || got.Reason != "line-cjk" {
		t.Fatalf("density after char: got %+v", got)
	}
}

func TestCharBeforeCursorCanBeDisabled(t *testing.T) {
	e := NewEngine(false, true, 0, nil, "en")
	got := e.Decide(EventEnterInsert, Features{BeforeCursorText: "中文"})
	if got.Target != TargetEN {
		t.Fatalf("disabled char strategy: got %+v", got)
	}
}

func TestCommentCJKWins(t *testing.T) {
	e := engine()
	got := e.Decide(EventEnterInsert, Features{InComment: true, CommentHasCJK: true, FileType: "python"})
	if got.Target != TargetZH || got.Reason != "comment-cjk" {
		t.Fatalf("comment-cjk: got %+v", got)
	}
}

func TestCommentWithoutCJKFallsThrough(t *testing.T) {
	e := engine()
	got := e.Decide(EventEnterInsert, Features{InComment: true, CommentHasCJK: false, FileType: "python"})
	if got.Target != TargetEN || got.Reason != "default" {
		t.Fatalf("comment-no-cjk: got %+v", got)
	}
}

func TestLineCJKDensity(t *testing.T) {
	e := engine()
	got := e.Decide(EventEnterInsert, Features{LineText: "这行大部分是中文所以应该切换"})
	if got.Target != TargetZH || got.Reason != "line-cjk" {
		t.Fatalf("line-cjk: got %+v", got)
	}
	// Mostly code with one CJK char: below threshold.
	got = e.Decide(EventEnterInsert, Features{LineText: "const x = 1; // 注"})
	if got.Target != TargetEN {
		t.Fatalf("low density: got %+v, want en", got)
	}
}

func TestClientRatioUsedOnlyWithoutLineText(t *testing.T) {
	e := engine()
	got := e.Decide(EventEnterInsert, Features{LineCJKRatio: 0.9})
	if got.Target != TargetZH {
		t.Fatalf("client ratio: got %+v", got)
	}
	// LineText overrides the client-provided ratio.
	got = e.Decide(EventEnterInsert, Features{LineText: "code only", LineCJKRatio: 0.9})
	if got.Target != TargetEN {
		t.Fatalf("lineText override: got %+v", got)
	}
}

func TestFileTypeRule(t *testing.T) {
	e := engine()
	got := e.Decide(EventEnterInsert, Features{FileType: "Markdown"}) // case-insensitive
	if got.Target != TargetZH || got.Reason != "file-type:markdown" {
		t.Fatalf("file-type: got %+v", got)
	}
}

func TestDefaultIsEnglish(t *testing.T) {
	e := engine()
	got := e.Decide(EventEnterInsert, Features{FileType: "go"})
	if got.Target != TargetEN || got.Reason != "default" {
		t.Fatalf("default: got %+v", got)
	}
}

func TestILineStartIntoChineseComment(t *testing.T) {
	// vim's I: cursor jumps to the first non-blank, so nothing meaningful
	// precedes it ("// ") while the line itself is a Chinese comment.
	e := engine()
	got := e.Decide(EventEnterInsert, Features{
		FileType:         "go",
		InComment:        true,
		LineText:         "// ",
		FullLineText:     "// 中文斯蒂芬是滴佛",
		BeforeCursorText: "// ",
	})
	if got.Target != TargetZH || got.Reason != "line-cjk-context" {
		t.Fatalf("I into Chinese comment: got %+v", got)
	}
}

func TestCodeLineWithTrailingChineseCommentStaysEnglish(t *testing.T) {
	// Cursor in the code section, comment after it: the fallback must not
	// fire because real code content precedes the cursor.
	e := engine()
	got := e.Decide(EventEnterInsert, Features{
		FileType:     "go",
		LineText:     "const x = 1; // ",
		FullLineText: "const x = 1; // 中文注释",
	})
	if got.Target != TargetEN {
		t.Fatalf("code before cursor: got %+v, want en", got)
	}
}

func TestLineStartOfPureChineseLine(t *testing.T) {
	// Cursor at column 0 of a Chinese-dominant line.
	e := engine()
	got := e.Decide(EventEnterInsert, Features{
		FileType:     "markdown",
		LineText:     "",
		FullLineText: "这一行几乎全是中文字符",
	})
	if got.Target != TargetZH || got.Reason != "line-cjk-context" {
		t.Fatalf("line start of Chinese line: got %+v", got)
	}
}

func TestLineStartOfCodeLineStaysEnglish(t *testing.T) {
	e := engine()
	got := e.Decide(EventEnterInsert, Features{
		FileType:     "go",
		LineText:     "",
		FullLineText: "const x = 1;",
	})
	if got.Target != TargetEN {
		t.Fatalf("line start of code line: got %+v, want en", got)
	}
}

func TestMarkdownEnglishBeforeCursor(t *testing.T) {
	// The reported bug: markdown defaults to zh, but the cursor follows
	// English text — continuing English must win over the file-type rule.
	e := engine()
	got := e.Decide(EventEnterInsert, Features{
		FileType:         "markdown",
		LineText:         "the quick brown fox ",
		FullLineText:     "the quick brown fox jumps",
		BeforeCursorText: "the quick brown fox ",
	})
	if got.Target != TargetEN || got.Reason != "char-before-latin" {
		t.Fatalf("markdown english char: got %+v", got)
	}
}

func TestMarkdownEnglishLineStaysEnglish(t *testing.T) {
	// Line start (vim I) on a line without any CJK: protected from the
	// markdown->zh file-type rule.
	e := engine()
	got := e.Decide(EventEnterInsert, Features{
		FileType:     "markdown",
		LineText:     "",
		FullLineText: "see https://example.com/docs for details",
	})
	if got.Target != TargetEN || got.Reason != "line-no-cjk" {
		t.Fatalf("markdown english line: got %+v", got)
	}
}

func TestMarkdownChineseContextStillChinese(t *testing.T) {
	e := engine()
	got := e.Decide(EventEnterInsert, Features{
		FileType:         "markdown",
		LineText:         "这一段是中文说明",
		FullLineText:     "这一段是中文说明",
		BeforeCursorText: "这一段是中文说明",
	})
	if got.Target != TargetZH {
		t.Fatalf("markdown chinese line: got %+v", got)
	}
	// Line with a Chinese trace below density threshold still falls to the
	// file-type rule (markdown -> zh).
	got = e.Decide(EventEnterInsert, Features{
		FileType:         "markdown",
		LineText:         "see (说明) ",
		FullLineText:     "see (说明) below",
		BeforeCursorText: "see (说明) ",
	})
	if got.Target != TargetZH || got.Reason != "file-type:markdown" {
		t.Fatalf("markdown mixed line: got %+v", got)
	}
}

func TestMarkdownEmptyLineDefaultsToFileType(t *testing.T) {
	// New paragraph (o on an empty line): no text signals at all, the
	// file-type default still applies.
	e := engine()
	got := e.Decide(EventEnterInsert, Features{FileType: "markdown", LineText: "", FullLineText: ""})
	if got.Target != TargetZH || got.Reason != "file-type:markdown" {
		t.Fatalf("markdown empty line: got %+v", got)
	}
}

func TestLineContextFallbackUsesAheadWindow(t *testing.T) {
	e := engine()
	// A very long line whose Chinese sits beyond the look-ahead window: the
	// fallback must judge the window (English) not the whole line.
	longTail := strings.Repeat("word ", 30) // ~150 english chars
	got := e.Decide(EventEnterInsert, Features{
		FileType:        "go",
		LineText:        "",
		FullLineText:    "const x = 1; " + longTail + " 中文在最远处",
		AfterCursorText: "const x = 1; " + longTail,
	})
	if got.Target != TargetEN {
		t.Fatalf("long line, chinese beyond window: got %+v, want en", got)
	}
	// Chinese inside the window still triggers the fallback (density above
	// threshold within the window).
	got = e.Decide(EventEnterInsert, Features{
		FileType:        "go",
		LineText:        "",
		FullLineText:    "const x = 1; " + longTail + " 中文在最远处",
		AfterCursorText: "中文斯蒂芬是滴佛 " + strings.Repeat("w", 16),
	})
	if got.Target != TargetZH || got.Reason != "line-cjk-context" {
		t.Fatalf("chinese inside window: got %+v", got)
	}
	// Client without afterCursorText support falls back to whole line.
	got = e.Decide(EventEnterInsert, Features{
		FileType:     "go",
		LineText:     "",
		FullLineText: "// 中文斯蒂芬是滴佛",
	})
	if got.Target != TargetZH || got.Reason != "line-cjk-context" {
		t.Fatalf("legacy whole-line fallback: got %+v", got)
	}
}

func TestCommentCJKCanBeDisabled(t *testing.T) {
	e := NewEngine(true, false, 0, nil, "en")
	got := e.Decide(EventEnterInsert, Features{InComment: true, CommentHasCJK: true})
	if got.Target != TargetEN {
		t.Fatalf("disabled comment-cjk: got %+v", got)
	}
}

func TestSignalsCharBeforeCursor(t *testing.T) {
	e := engine()
	got := e.Decide(EventEnterInsert, Features{
		FileType: "go",
		Signals: &Signals{
			CharBeforeCJK: true,
			LineHasCJK:    true,
		},
	})
	if got.Target != TargetZH || got.Reason != "char-before-cursor" {
		t.Fatalf("derived char-before-cursor: got %+v", got)
	}
	// Latin/digit/underscore before the cursor wins even for zh-default types.
	got = e.Decide(EventEnterInsert, Features{
		FileType: "markdown",
		Signals: &Signals{
			CharBeforeAlnum: true,
		},
	})
	if got.Target != TargetEN || got.Reason != "char-before-latin" {
		t.Fatalf("derived char-before-latin: got %+v", got)
	}
}

func TestSignalsCommentCJK(t *testing.T) {
	e := engine()
	got := e.Decide(EventEnterInsert, Features{
		FileType:      "python",
		InComment:     true,
		CommentHasCJK: true,
		Signals:       &Signals{},
	})
	if got.Target != TargetZH || got.Reason != "comment-cjk" {
		t.Fatalf("derived comment-cjk: got %+v", got)
	}
}

func TestSignalsTakePrecedenceOverRawText(t *testing.T) {
	// A client sending Signals has no raw text on the wire; even if a mixed
	// request carries both, the derived flags decide.
	e := engine()
	got := e.Decide(EventEnterInsert, Features{
		FileType:         "go",
		BeforeCursorText: "中文",
		LineText:         "中文",
		FullLineText:     "中文",
		Signals: &Signals{
			LinePrefixHasCJK: true,
			LineHasCJK:       true,
		},
	})
	if got.Target != TargetEN || got.Reason != "default" {
		t.Fatalf("signals precedence: got %+v", got)
	}
}

func TestSignalsLineCJKDensity(t *testing.T) {
	e := engine()
	got := e.Decide(EventEnterInsert, Features{
		LineCJKRatio: 0.9,
		Signals: &Signals{
			LinePrefixHasCJK: true,
			LineHasCJK:       true,
		},
	})
	if got.Target != TargetZH || got.Reason != "line-cjk" {
		t.Fatalf("derived line-cjk: got %+v", got)
	}
	// Below threshold but the line has a Chinese trace: falls to file type.
	got = e.Decide(EventEnterInsert, Features{
		FileType:     "markdown",
		LineCJKRatio: 0.1,
		Signals: &Signals{
			LinePrefixHasCJK: true,
			LineHasCJK:       true,
		},
	})
	if got.Target != TargetZH || got.Reason != "file-type:markdown" {
		t.Fatalf("derived mixed line: got %+v", got)
	}
}

func TestSignalsLineContextUsesAheadWindow(t *testing.T) {
	e := engine()
	// Cursor at line start: English after-cursor window, Chinese far away on
	// the full line — the window wins, so the fallback does not fire.
	got := e.Decide(EventEnterInsert, Features{
		FileType: "go",
		Signals: &Signals{
			LineHasCJK:          true,
			AfterCursorHasText:  true,
			AfterCursorCJKRatio: 0,
			FullLineCJKRatio:    0.9,
		},
	})
	if got.Target != TargetEN || got.Reason != "default" {
		t.Fatalf("derived window english: got %+v", got)
	}
	// Chinese inside the after-cursor window triggers line-cjk-context.
	got = e.Decide(EventEnterInsert, Features{
		FileType: "go",
		Signals: &Signals{
			LineHasCJK:          true,
			AfterCursorHasText:  true,
			AfterCursorCJKRatio: 0.9,
		},
	})
	if got.Target != TargetZH || got.Reason != "line-cjk-context" {
		t.Fatalf("derived window chinese: got %+v", got)
	}
	// Empty after-cursor window (cursor at line end) falls back to whole line.
	got = e.Decide(EventEnterInsert, Features{
		FileType: "go",
		Signals: &Signals{
			LineHasCJK:       true,
			FullLineCJKRatio: 0.9,
		},
	})
	if got.Target != TargetZH || got.Reason != "line-cjk-context" {
		t.Fatalf("derived full-line fallback: got %+v", got)
	}
}

func TestSignalsPrefixAlnumDisablesContextFallback(t *testing.T) {
	e := engine()
	got := e.Decide(EventEnterInsert, Features{
		FileType: "go",
		Signals: &Signals{
			LinePrefixHasAlnum:  true,
			LineHasCJK:          true,
			AfterCursorHasText:  true,
			AfterCursorCJKRatio: 0.9,
		},
	})
	if got.Target != TargetEN {
		t.Fatalf("derived code prefix: got %+v, want en", got)
	}
}

func TestSignalsLineNoCJKAndEmptyLine(t *testing.T) {
	e := engine()
	// Non-empty line without any CJK: protected from the markdown->zh rule.
	got := e.Decide(EventEnterInsert, Features{
		FileType: "markdown",
		Signals:  &Signals{LineEmpty: false, LineHasCJK: false},
	})
	if got.Target != TargetEN || got.Reason != "line-no-cjk" {
		t.Fatalf("derived line-no-cjk: got %+v", got)
	}
	// Truly empty line carries no signal and falls to the file-type rule.
	got = e.Decide(EventEnterInsert, Features{
		FileType: "markdown",
		Signals:  &Signals{LineEmpty: true},
	})
	if got.Target != TargetZH || got.Reason != "file-type:markdown" {
		t.Fatalf("derived empty line: got %+v", got)
	}
}

func TestCJKRatio(t *testing.T) {
	if r := CJKRatio("中文注释"); r != 1 {
		t.Fatalf("CJKRatio(pure cjk) = %v, want 1", r)
	}
	if r := CJKRatio("   "); r != 0 {
		t.Fatalf("CJKRatio(whitespace) = %v, want 0", r)
	}
	if r := CJKRatio("abc 中"); r <= 0.24 || r >= 0.26 {
		t.Fatalf("CJKRatio(abc 中) = %v, want 0.25", r)
	}
}
