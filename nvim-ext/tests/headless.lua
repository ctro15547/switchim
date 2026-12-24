local repo = vim.fn.getcwd()
vim.opt.runtimepath:prepend(repo .. "/nvim-ext")

local function equal(actual, expected, label)
  assert(vim.deep_equal(actual, expected), string.format("%s: expected %s, got %s", label, vim.inspect(expected), vim.inspect(actual)))
end

-- Feature extraction: UTF-8 byte-column cursor and bounded context.
local feature = require("switchim.features")
vim.api.nvim_buf_set_lines(0, 0, -1, false, { "-- 中文 text", "", "const x = 1" })
vim.bo.filetype = "lua"
vim.api.nvim_win_set_cursor(0, { 1, #"-- 中文" })
local context = feature.extract(0, {
  comment_prefixes = { "--" }, lookbehind_chars = 200,
  lookahead_chars = 80, max_line_chars = 500,
})
assert(context.inComment and context.commentHasCJK, "CJK comment feature")
equal(context.lineText, "-- 中文", "prefix through UTF-8 cursor")
equal(context.afterCursorText, " text", "suffix after UTF-8 cursor")
equal(context.fullLineText, "-- 中文 text", "full line")
equal(context.fileType, "lua", "filetype")

vim.api.nvim_win_set_cursor(0, { 3, #"const x" })
context = feature.extract(0, { comment_prefixes = {}, lookbehind_chars = 200, lookahead_chars = 80, max_line_chars = 500 })
equal(context.beforeCursorText, "const x", "blank line truncates lookbehind")

-- Verify the real client request construction/parsing without running curl.
local client = require("switchim.client")
local old_system = vim.system
local captured
vim.system = function(argv, options, callback)
  captured = { argv = argv, options = options, callback = callback }
  return { kill = function() end }
end
local client_result
client.post("http://127.0.0.1:41110", "/v1/decide", { event = "enter-insert", switch = false }, 700, function(result, err)
  client_result = { result = result, err = err }
end)
assert(captured, "client used vim.system")
assert(captured.options.stdin:find('"switch":false', 1, true), "JSON is passed over stdin")
equal(captured.argv[#captured.argv], "http://127.0.0.1:41110/v1/decide", "HTTP URL")
local stdout = '{"target":"zh","reason":"comment-cjk"}\n200\n'
captured.callback({ code = 0, stdout = stdout, stderr = "" })
vim.wait(100)
assert(client_result and client_result.result.target == "zh" and not client_result.err, "client parses successful response")
vim.system = old_system

-- Replace client's transport before loading plugin lifecycle; all requests
-- remain inside this test and cannot affect the real switchd or input source.
local requests = {}
package.loaded["switchim.client"] = {
  post = function(base, path, body, timeout, callback)
    requests[#requests + 1] = { method = "POST", path = path, body = body, callback = callback }
  end,
  get = function(base, path, timeout, callback)
    requests[#requests + 1] = { method = "GET", path = path, callback = callback }
  end,
}
local switchim = require("switchim")
switchim.setup({ endpoint = "http://127.0.0.1:41110", notify = false })

local function feed(keys)
  vim.api.nvim_feedkeys(vim.api.nvim_replace_termcodes(keys, true, false, true), "xt", false)
  vim.wait(100)
end
local function complete_next()
  assert(#requests > 0, "expected request")
  local request = table.remove(requests, 1)
  request.callback({ target = "en", reason = "test", override = "auto", health = true, backend = "mock", version = "test", logical = "en", id = "fake" }, nil)
  vim.wait(50)
  return request
end
-- First session initialization requests the daemon's leave-insert decision.
-- That yields English in auto mode but respects global override and does not
-- mutate the shared Vim phase.
assert(#requests == 1, "startup switch should be queued once")
local startup = requests[1]
equal(startup.path, "/v1/decide", "startup decision endpoint")
equal(startup.body.event, "leave-insert", "startup uses leave-insert target")
assert(startup.body.switch ~= false, "startup must apply the decision")
assert(startup.body.source == nil, "startup must not alter shared Vim phase")
complete_next()

local function verify_cycle(enter_keys, mode_name)
  local before = #requests
  feed(enter_keys)
  assert(#requests == before + 1, mode_name .. " should generate enter request (count=" .. #requests .. ", mode=" .. vim.api.nvim_get_mode().mode .. ", enabled=" .. tostring(switchim.status ~= nil) .. ")")
  local enter = complete_next()
  equal(enter.body.event, "enter-insert", mode_name .. " enter event")
  assert(type(enter.body.features) == "table", mode_name .. " sends features")
  feed("<Esc>")
  assert(#requests == 1, mode_name .. " queues leave behind active request")
  -- In this test the enter completion is immediate, so the leave should be
  -- emitted during completion above; execute a bounded wait for scheduled API.
  vim.wait(100)
  assert(#requests == 1, mode_name .. " leave request")
  local leave = complete_next()
  equal(leave.body.event, "leave-insert", mode_name .. " leave event")
end

verify_cycle("i", "Insert")
verify_cycle("R", "Replace")
verify_cycle("gR", "Virtual Replace")

-- Keep rapid mode edges in exact order while the first HTTP request is still
-- active. In particular, do not collapse leave-insert out of i<Esc>i.
feed("i")
assert(#requests == 1, "rapid-cycle enter request starts")
feed("<Esc>")
feed("i")
assert(#requests == 1, "later mode edges wait behind active request")
local first_enter = complete_next()
equal(first_enter.body.event, "enter-insert", "rapid-cycle first event")
equal(#requests, 1, "leave request follows first enter")
local middle_leave = complete_next()
equal(middle_leave.body.event, "leave-insert", "rapid-cycle middle leave")
equal(#requests, 1, "second enter follows leave")
local last_enter = complete_next()
equal(last_enter.body.event, "enter-insert", "rapid-cycle final enter")
feed("<Esc>")
equal(#requests, 1, "final leave request")
equal(complete_next().body.event, "leave-insert", "final mode is normal")

-- Re-running setup in the same session must not issue another startup switch.
switchim.setup({ endpoint = "http://127.0.0.1:41110", notify = false })
equal(#requests, 0, "setup reload does not repeat startup switch")

-- A fresh session configured as disabled must not install a one-shot startup
-- hook; enabling after VimEnter queues normalization once.
package.loaded["switchim"] = nil
switchim = require("switchim")
switchim.setup({ endpoint = "http://127.0.0.1:41110", notify = false, enable = false })
equal(#requests, 0, "disabled setup does not queue startup switch")
vim.api.nvim_exec_autocmds("VimEnter", {})
equal(#requests, 0, "disabled startup does not switch")
vim.cmd("SwitchIMEnable")
equal(#requests, 1, "enabling after startup queues English normalization")
equal(complete_next().body.event, "leave-insert", "enable-after-startup target")

print("nvim-ext headless tests passed (mock transport; no live daemon calls)")
vim.cmd("qa!")
