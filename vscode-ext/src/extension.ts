import * as fs from 'fs';
import * as os from 'os';
import * as path from 'path';
import * as vscode from 'vscode';

import { getJson, postJson } from './client';
import { CursorIndicator } from './cursor';
import { extractFeatures } from './features';

const DEFAULT_PORT = 41110;

let out: vscode.LogOutputChannel;
let status: vscode.StatusBarItem;
let indicator: CursorIndicator;

let endpointBase = '';
let enabled = true;
let pollIntervalMs = 100;
let commentPrefixes: string[] = [];
let sendLineText = true;
let lookBehindChars = 200;
let lookAheadChars = 80;

let timer: NodeJS.Timeout | undefined;

// Mode detection: extension code cannot read context keys like vim.mode
// (there is no getContext command). Two independent signals are merged:
//
// 1. VSCodeVim's autoSwitchInputMethod hooks — on every leave-insert it
//    calls our daemon (obtain) and on every enter-insert it switches
//    through the daemon again, which publishes the resulting phase.
//    Caveat: VSCodeVim's savedIMKey starts as "" and is only filled by
//    the leave-insert hook, so on the FIRST enter-insert after a window
//    reload its resumeIM() silently no-ops (switchToIM guards on "") and
//    the daemon never learns about that transition.
// 2. The rendered cursor style — VSCodeVim draws every non-insert mode
//    with a block cursor, so the style flips away from Block exactly when
//    an insert-like mode (insert/replace/surround-input) starts. This is
//    ground truth even when the hook chain above is silent.
//
// undefined = not observed yet; the first observation is adopted without
// acting on it, because the daemon phase may be stale from before a reload.
let inInsert: boolean | undefined;
let daemonWarned = false;
let blurred = false;
let blurSwitchIM = true;

function readConfig() {
  const cfg = vscode.workspace.getConfiguration('vimIme');
  enabled = cfg.get<boolean>('enable', true);
  pollIntervalMs = Math.max(50, cfg.get<number>('pollIntervalMs', 100));
  commentPrefixes = cfg.get<string[]>('commentPrefixes', []);
  sendLineText = cfg.get<boolean>('sendLineText', true);
  lookBehindChars = Math.max(0, cfg.get<number>('lookBehindChars', 200));
  lookAheadChars = Math.max(0, cfg.get<number>('lookAheadChars', 80));
  blurSwitchIM = cfg.get<boolean>('blurSwitchIM', true);
  indicator.configure(
    cfg.get<boolean>('cursorIndicator', true),
    cfg.get<string>('cursorColorZh', '#ff5c5c'),
    cfg.get<string>('cursorColorEn', '#2fd05a')
  );

  const configured = (cfg.get<string>('endpoint', '') || '').replace(/\/+$/, '');
  if (configured) {
    endpointBase = configured;
    return;
  }
  // Discover the daemon port from the well-known endpoint file that switchd
  // writes on startup; fall back to the default port.
  try {
    const file = path.join(os.homedir(), '.switchd', 'endpoint.json');
    const { port } = JSON.parse(fs.readFileSync(file, 'utf8'));
    endpointBase = `http://127.0.0.1:${port || DEFAULT_PORT}`;
  } catch {
    endpointBase = `http://127.0.0.1:${DEFAULT_PORT}`;
  }
}

function setStatus(text: string, tooltip?: string) {
  status.text = text;
  status.tooltip = tooltip;
  status.show();
}

// Refine the input method right after VSCodeVim restored the last one on
// insert entry: the daemon runs the text-aware strategy chain and switches
// again only when the decision differs.
async function refineForInsert() {
  const editor = vscode.window.activeTextEditor;
  let features: ReturnType<typeof extractFeatures> | undefined;
  if (editor) {
    features = extractFeatures(
      editor.document,
      editor.selection.active,
      commentPrefixes,
      sendLineText,
      lookBehindChars,
      lookAheadChars
    );
  }
  try {
    const res = await postJson(endpointBase, '/v1/decide', { event: 'enter-insert', features });
    const icon = res.target === 'zh' ? '中' : 'EN';
    setStatus(`$(keyboard) ${icon}`, `switchd: ${res.reason} -> ${res.target}`);
    indicator.setTarget(res.target);
    const editor = vscode.window.activeTextEditor;
    if (editor) {
      indicator.draw(editor);
    }
    daemonWarned = false;
  } catch (err) {
    warnOffline(err);
  }
}

function warnOffline(err: unknown) {
  if (!daemonWarned) {
    out.warn(`switchd unreachable: ${err}`);
    setStatus('$(warning) switchd', 'switchd unreachable — is the daemon running?');
    daemonWarned = true;
  }
}

// Editor blur: the cursor is gone (terminal, output panel, another app) —
// clear the outline and, per the agreed workflow, switch to Chinese so
// typing outside the editor behaves like normal Chinese-context typing.
// The blur switch carries source:"blur" and never touches the vim phase.
async function onBlur() {
  if (blurred || !enabled) {
    return;
  }
  blurred = true;
  indicator.setTarget(null);
  if (blurSwitchIM) {
    try {
      await postJson(endpointBase, '/v1/switch', { logical: 'zh', source: 'blur' });
    } catch (err) {
      warnOffline(err);
    }
  }
}

// Focus back on the editor: switch to English (normal mode is what you
// return to), and if vim is still in insert mode show the green outline —
// the next real enter-insert refinement will re-decide as usual. Returning
// into a terminal/output panel (no active editor) does NOT count: stay in
// blur mode with Chinese so typing there keeps working.
async function onFocusReturn() {
  if (!blurred || vscode.window.activeTextEditor === undefined) {
    return;
  }
  blurred = false;
  if (blurSwitchIM) {
    try {
      await postJson(endpointBase, '/v1/switch', { logical: 'en', source: 'blur' });
    } catch (err) {
      warnOffline(err);
    }
  }
  if (inInsert === true) {
    indicator.setTarget('en');
    indicator.draw(vscode.window.activeTextEditor);
  }
}

// undefined when there is no active editor or VSCodeVim has not applied
// its per-mode cursor style yet.
function cursorSaysInsert(): boolean | undefined {
  const editor = vscode.window.activeTextEditor;
  if (!editor) {
    return undefined;
  }
  const style = editor.options.cursorStyle;
  if (style === undefined) {
    return undefined;
  }
  return style !== vscode.TextEditorCursorStyle.Block;
}

async function poll() {
  if (!enabled) {
    return;
  }
  let phase: { phase?: string; seq?: number };
  try {
    phase = await getJson(endpointBase, '/v1/phase');
    daemonWarned = false;
  } catch (err) {
    warnOffline(err);
    return;
  }
  // The cursor style wins when it is known (ground truth for the rendered
  // mode); the hook-driven phase covers the window where it is not yet
  // applied. The transition edge — not the raw state — triggers the
  // refinement, and it fires on every normal->insert edge, including the
  // hookless first one after activation and after a daemon restart.
  const insertNow = cursorSaysInsert() ?? phase.phase === 'insert';
  if (inInsert === undefined) {
    inInsert = insertNow;
    setStatus(
      inInsert ? '$(keyboard) in' : '$(keyboard) EN',
      'switchd: initial state'
    );
    return;
  }
  if (insertNow === inInsert) {
    return;
  }
  inInsert = insertNow;
  if (inInsert) {
    setStatus('$(keyboard) in', 'switchd: insert mode');
    await refineForInsert();
  } else {
    setStatus('$(keyboard) EN', 'switchd: normal mode');
    // Leaving insert always clears the indicator; the refinement sets the
    // color again a moment after the next enter.
    indicator.setTarget(null);
  }
}

function restartPolling() {
  if (timer) {
    clearInterval(timer);
  }
  timer = setInterval(() => {
    void poll();
  }, pollIntervalMs);
}

async function setOverride(target: 'zh' | 'en' | 'auto') {
  try {
    await postJson(endpointBase, '/v1/override', { target });
    setStatus('$(keyboard) ' + (target === 'auto' ? 'auto' : target === 'zh' ? '中' : 'EN'), `switchd override: ${target}`);
    indicator.setTarget(target === 'auto' ? null : target);
    const editor = vscode.window.activeTextEditor;
    if (editor) {
      indicator.draw(editor);
    }
  } catch (err) {
    warnOffline(err);
  }
}

export function activate(context: vscode.ExtensionContext) {
  out = vscode.window.createOutputChannel('Vim IME Switcher', { log: true });
  status = vscode.window.createStatusBarItem(vscode.StatusBarAlignment.Right, 100);
  indicator = new CursorIndicator();

  readConfig();

  context.subscriptions.push(
    status,
    indicator,
    // Typing moves the cursor on every keystroke; keep the outline glued
    // to it while in insert mode.
    vscode.window.onDidChangeTextEditorSelection((e) => {
      if (inInsert === true && e.textEditor === vscode.window.activeTextEditor) {
        indicator.draw(e.textEditor);
      }
    }),
    // Focus tracking: undefined editor means the cursor left for a
    // terminal/panel/etc.; a defined editor means focus returned (also
    // fires when switching between editors — re-anchor the outline then).
    vscode.window.onDidChangeActiveTextEditor((editor) => {
      if (editor === undefined) {
        void onBlur();
        return;
      }
      const wasBlurred = blurred;
      blurred = false;
      if (wasBlurred) {
        void onFocusReturn();
      } else if (inInsert === true) {
        indicator.refresh(editor);
      } else {
        indicator.clearAll();
      }
    }),
    vscode.window.onDidChangeWindowState((state) => {
      if (!state.focused) {
        void onBlur();
      } else {
        void onFocusReturn();
      }
    }),
    vscode.commands.registerCommand('vimIme.enable', () => {
      enabled = true;
      void vscode.workspace.getConfiguration('vimIme').update('enable', true, true);
    }),
    vscode.commands.registerCommand('vimIme.disable', () => {
      enabled = false;
      void vscode.workspace.getConfiguration('vimIme').update('enable', false, true);
      status.hide();
    }),
    vscode.commands.registerCommand('vimIme.overrideZh', () => setOverride('zh')),
    vscode.commands.registerCommand('vimIme.overrideEn', () => setOverride('en')),
    vscode.commands.registerCommand('vimIme.overrideAuto', () => setOverride('auto')),
    vscode.workspace.onDidChangeConfiguration((e) => {
      if (e.affectsConfiguration('vimIme')) {
        readConfig();
        restartPolling();
      }
    })
  );

  void getJson(endpointBase, '/v1/health')
    .then((h) => {
      out.info(`switchd ${h.version} (${h.backend}) at ${endpointBase}`);
      daemonWarned = false;
    })
    .catch((err) => warnOffline(err));

  restartPolling();
  out.info('Vim IME Switcher activated (phase-polling mode)');
}

export function deactivate() {
  if (timer) {
    clearInterval(timer);
  }
  indicator?.dispose();
}
