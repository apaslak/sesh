-- One connection for the whole fresh inventory; no handlers or persistent state.
local function encode(value)
  return assert(rex.json.encode(value))
end

-- Lua loses JSON array/null distinctions. Encode known array containers explicitly.
local function array(values, encode_item)
  if values == nil then return "null" end
  local items = {}
  for _, value in ipairs(values) do
    items[#items + 1] = encode_item(value)
  end
  return "[" .. table.concat(items, ",") .. "]"
end

-- Overrides are already-encoded JSON; all other fields retain Rex's normal encoding.
local function object(value, overrides)
  local fields = {}
  for key, item in pairs(value) do
    if overrides[key] == nil then
      fields[#fields + 1] = encode(key) .. ":" .. encode(item)
    end
  end
  for key, item in pairs(overrides) do
    fields[#fields + 1] = encode(key) .. ":" .. item
  end
  return "{" .. table.concat(fields, ",") .. "}"
end

local function encode_view(view)
  return object(view, {windows = array(view.windows, function(window)
    return object(window, {layers = array(window.layers, function(layer)
      return object(layer, {blocks = array(layer.blocks, encode)})
    end)})
  end)})
end

local status = assert(rex.call("server.status", {}))
-- Cross-session reads require an explicit server-wide subscription, even with --all.
local listed = assert(rex.call("session.attach_all", {event_scope = "session"}))
local views, processes = {}, {}

for _, item in ipairs(listed.sessions or {}) do
  local view = assert(rex.call("session.view", {session_id = item.session_id}))
  views[#views + 1] = encode(item.session_id) .. ":" .. encode_view(view)
  for _, window in ipairs(view.windows or {}) do
    for _, layer in ipairs(window.layers or {}) do
      for _, block in ipairs(layer.blocks or {}) do
        if block.creator_name == "com.superlogical.terminal"
            and not (block.label or ""):match("^sesh%-picker:") then
          local process, err = rex.call("block.method", {
            session_id = item.session_id, block_id = block.block_id, method = "process",
          })
          -- Listing tolerates unavailable processes; strict directory checks stay in Go.
          local observation
          if process then
            -- process always reports last_exit; Lua drops its null while still running.
            local overrides = {last_exit = encode(process.last_exit)}
            if process.ancestors ~= nil then
              overrides.ancestors = array(process.ancestors, encode)
            end
            observation = '{"data":' .. object(process, overrides) .. '}'
          else
            observation = encode({error = tostring(err)})
          end
          processes[#processes + 1] = encode(block.block_id) .. ":" .. observation
        end
      end
    end
  end
end

-- Write JSON directly: returning a Lua table would erase these distinctions again.
io.write('{"status":' .. encode(status)
  .. ',"list":' .. object(listed, {sessions = array(listed.sessions, encode)})
  .. ',"views":{' .. table.concat(views, ",")
  .. '},"processes":{' .. table.concat(processes, ",") .. '}}')
