// Feature extraction for the decision chain. Deliberately heuristic and
// dependency-free: only the text BEFORE the cursor is inspected, so no
// non-public VSCode APIs (TextMate token access) are needed. The comment
// detection can be upgraded to grammar-based tokens later without touching
// the daemon contract.

import * as vscode from 'vscode';

export interface Features {
  fileType: string;
  inComment: boolean;
  commentHasCJK: boolean;
  lineCJKRatio: number;
  lineText?: string;
  fullLineText?: string;
  afterCursorText?: string;
  beforeCursorText?: string;
}

// CJK ideographs, CJK punctuation and fullwidth forms. Mirrors the daemon's
// IsCJK so a client-computed ratio matches what the daemon would compute.
const CJK = /[\u3400-\u4dbf\u4e00-\u9fff\uf900-\ufaff\u3000-\u303f\uff00-\uffef]/;

export function hasCJK(s: string): boolean {
  return CJK.test(s);
}

export function cjkRatio(line: string): number {
  let cjk = 0;
  let total = 0;
  for (const ch of line) {
    if (/\s/.test(ch)) {
      continue;
    }
    total++;
    if (CJK.test(ch)) {
      cjk++;
    }
  }
  return total === 0 ? 0 : cjk / total;
}

export function detectCommentPrefix(text: string, prefixes: string[]): string | null {
  const trimmed = text.trimStart();
  for (const p of prefixes) {
    if (p && trimmed.startsWith(p)) {
      return p;
    }
  }
  return null;
}

// Text ending at the cursor, walking back across preceding lines until
// maxChars is collected or a blank line truncates the walk (blank lines
// separate paragraphs; content above them is not "what you are continuing").
export function textBeforeCursor(doc: vscode.TextDocument, pos: vscode.Position, maxChars: number): string {
  if (maxChars <= 0) {
    return '';
  }
  const parts: string[] = [doc.lineAt(pos.line).text.slice(0, pos.character)];
  let cur = pos.line - 1;
  while (cur >= 0 && parts.join('').length < maxChars) {
    const t = doc.lineAt(cur).text;
    if (!t.trim()) {
      break;
    }
    parts.unshift(t);
    cur--;
  }
  return parts.join('\n').slice(-maxChars);
}

export function extractFeatures(
  doc: vscode.TextDocument,
  pos: vscode.Position,
  commentPrefixes: string[],
  sendLineText: boolean,
  lookBehindChars: number,
  lookAheadChars: number
): Features {
  const line = doc.lineAt(pos.line).text;
  const prefix = line.slice(0, pos.character);
  // Comment-ness is judged on the prefix only: a cursor sitting in the code
  // section of a line is not "in a comment" even if the line ends with one.
  const commentPrefix = detectCommentPrefix(prefix, commentPrefixes);
  const commentBody = commentPrefix !== null ? prefix.trimStart().slice(commentPrefix.length) : '';
  return {
    fileType: doc.languageId,
    inComment: commentPrefix !== null,
    commentHasCJK: commentPrefix !== null && hasCJK(commentBody),
    lineCJKRatio: cjkRatio(prefix),
    lineText: sendLineText ? prefix.slice(0, 500) : undefined,
    fullLineText: sendLineText ? line.slice(0, 500) : undefined,
    afterCursorText: sendLineText ? line.slice(pos.character, pos.character + lookAheadChars) : undefined,
    beforeCursorText: sendLineText ? textBeforeCursor(doc, pos, lookBehindChars) : undefined,
  };
}
