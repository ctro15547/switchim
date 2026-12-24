// Cursor color indicator: overlays a thin colored outline on the character
// under the cursor while in insert mode — red for Chinese, green for
// English — so the active IME is visible without looking at the status bar.
// Native cursor color is not runtime-changeable in VSCode; this is the
// standard decoration-based alternative (same trick VSCodeVim uses for its
// block cursor).

import * as vscode from 'vscode';

export type Target = 'zh' | 'en' | null;

export class CursorIndicator {
  private zhDec?: vscode.TextEditorDecorationType;
  private enDec?: vscode.TextEditorDecorationType;
  private enabled = true;
  private colorZh = '#ff5c5c';
  private colorEn = '#2fd05a';
  private current: Target = null;

  configure(enabled: boolean, colorZh: string, colorEn: string) {
    this.enabled = enabled;
    this.colorZh = colorZh;
    this.colorEn = colorEn;
    this.recreate();
  }

  private recreate() {
    this.zhDec?.dispose();
    this.enDec?.dispose();
    const opts = (color: string): vscode.DecorationRenderOptions => ({
      border: `1px solid ${color}`,
      borderStyle: 'solid',
      borderRadius: '2px',
    });
    this.zhDec = vscode.window.createTextEditorDecorationType(opts(this.colorZh));
    this.enDec = vscode.window.createTextEditorDecorationType(opts(this.colorEn));
    this.current = null;
    this.clearAll();
  }

  // setTarget records the decided IME; null clears the indicator (unknown
  // phase, or left insert).
  setTarget(target: Target) {
    this.current = target;
    if (!target) {
      this.clearAll();
    }
  }

  draw(editor: vscode.TextEditor) {
    if (!this.enabled || !this.current) {
      this.clear(editor);
      return;
    }
    const dec = this.current === 'zh' ? this.zhDec! : this.enDec!;
    const other = this.current === 'zh' ? this.enDec! : this.zhDec!;
    const pos = editor.selection.active;
    const line = editor.document.lineAt(pos.line);
    // Zero-width ranges render no border; box the character at the cursor,
    // falling back to the last character when the cursor sits at EOL.
    let start = pos.character;
    let end = pos.character + 1;
    if (pos.character >= line.text.length) {
      if (pos.character === 0) {
        editor.setDecorations(dec, []);
        editor.setDecorations(other, []);
        return;
      }
      start = pos.character - 1;
      end = pos.character;
    }
    editor.setDecorations(dec, [new vscode.Range(pos.line, start, pos.line, end)]);
    editor.setDecorations(other, []);
  }

  clear(editor: vscode.TextEditor) {
    if (this.zhDec) {
      editor.setDecorations(this.zhDec, []);
    }
    if (this.enDec) {
      editor.setDecorations(this.enDec, []);
    }
  }

  clearAll() {
    for (const ed of vscode.window.visibleTextEditors) {
      this.clear(ed);
    }
  }

  // Re-anchor the outline after an editor switch: clears decorations left
  // in the previous editor, then redraws at the new active cursor if a
  // color is currently decided.
  refresh(editor: vscode.TextEditor) {
    this.clearAll();
    if (this.current) {
      this.draw(editor);
    }
  }

  dispose() {
    this.zhDec?.dispose();
    this.enDec?.dispose();
  }
}
