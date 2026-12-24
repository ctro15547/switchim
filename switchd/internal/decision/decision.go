// Package decision implements the target-selection strategy chain. It is
// pure logic with no VSCode or OS dependencies: the IDE plugin extracts
// editor features, this package decides which logical input method
// ("en" / "zh") should be active, and the caller performs the switch.
//
// Strategy order (first match wins):
//  1. leave-insert event      -> en
//  2. char before cursor CJK  -> zh (continue-what-is-there)
//  3. comment contains CJK    -> zh
//  4. char before cursor latin-> en (symmetric: continue English/code)
//  5. prefix CJK density      -> zh (configurable threshold)
//  6. line-context fallback   -> zh (I / line start, whole-line density)
//  7. line has no CJK at all  -> en (protects English lines in zh-default
//     file types like markdown)
//  8. file type rule          -> configured target (e.g. markdown -> zh)
//  9. default                 -> en
package decision

import (
	"strings"
	"unicode"
)

// Events sent by IDE clients.
const (
	EventEnterInsert = "enter-insert"
	EventLeaveInsert = "leave-insert"
)

// Logical input-method targets. These are config keys, not platform IDs;
// config.IM binds them to real input-source IDs.
const (
	TargetEN = "en"
	TargetZH = "zh"
)

// Features describes the editor context around the cursor, extracted by
// the IDE client. All fields are optional; missing features simply skip
// the corresponding strategies.
type Features struct {
	// FileType is the editor languageId, e.g. "markdown", "python".
	FileType string `json:"fileType,omitempty"`
	// InComment: the cursor sits in a comment (client-side heuristic,
	// evaluated on the text before the cursor).
	InComment bool `json:"inComment,omitempty"`
	// CommentHasCJK: the comment region before the cursor contains CJK chars.
	CommentHasCJK bool `json:"commentHasCJK,omitempty"`
	// LineText is the current line's text BEFORE the cursor; the daemon
	// computes the CJK density over it so the threshold lives in one place.
	LineText string `json:"lineText,omitempty"`
	// FullLineText is the whole current line. Used only by the line-context
	// fallback: when nothing meaningful sits before the cursor (I / line
	// start), the line itself is the only context about what is being edited.
	FullLineText string `json:"fullLineText,omitempty"`
	// AfterCursorText is the current line from the cursor up to a bounded
	// window (client-configured). The line-context fallback prefers it over
	// FullLineText so a very long line's distant content cannot skew the
	// density away from what the cursor is actually about to edit.
	AfterCursorText string `json:"afterCursorText,omitempty"`
	// BeforeCursorText is up to a few hundred chars ending at the cursor,
	// possibly spanning preceding lines (blank lines truncate). The
	// char-before-cursor strategy reads the last non-space rune from it.
	BeforeCursorText string `json:"beforeCursorText,omitempty"`
	// LineCJKRatio is the client-computed fallback density, used only when
	// LineText is empty.
	LineCJKRatio float64 `json:"lineCJKRatio,omitempty"`
}

// Result is the chosen target plus a human-readable reason for debugging.
type Result struct {
	Target string `json:"target"`
	Reason string `json:"reason"`
}

type Engine struct {
	charBeforeCursor bool
	commentCJK       bool
	lineCJKThreshold float64
	fileTypes        map[string]string
	defaultTarget    string
}

func NewEngine(charBeforeCursor, commentCJK bool, lineCJKThreshold float64, fileTypes map[string]string, defaultTarget string) *Engine {
	return &Engine{
		charBeforeCursor: charBeforeCursor,
		commentCJK:       commentCJK,
		lineCJKThreshold: lineCJKThreshold,
		fileTypes:        fileTypes,
		defaultTarget:    defaultTarget,
	}
}

// Decide evaluates the strategy chain.
func (e *Engine) Decide(event string, f Features) Result {
	if event == EventLeaveInsert {
		return Result{Target: TargetEN, Reason: "leave-insert"}
	}
	if e.charBeforeCursor && endsWithCJK(f.BeforeCursorText) {
		return Result{Target: TargetZH, Reason: "char-before-cursor"}
	}
	if e.commentCJK && f.InComment && f.CommentHasCJK {
		return Result{Target: TargetZH, Reason: "comment-cjk"}
	}
	// Symmetric to the CJK char signal: continuing after a latin/digit
	// character means code or English prose, even inside zh-default file
	// types like markdown.
	if e.charBeforeCursor && endsWithAlnum(f.BeforeCursorText) {
		return Result{Target: TargetEN, Reason: "char-before-latin"}
	}
	if e.lineCJKThreshold > 0 {
		ratio := f.LineCJKRatio
		if f.LineText != "" {
			ratio = CJKRatio(f.LineText)
		}
		if ratio >= e.lineCJKThreshold {
			return Result{Target: TargetZH, Reason: "line-cjk"}
		}
		// Line-context fallback: when the cursor sits where nothing
		// meaningful precedes it (vim's I, line start after auto-indent),
		// the text before the cursor carries no signal — judge by the
		// bounded window after the cursor instead of the whole line, so a
		// very long line's distant content cannot skew the result. A prefix
		// with code content disables the fallback so
		// "const x = 1; // 中文" still stays English.
		if !containsCJK(f.LineText) && !containsAlnum(f.LineText) {
			context := f.AfterCursorText
			if context == "" {
				context = f.FullLineText
			}
			if context != "" && CJKRatio(context) >= e.lineCJKThreshold {
				return Result{Target: TargetZH, Reason: "line-cjk-context"}
			}
		}
	}
	// No-CJK protection: a line without a single CJK character is English
	// content even in zh-default file types (markdown English paragraphs,
	// fenced code, links). Only lines with some Chinese trace fall through
	// to the file-type rule.
	line := f.LineText
	if f.FullLineText != "" {
		line = f.FullLineText
	}
	if line != "" && !containsCJK(line) {
		return Result{Target: TargetEN, Reason: "line-no-cjk"}
	}
	if target, ok := e.fileTypes[strings.ToLower(f.FileType)]; ok {
		return Result{Target: target, Reason: "file-type:" + strings.ToLower(f.FileType)}
	}
	return Result{Target: e.defaultTarget, Reason: "default"}
}

// IsCJK reports whether r is a CJK ideograph, CJK punctuation or fullwidth form.
func IsCJK(r rune) bool {
	switch {
	case r >= 0x3400 && r <= 0x4DBF: // CJK ext A
	case r >= 0x4E00 && r <= 0x9FFF: // CJK unified
	case r >= 0xF900 && r <= 0xFAFF: // CJK compatibility
	case r >= 0x3000 && r <= 0x303F: // CJK punctuation
	case r >= 0xFF00 && r <= 0xFFEF: // fullwidth forms
	default:
		return false
	}
	return true
}

// CJKRatio is the fraction of CJK runes among non-whitespace runes.
func CJKRatio(s string) float64 {
	var cjk, total int
	for _, r := range s {
		if unicode.IsSpace(r) {
			continue
		}
		total++
		if IsCJK(r) {
			cjk++
		}
	}
	if total == 0 {
		return 0
	}
	return float64(cjk) / float64(total)
}

// endsWithCJK reports whether the last non-whitespace rune of s is a CJK
// character. This is the "what am I about to continue typing" signal: the
// character immediately before the cursor decides the language.
func endsWithCJK(s string) bool {
	var last rune
	found := false
	for _, r := range s {
		if !unicode.IsSpace(r) {
			last = r
			found = true
		}
	}
	return found && IsCJK(last)
}

// endsWithAlnum reports whether the last non-whitespace rune of s is a
// latin letter, digit or underscore — the "about to continue English/code"
// signal, symmetric to endsWithCJK.
func endsWithAlnum(s string) bool {
	var last rune
	found := false
	for _, r := range s {
		if !unicode.IsSpace(r) {
			last = r
			found = true
		}
	}
	if !found {
		return false
	}
	return last == '_' || (last >= 'a' && last <= 'z') || (last >= 'A' && last <= 'Z') || (last >= '0' && last <= '9')
}

// containsCJK reports whether s has any CJK rune.
func containsCJK(s string) bool {
	for _, r := range s {
		if IsCJK(r) {
			return true
		}
	}
	return false
}

// containsAlnum reports whether s has any latin letter, digit or underscore,
// i.e. real code/word content rather than only whitespace and punctuation.
func containsAlnum(s string) bool {
	for _, r := range s {
		if r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			return true
		}
	}
	return false
}
