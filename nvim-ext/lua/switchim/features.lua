local M = {}

local function decode_chars(text)
  local chars, codepoints = {}, {}
  local index = 1
  while index <= #text do
    local first = text:byte(index)
    local length, codepoint
    if first < 0x80 then
      length, codepoint = 1, first
    elseif first >= 0xC2 and first <= 0xDF then
      length = 2
      local b2 = text:byte(index + 1) or 0
      codepoint = (first - 0xC0) * 0x40 + (b2 - 0x80)
    elseif first >= 0xE0 and first <= 0xEF then
      length = 3
      local b2, b3 = text:byte(index + 1) or 0, text:byte(index + 2) or 0
      codepoint = (first - 0xE0) * 0x1000 + (b2 - 0x80) * 0x40 + (b3 - 0x80)
    elseif first >= 0xF0 and first <= 0xF4 then
      length = 4
      local b2, b3, b4 = text:byte(index + 1) or 0, text:byte(index + 2) or 0, text:byte(index + 3) or 0
      codepoint = (first - 0xF0) * 0x40000 + (b2 - 0x80) * 0x1000 + (b3 - 0x80) * 0x40 + (b4 - 0x80)
    else
      length, codepoint = 1, first
    end
    if index + length - 1 > #text then
      length, codepoint = 1, first
    end
    chars[#chars + 1] = text:sub(index, index + length - 1)
    codepoints[#codepoints + 1] = codepoint
    index = index + length
  end
  return chars, codepoints
end

local function is_cjk(codepoint)
  return (codepoint >= 0x3400 and codepoint <= 0x4DBF)
    or (codepoint >= 0x4E00 and codepoint <= 0x9FFF)
    or (codepoint >= 0xF900 and codepoint <= 0xFAFF)
    or (codepoint >= 0x3000 and codepoint <= 0x303F)
    or (codepoint >= 0xFF00 and codepoint <= 0xFFEF)
end

local function is_space(codepoint)
  return (codepoint >= 0x09 and codepoint <= 0x0D)
    or codepoint == 0x20 or codepoint == 0x85 or codepoint == 0xA0
    or codepoint == 0x1680 or (codepoint >= 0x2000 and codepoint <= 0x200A)
    or codepoint == 0x2028 or codepoint == 0x2029 or codepoint == 0x202F
    or codepoint == 0x205F or codepoint == 0x3000
end

local function trim_start(text)
  return (text:gsub("^%s+", ""))
end

local function find_comment_prefix(prefix, prefixes)
  local trimmed = trim_start(prefix)
  for _, marker in ipairs(prefixes) do
    if marker ~= "" and trimmed:sub(1, #marker) == marker then
      return marker, trimmed:sub(#marker + 1)
    end
  end
  return nil, ""
end

local function bounded_before(bufnr, row, prefix, max_chars)
  if max_chars <= 0 then return "" end
  local parts = { prefix }
  local count = #decode_chars(prefix)
  local index = row - 2 -- buffer API uses zero-based line indices
  while index >= 0 and count < max_chars do
    local previous = vim.api.nvim_buf_get_lines(bufnr, index, index + 1, false)[1]
    if not previous or previous:match("^%s*$") then break end
    table.insert(parts, 1, previous)
    count = count + #decode_chars(previous) + 1
    index = index - 1
  end
  local chars = decode_chars(table.concat(parts, "\n"))
  if #chars > max_chars then
    local clipped = {}
    for i = #chars - max_chars + 1, #chars do clipped[#clipped + 1] = chars[i] end
    return table.concat(clipped)
  end
  return table.concat(parts, "\n")
end

local function take(chars, max_chars)
  local result = {}
  for i = 1, math.min(#chars, max_chars) do result[#result + 1] = chars[i] end
  return table.concat(result)
end

function M.extract(bufnr, opts)
  bufnr = bufnr or vim.api.nvim_get_current_buf()
  opts = opts or {}
  local cursor = vim.api.nvim_win_get_cursor(0)
  local row, byte_col = cursor[1], cursor[2]
  local lines = vim.api.nvim_buf_get_lines(bufnr, math.max(0, row - 2), row, false)
  local line = lines[#lines] or ""
  local prefix = line:sub(1, byte_col)
  local suffix = line:sub(byte_col + 1)
  local marker, comment_body = find_comment_prefix(prefix, opts.comment_prefixes or {})

  local prefix_chars, prefix_codepoints = decode_chars(prefix)
  local _, body_codepoints = decode_chars(comment_body)
  local ratio_count, cjk_count, comment_has_cjk = 0, 0, false
  for _, codepoint in ipairs(prefix_codepoints) do
    if not is_space(codepoint) then
      ratio_count = ratio_count + 1
      if is_cjk(codepoint) then cjk_count = cjk_count + 1 end
    end
  end
  for _, codepoint in ipairs(body_codepoints) do
    if is_cjk(codepoint) then comment_has_cjk = true; break end
  end

  local max_line = opts.max_line_chars or 500
  local lookbehind = opts.lookbehind_chars or 200
  local lookahead = opts.lookahead_chars or 80
  local suffix_chars = decode_chars(suffix)
  local clipped_prefix = take(prefix_chars, max_line)
  local whole_line_chars = decode_chars(line)

  return {
    fileType = vim.bo[bufnr].filetype or "",
    inComment = marker ~= nil,
    commentHasCJK = marker ~= nil and comment_has_cjk,
    lineCJKRatio = ratio_count == 0 and 0 or cjk_count / ratio_count,
    lineText = clipped_prefix,
    fullLineText = take(whole_line_chars, max_line),
    afterCursorText = take(suffix_chars, lookahead),
    beforeCursorText = bounded_before(bufnr, row, prefix, lookbehind),
  }
end

return M
