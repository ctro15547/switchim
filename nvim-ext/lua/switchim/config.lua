local M = {}

M.defaults = {
  enable = true,
  endpoint = nil,
  notify = true,
  startup_switch_en = true,
  lookbehind_chars = 200,
  lookahead_chars = 80,
  max_line_chars = 500,
  comment_prefixes = { "//", "///", "#", "/*", "*", "<!--", "--", "%", ";" },
  request_timeout_ms = 1500,
}

local function copy(value)
  if type(value) ~= "table" then
    return value
  end
  local result = {}
  for key, item in pairs(value) do
    result[key] = copy(item)
  end
  return result
end

local function valid_port(port)
  return type(port) == "number" and port == math.floor(port) and port >= 1 and port <= 65535
end

function M.resolve_endpoint(explicit)
  if type(explicit) == "string" and explicit:match("^https?://") then
    return explicit:gsub("/+$", "")
  end

  local home = vim.fn.expand("~")
  local file = io.open(home .. "/.switchd/endpoint.json", "r")
  if file then
    local contents = file:read("*a")
    file:close()
    local ok, endpoint = pcall(vim.json.decode, contents)
    if ok and type(endpoint) == "table" and valid_port(endpoint.port) then
      return "http://127.0.0.1:" .. endpoint.port
    end
  end
  return "http://127.0.0.1:41110"
end

function M.setup(user_config)
  local result = copy(M.defaults)
  for key, value in pairs(user_config or {}) do
    result[key] = copy(value)
  end

  result.enable = result.enable ~= false
  result.notify = result.notify ~= false
  result.lookbehind_chars = math.max(0, tonumber(result.lookbehind_chars) or M.defaults.lookbehind_chars)
  result.lookahead_chars = math.max(0, tonumber(result.lookahead_chars) or M.defaults.lookahead_chars)
  result.max_line_chars = math.max(1, tonumber(result.max_line_chars) or M.defaults.max_line_chars)
  result.request_timeout_ms = math.max(1, tonumber(result.request_timeout_ms) or M.defaults.request_timeout_ms)
  if type(result.comment_prefixes) ~= "table" then
    result.comment_prefixes = copy(M.defaults.comment_prefixes)
  end
  result.endpoint = M.resolve_endpoint(result.endpoint)
  return result
end

return M
