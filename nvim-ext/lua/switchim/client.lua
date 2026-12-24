local M = {}

local function decode_response(path, result, callback)
  local stdout = result.stdout or ""
  local body, status = stdout:match("^(.*)\n(%d%d%d)%s*$")
  if not body then
    callback(nil, string.format("switchd: malformed HTTP response from %s", path))
    return
  end
  local ok, decoded = pcall(vim.json.decode, body)
  if not ok then
    callback(nil, string.format("switchd: invalid JSON from %s", path))
    return
  end
  if result.code ~= 0 then
    callback(nil, string.format("switchd: curl exited with code %d", result.code))
    return
  end
  if tonumber(status) < 200 or tonumber(status) >= 300 then
    callback(nil, decoded.error or string.format("switchd: HTTP %s from %s", status, path))
    return
  end
  callback(decoded, nil)
end

local function request(method, base, path, body, timeout_ms, callback)
  if type(vim.system) ~= "function" then
    callback(nil, "switchim requires Neovim 0.10+ (vim.system unavailable)")
    return
  end

  local argv = {
    "curl", "--silent", "--show-error", "--noproxy", "*", "--max-time",
    string.format("%.3f", timeout_ms / 1000), "--output", "-",
    "--write-out", "\n%{http_code}", "--request", method,
    "--header", "Accept: application/json",
  }
  if body ~= nil then
    argv[#argv + 1] = "--header"
    argv[#argv + 1] = "Content-Type: application/json"
    argv[#argv + 1] = "--data-binary"
    argv[#argv + 1] = "@-"
  end
  argv[#argv + 1] = base .. path

  local options = { text = true, timeout = timeout_ms }
  if body ~= nil then
    options.stdin = vim.json.encode(body)
  end
  local ok, process = pcall(vim.system, argv, options, vim.schedule_wrap(function(result)
    decode_response(path, result, callback)
  end))
  if not ok then
    callback(nil, tostring(process))
  end
end

function M.get(base, path, timeout_ms, callback)
  request("GET", base, path, nil, timeout_ms, callback)
end

function M.post(base, path, body, timeout_ms, callback)
  request("POST", base, path, body, timeout_ms, callback)
end

return M
