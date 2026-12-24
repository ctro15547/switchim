local M = {}

local config_module = require("switchim.config")
local client = require("switchim.client")
local features = require("switchim.features")

local state = {
  config = nil,
  enabled = false,
  in_insert = false,
  warned = false,
  busy = false,
  queue = {},
  last_result = nil,
  startup_attempted = false,
}

local function notify(message, level)
  if state.config and state.config.notify then
    vim.notify("switchim: " .. message, level or vim.log.levels.INFO)
  end
end

local function is_insert_mode(mode)
  mode = mode or vim.api.nvim_get_mode().mode
  local first = mode:sub(1, 1)
  return first == "i" or first == "R"
end

local function enqueue(item)
  state.queue[#state.queue + 1] = item
  M._pump()
end

local function queue_startup_switch()
  if not state.enabled or not state.config.startup_switch_en or state.startup_attempted then
    return
  end
  state.startup_attempted = true
  enqueue({ kind = "startup-switch", requires_enabled = true })
end

local function report_error(err)
  if not state.warned then
    notify("switchd unavailable: " .. tostring(err), vim.log.levels.WARN)
    state.warned = true
  end
end

local function finish_request(result, err, item)
  state.busy = false
  if err then
    report_error(err)
  else
    state.warned = false
    state.last_result = result
    if item.on_success then
      item.on_success(result)
    end
  end
  M._pump()
end

function M._pump()
  if state.busy or #state.queue == 0 then return end
  local item = state.queue[1]
  if (item.mode or item.requires_enabled) and not state.enabled then
    return
  end
  table.remove(state.queue, 1)

  state.busy = true
  if item.kind == "startup-switch" then
    -- The daemon's leave-insert decision targets English unless a global
    -- manual override is active. This single request honors the override and
    -- does not mutate the shared Vim phase.
    client.post(state.config.endpoint, "/v1/decide", {
      event = "leave-insert",
    }, state.config.request_timeout_ms, function(result, err)
      finish_request(result, err, item)
    end)
  elseif item.method == "GET" then
    client.get(state.config.endpoint, item.path, state.config.request_timeout_ms, function(result, err)
      finish_request(result, err, item)
    end)
  else
    client.post(state.config.endpoint, item.path, item.body, state.config.request_timeout_ms, function(result, err)
      finish_request(result, err, item)
    end)
  end
end

local function enqueue_mode(insert)
  if not state.enabled then return end
  local item = { method = "POST", path = "/v1/decide", mode = true, insert = insert }
  if insert then
    local ok, context = pcall(features.extract, vim.api.nvim_get_current_buf(), state.config)
    if not ok then
      report_error("could not read editor context: " .. tostring(context))
      context = nil
    end
    item.body = { event = "enter-insert", features = context }
  else
    item.body = { event = "leave-insert" }
  end
  -- Keep every edge in order. Collapsing to the newest event can drop a
  -- leave-insert between two enter-insert events and leave the IM incorrect.
  enqueue(item)
end

local function mode_changed(event)
  if not state.enabled then return end
  -- ModeChanged's match is old:new. Consume each edge synchronously: deferring
  -- and re-checking the live mode can erase a fast i<Esc> pair entirely.
  local new_mode = event and event.match and event.match:match(":(.+)$")
  if not new_mode then return end
  local insert = is_insert_mode(new_mode)
  if insert == state.in_insert then return end
  state.in_insert = insert
  enqueue_mode(insert)
end

local function create_commands()
  local commands = {
    SwitchIMEnable = function()
      state.enabled = true
      state.in_insert = is_insert_mode()
      queue_startup_switch()
      if state.in_insert then enqueue_mode(true) end
      M._pump()
      notify("enabled")
    end,
    SwitchIMDisable = function()
      state.enabled = false
      for index = #state.queue, 1, -1 do
        if state.queue[index].mode or state.queue[index].requires_enabled then
          table.remove(state.queue, index)
        end
      end
      notify("disabled")
    end,
    SwitchIMOverrideZh = function() M.override("zh") end,
    SwitchIMOverrideEn = function() M.override("en") end,
    SwitchIMOverrideAuto = function() M.override("auto") end,
    SwitchIMStatus = function() M.status() end,
  }
  for name, callback in pairs(commands) do
    vim.api.nvim_create_user_command(name, callback, { desc = "switchim: " .. name })
  end
end

function M.override(target)
  if not state.config then
    error("switchim.setup() must be called before override")
  end
  if target ~= "zh" and target ~= "en" and target ~= "auto" then
    error("switchim.override target must be zh, en or auto")
  end
  enqueue({ method = "POST", path = "/v1/override", body = { target = target }, on_success = function(result)
    notify("global override: " .. tostring(result.override))
  end })
end

function M.status()
  if not state.config then
    notify("not configured; call require('switchim').setup()")
    return
  end
  local result = { endpoint = state.config.endpoint, enabled = state.enabled }
  enqueue({ method = "GET", path = "/v1/health", on_success = function(health)
    result.health = health
    enqueue({ method = "GET", path = "/v1/current", on_success = function(current)
      local logical = current.logical ~= "" and current.logical or "unknown"
      notify(string.format("%s | enabled=%s | backend=%s | input=%s (%s) | %s",
        result.endpoint, tostring(result.enabled), tostring(result.health.backend),
        logical, tostring(current.id), tostring(result.health.version)))
    end })
  end })
end

function M.setup(user_config)
  local ok, major, minor = pcall(function()
    local version = vim.version()
    return version.major, version.minor
  end)
  if not ok or major < 0 or (major == 0 and minor < 10) then
    error("switchim requires Neovim 0.10 or newer (vim.system support)")
  end

  local previous_enabled = state.enabled
  state.config = config_module.setup(user_config)
  state.enabled = state.config.enable
  state.in_insert = is_insert_mode()
  state.warned = false

  local group = vim.api.nvim_create_augroup("switchim", { clear = true })
  vim.api.nvim_create_autocmd("ModeChanged", { group = group, callback = mode_changed })

  if state.enabled and not state.startup_hook_created and vim.v.vim_did_enter ~= 1 then
    state.startup_hook_created = true
    vim.api.nvim_create_autocmd("VimEnter", {
      group = group,
      once = true,
      callback = queue_startup_switch,
    })
  end

  if state.enabled and vim.v.vim_did_enter == 1 then
    -- setup() after VimEnter still normalizes once per Neovim session.
    queue_startup_switch()
  elseif state.enabled and not previous_enabled and state.startup_hook_created then
    -- Re-enabling a client disabled before VimEnter also normalizes once.
    queue_startup_switch()
  end

  for _, name in ipairs({ "SwitchIMEnable", "SwitchIMDisable", "SwitchIMOverrideZh", "SwitchIMOverrideEn", "SwitchIMOverrideAuto", "SwitchIMStatus" }) do
    pcall(vim.api.nvim_del_user_command, name)
  end
  create_commands()
  return M
end

return M
