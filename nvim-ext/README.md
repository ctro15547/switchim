# switchim for Neovim

Thin Lua client for the local `switchd` daemon. The daemon remains responsible for input-source IDs and the shared decision policy; this plugin only reads editor context and posts JSON to its loopback HTTP API.

## Requirements

- Neovim 0.10+ (`vim.system()`)
- `curl` on `PATH`
- `switchd` running locally

The plugin has no LuaRocks, npm, or Go dependency.

## Install

With lazy.nvim:

```lua
{
  dir = "/path/to/switchim/nvim-ext",
  name = "switchim",
  config = function()
    require("switchim").setup()
  end,
}
```

With packer.nvim:

```lua
use {
  "/path/to/switchim/nvim-ext",
  config = function()
    require("switchim").setup()
  end,
}
```

For a manual runtime path, add this repository's `nvim-ext` directory to `runtimepath`, then call `require("switchim").setup()` from `init.lua`.

## Configuration

```lua
require("switchim").setup({
  enable = true,
  endpoint = nil, -- discover ~/.switchd/endpoint.json, fallback to port 41110
  notify = true,
  startup_switch_en = true, -- normalize to the daemon's leave-insert target once per session
  lookbehind_chars = 200,
  lookahead_chars = 80,
  max_line_chars = 500,
  request_timeout_ms = 1500,
  comment_prefixes = { "//", "///", "#", "/*", "*", "<!--", "--", "%", ";" },
})
```

Endpoint resolution is explicit URL → `~/.switchd/endpoint.json` port → `http://127.0.0.1:41110`.

## Commands

- `:SwitchIMEnable` / `:SwitchIMDisable`
- `:SwitchIMOverrideZh` / `:SwitchIMOverrideEn` / `:SwitchIMOverrideAuto`
- `:SwitchIMStatus`

Override is stored by `switchd` and is **global to all clients** (Neovim, VS Code, OpenIDEA), not local to this buffer or editor.

## Behavior and limitations

- Uses `ModeChanged` and mode-state edges (`i`, `R`, `Rv`) so Replace and Virtual Replace are covered; duplicate Insert events are not separately acted on.
- When enabled, startup sends one asynchronous `/v1/decide` `leave-insert` request per Neovim session, which selects English in auto mode. A daemon-wide manual override still takes precedence. Set `startup_switch_en = false` to disable this behavior.
- HTTP work uses asynchronous `vim.system()` and `curl`, with a queue that serializes all mode transitions to preserve daemon side-effect order. Rapid `i` / `Esc` cycles retain every edge; failed daemon calls do not block editing and offline warnings are deduplicated until recovery.
- Leave-insert sends `/v1/decide` with `leave-insert`; enter-insert sends features and lets the daemon make the decision. Neovim does not call `/v1/phase` or `/v1/obtain` and does not alter shared Vim phase state.
- Input-source switching affects the OS globally. Focus/blur switching is explicitly out of scope in this version, especially for terminal Neovim where the terminal host and Neovim focus cannot be reliably distinguished. Leaving Neovim does not save/restore an input source; only entering/leaving Neovim's insert-like modes is handled.
- Comment recognition is intentionally a line-prefix heuristic, not a syntax parser. Feature values use UTF-8 characters while Neovim cursor columns are UTF-8 byte offsets.

## Safe local test

Run headless feature and mode-event tests using `nvim --headless -u NONE -i NONE` and a mock HTTP server. Avoid calling the live daemon's default `/v1/decide`, `/v1/switch`, or `/v1/override` during tests: those endpoints can change the real input source or shared override state. If manually testing live strategy decisions, pass `"switch": false` to `/v1/decide`.
