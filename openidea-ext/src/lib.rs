//! SwitchIM for OpenIDEA: vim 模式输入法自动切换的薄客户端。
//!
//! 订阅官方 `input-mode-changed` 事件（API 1.4+），离开插入模式时通知本机
//! switchd 切英文；进入插入模式时读取文档与光标位置，按 vscode-ext 同款
//! 启发式提取特征（注释检测 / CJK 密度 / 光标前文本），POST 给 switchd 的
//! `/v1/decide` 决策并切换。决策大脑在 daemon 里，本插件不做任何决策。
//!
//! 与 VSCode 方案的差异：VSCodeVim 读不到 `vim.mode`，只能靠
//! autoSwitchInputMethod 钩子 + 阶段握手；OpenIDEA 插件 API 直接把模式变化
//! 和编辑器内容递给插件，所以这里不需要握手、不需要轮询。

use openidea_plugin::{
    Error, Event, EventKind, HttpRequest, Invocation, LogLevel, Plugin, TextEditor, host,
    register_plugin,
};
use serde_json::json;

/// 本机 switchd。与 vscode-ext 的默认 endpoint 一致。
const DAEMON: &str = "http://127.0.0.1:41110";

/// 注释前缀启发式，与 vscode-ext 默认 `vimIme.commentPrefixes` 一致。
const COMMENT_PREFIXES: [&str; 9] = ["//", "///", "#", "/*", "*", "<!--", "--", "%", ";"];
/// 光标前回看的字符数（跨行，空行截断），同 `vimIme.lookBehindChars` 默认值。
const LOOK_BEHIND_CHARS: usize = 200;
/// 光标后窗口字符数（line-context 兜底用），同 `vimIme.lookAheadChars` 默认值。
const LOOK_AHEAD_CHARS: usize = 80;
/// 行文本字段的最大长度，同 vscode-ext 的截断值。
const MAX_LINE_TEXT: usize = 500;

#[derive(Default)]
pub struct Main;

impl Plugin for Main {
    fn activate(&mut self, _ctx: &openidea_plugin::Context) -> Result<(), Error> {
        host::subscribe(EventKind::InputModeChanged)?;
        Ok(())
    }

    // 插件不贡献命令；事件驱动一切。
    fn run_command(&mut self, id: &str, _ctx: &Invocation, _arg: Option<&str>) -> Result<Option<String>, Error> {
        Err(format!("unknown command {id}").into())
    }

    /// 事件按批到达（前端 500ms 攒批）。每个 input-mode-changed 都发一次
    /// decide：不做实例内去重——WASM 实例空闲即被回收，任何跨事件的状态
    /// 都可能丢（实测会吞掉 leave-insert），而 daemon 侧对"已在目标上"的
    /// decide 本来就幂等跳过，重复请求零成本。
    fn handle_events(&mut self, events: &[Event], ctx: &Invocation) {
        for event in events {
            let Event::Other { kind, data } = event else { continue };
            if kind != "input-mode-changed" {
                continue;
            }
            self.on_input_mode(data, ctx);
        }
    }
}

impl Main {
    fn on_input_mode(&mut self, data: &str, ctx: &Invocation) {
        let Ok(value) = serde_json::from_str::<serde_json::Value>(data) else {
            host::log(LogLevel::Warn, "switchim: bad input-mode-changed payload");
            return;
        };
        let mode = value.get("mode").and_then(|m| m.as_str()).unwrap_or("normal");
        // replace 与 insert 一样是"正在输入"状态，同 vscode-ext 的处理。
        let insert = mode == "insert" || mode == "replace";

        let event = if insert { "enter-insert" } else { "leave-insert" };
        let mut payload = json!({ "event": event });
        if insert {
            match ctx.editor() {
                Some(editor) => match features_of(&editor) {
                    Ok(features) => payload["features"] = features,
                    Err(err) => host::log(LogLevel::Warn, &format!("switchim: {err}")),
                },
                // 非文本编辑器（欢迎页等）：不带特征，daemon 走默认英文。
                None => {}
            }
        }

        match decide(&payload) {
            Ok(()) => host::log(LogLevel::Info, &format!("switchim: {event} -> ok")),
            Err(err) => host::log(LogLevel::Warn, &format!("switchim: {event} failed: {err}")),
        }
    }
}

/// POST `/v1/decide`。daemon 不在线（HTTP 连接失败）时静默降级——
/// OpenIDEA 自身没有内置切换，此时输入法保持不变，不影响编辑。
fn decide(payload: &serde_json::Value) -> Result<(), String> {
    let request = HttpRequest {
        method: "POST".to_string(),
        url: format!("{DAEMON}/v1/decide"),
        headers: vec![("Content-Type".to_string(), "application/json".to_string())],
        body: Some(serde_json::to_vec(payload).map_err(|e| e.to_string())?),
        timeout_ms: Some(1000),
    };
    let response = host::fetch(&request).map_err(|e| e.to_string())?;
    match response.status {
        200 => Ok(()),
        // 带上 daemon 的错误正文（如 "did not stick (active=…)"），日志里直接可读。
        status => Err(format!(
            "decide returned HTTP {status}: {}",
            String::from_utf8_lossy(&response.body)
        )),
    }
}

/// 从聚焦编辑器提取 features JSON。失败只影响本次决策质量，不致命。
fn features_of(editor: &TextEditor) -> Result<serde_json::Value, String> {
    let document = editor.document().map_err(|e| e.to_string())?;
    let selections = editor.selections().map_err(|e| e.to_string())?;
    // 行号 0-based，列为 UTF-16 单位。取第一个选区的末端：普通光标时
    // start==end，选区进插入（c 等）后已坍缩为光标。
    let Some(range) = selections.first() else {
        return Ok(json!({ "fileType": editor.language() }));
    };
    Ok(features(
        &document.text,
        range.end.line,
        range.end.character,
        &editor.language(),
    ))
}

/// 特征提取，逐条对应 vscode-ext/src/features.ts（纯函数，无副作用）。
fn features(text: &str, line: u32, character_utf16: u32, file_type: &str) -> serde_json::Value {
    // CodeMirror 的文本用 \n 分行；0-based 行号越界按末行处理。
    let lines: Vec<&str> = text.split('\n').collect();
    let line_idx = (line as usize).min(lines.len().saturating_sub(1));
    let current = lines[line_idx];
    let prefix_end = utf16_floor(current, character_utf16 as usize);
    let prefix = &current[..prefix_end];

    let comment_prefix = detect_comment_prefix(prefix, &COMMENT_PREFIXES);
    let comment_has_cjk = comment_prefix
        .map(|p| has_cjk(prefix.trim_start()[p.len()..].trim_start()))
        .unwrap_or(false);

    json!({
        "fileType": file_type,
        "inComment": comment_prefix.is_some(),
        "commentHasCJK": comment_has_cjk,
        "lineCJKRatio": cjk_ratio(prefix),
        "lineText": take_chars(prefix, MAX_LINE_TEXT),
        "fullLineText": take_chars(current, MAX_LINE_TEXT),
        "afterCursorText": take_chars(&current[prefix_end..], LOOK_AHEAD_CHARS),
        "beforeCursorText": text_before_cursor(&lines, line_idx, prefix_end, LOOK_BEHIND_CHARS),
    })
}

/// CJK ideographs、CJK 标点与全角形。与 daemon 的 IsCJK 同源。
fn is_cjk(c: char) -> bool {
    matches!(c as u32, 0x3400..=0x4DBF | 0x4E00..=0x9FFF | 0xF900..=0xFAFF | 0x3000..=0x303F | 0xFF00..=0xFFEF)
}

fn has_cjk(s: &str) -> bool {
    s.chars().any(is_cjk)
}

/// 忽略空白后的 CJK 占比；空串为 0。
fn cjk_ratio(s: &str) -> f64 {
    let (mut cjk, mut total) = (0u32, 0u32);
    for c in s.chars() {
        if c.is_whitespace() {
            continue;
        }
        total += 1;
        if is_cjk(c) {
            cjk += 1;
        }
    }
    if total == 0 { 0.0 } else { cjk as f64 / total as f64 }
}

/// 行首注释前缀检测：trimStart 后按声明顺序做 startsWith，首个命中即停。
fn detect_comment_prefix<'a>(text: &str, prefixes: &[&'a str]) -> Option<&'a str> {
    let trimmed = text.trim_start();
    prefixes.iter().find(|p| !p.is_empty() && trimmed.starts_with(**p)).copied()
}

/// UTF-16 列 → 字节偏移。列落在代理对中间时停在该字符之前。
fn utf16_floor(s: &str, units: usize) -> usize {
    let mut remaining = units;
    let mut byte = 0usize;
    for c in s.chars() {
        let width = c.len_utf16();
        if width > remaining {
            break;
        }
        remaining -= width;
        byte += c.len_utf8();
    }
    byte
}

/// 按字符数截断（代码点口径，不是 UTF-16）。
fn take_chars(s: &str, max: usize) -> String {
    s.chars().take(max).collect()
}

/// 光标前文本：当前行前缀 + 逐行向上回看非空行，空行截断（段落分隔），
/// 总长超过 max_chars 时取末尾。对齐 vscode-ext 的 textBeforeCursor。
fn text_before_cursor(lines: &[&str], line_idx: usize, prefix_byte: usize, max_chars: usize) -> String {
    if max_chars == 0 {
        return String::new();
    }
    let mut parts: Vec<String> = vec![lines[line_idx][..prefix_byte].to_string()];
    let mut cur = line_idx;
    while cur > 0 {
        let joined: usize = parts.iter().map(|p| p.chars().count()).sum();
        if joined >= max_chars {
            break;
        }
        cur -= 1;
        let text = lines[cur];
        if text.trim().is_empty() {
            break;
        }
        parts.insert(0, text.to_string());
    }
    let joined = parts.join("\n");
    let total = joined.chars().count();
    if total <= max_chars {
        joined
    } else {
        joined.chars().skip(total - max_chars).collect()
    }
}

register_plugin!(Main);

#[cfg(test)]
mod tests {
    use super::*;
    use openidea_plugin::mock::MockHost;
    use openidea_plugin::HttpResponse;
    use std::cell::RefCell;
    use std::rc::Rc;

    fn event(mode: &str) -> Event {
        Event::Other {
            kind: "input-mode-changed".to_string(),
            data: format!(r#"{{"path":"/p/a.go","mode":"{mode}","sub":null}}"#),
        }
    }

    fn mock() -> MockHost {
        // mock 默认授权不含 net:*，fetch 会 Denied；与 plugin.toml 的清单对齐。
        MockHost::install().with_capabilities(&["editor.read", "events", "events.input", "net:127.0.0.1"])
    }

    fn recorder() -> Rc<RefCell<Vec<HttpRequest>>> {
        Rc::new(RefCell::new(Vec::new()))
    }

    fn install_recorder(
        host: &MockHost,
        requests: &Rc<RefCell<Vec<HttpRequest>>>,
    ) {
        let sink = requests.clone();
        host.on_fetch(move |req| {
            sink.borrow_mut().push(req.clone());
            Ok(HttpResponse { status: 200, headers: vec![], body: vec![] })
        });
    }

    #[test]
    fn entering_insert_on_a_chinese_comment_decides_zh_features() {
        let host = mock();
        host.open_editor(
            "/p/a.go",
            "go",
            "// 中文注释\nconst x = 1;\n",
            &[(0, 9, 0, 9)],
        );
        let requests = recorder();
        install_recorder(&host, &requests);

        let mut plugin = Main::default();
        plugin.handle_events(&[event("insert")], &host.invocation());
        let captured = requests.borrow();
        assert_eq!(captured.len(), 1);
        assert_eq!(captured[0].url, "http://127.0.0.1:41110/v1/decide");
        let body: serde_json::Value = serde_json::from_slice(captured[0].body.as_ref().unwrap()).unwrap();
        assert_eq!(body["event"], "enter-insert");
        assert_eq!(body["features"]["fileType"], "go");
        assert_eq!(body["features"]["inComment"], true);
        assert_eq!(body["features"]["commentHasCJK"], true);
        assert_eq!(body["features"]["beforeCursorText"], "// 中文注释");
    }

    #[test]
    fn leaving_insert_posts_leave_without_features() {
        let host = mock();
        host.open_editor("/p/a.go", "go", "fn main() {}\n", &[]);
        let requests = recorder();
        install_recorder(&host, &requests);

        let mut plugin = Main::default();
        plugin.handle_events(&[event("insert"), event("normal")], &host.invocation());
        let captured = requests.borrow();
        assert_eq!(captured.len(), 2);
        let leave: serde_json::Value =
            serde_json::from_slice(captured[1].body.as_ref().unwrap()).unwrap();
        assert_eq!(leave["event"], "leave-insert");
        assert!(leave.get("features").is_none());
    }

    #[test]
    fn every_transition_posts_decide() {
        let host = mock();
        host.open_editor("/p/a.go", "go", "", &[]);
        let requests = recorder();
        install_recorder(&host, &requests);

        // 不去重：连续两个进入插入的事件也各发一次，交给 daemon 幂等跳过。
        let mut plugin = Main::default();
        plugin.handle_events(&[event("insert"), event("replace")], &host.invocation());
        let captured = requests.borrow();
        assert_eq!(captured.len(), 2);
        let second: serde_json::Value =
            serde_json::from_slice(captured[1].body.as_ref().unwrap()).unwrap();
        assert_eq!(second["event"], "enter-insert");
    }

    #[test]
    fn daemon_offline_does_not_panic() {
        let host = mock();
        host.fail_fetch(Some(Error::Failed("connection refused".into())));
        let mut plugin = Main::default();
        // 不应 panic，阶段状态仍推进。
        plugin.handle_events(&[event("insert")], &host.invocation());
        plugin.handle_events(&[event("normal")], &host.invocation());
    }

    #[test]
    fn before_cursor_walks_back_until_a_blank_line() {
        let text = "上一段。\n\n代码前一行\nconst x = 1;";
        let lines: Vec<&str> = text.split('\n').collect();
        // 末行行首：向上回看一行，遇空行截断（空行本身在更上方才截断）。
        let got = text_before_cursor(&lines, 3, 0, 200);
        assert_eq!(got, "代码前一行\n");
        // 空行行首：空行是"当前行"，不拦住它上面的非空行。
        let got = text_before_cursor(&lines, 1, 0, 200);
        assert_eq!(got, "上一段。\n");
    }

    #[test]
    fn before_cursor_is_capped_to_max_chars() {
        let text = "五五四五四五五四五\nconst x;";
        let lines: Vec<&str> = text.split('\n').collect();
        let got = text_before_cursor(&lines, 1, 0, 6);
        assert_eq!(got, "四五五四五\n");
    }

    #[test]
    fn utf16_columns_with_surrogate_pairs() {
        // 😀 是 2 个 UTF-16 单位；列 3 指向 😀 之后的 b。
        let line = "a😀b";
        assert_eq!(utf16_floor(line, 1), 1); // a
        assert_eq!(utf16_floor(line, 3), "a😀".len()); // b 之前
        assert_eq!(utf16_floor(line, 2), 1); // 落在代理对中间，停在 a 后
    }

    #[test]
    fn comment_detection_follows_prefix_order() {
        let prefixes = COMMENT_PREFIXES;
        assert_eq!(detect_comment_prefix("  // 注释", &prefixes), Some("//"));
        assert_eq!(detect_comment_prefix("#!/usr/bin/env", &prefixes), Some("#"));
        assert_eq!(detect_comment_prefix("const x = 1;", &prefixes), None);
        assert!(has_cjk("前缀 text"));
        assert!(!has_cjk("plain ascii"));
        assert!((cjk_ratio("中文 abc") - 0.4).abs() < 1e-9);
        assert_eq!(cjk_ratio("   "), 0.0);
    }
}
