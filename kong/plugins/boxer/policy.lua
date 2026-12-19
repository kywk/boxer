local budget = require "kong.plugins.boxer.budget"
local auth = require "kong.plugins.boxer.auth"
local json = require("cjson.safe").new()
json.decode_array_with_array_mt(true)
json.decode_invalid_numbers(false)
json.decode_max_depth(64)

-- cjson keeps the last duplicate. Check keys (including escaped spellings)
-- after decoding valid JSON so a second binding cannot erase the first.
local function unique(raw)
  local stack, i = {}, 1
  while i <= #raw do
    local c = raw:sub(i,i)
    if c == "{" then stack[#stack+1] = {}
    elseif c == "}" then stack[#stack] = nil
    elseif c == '"' then
      local start = i
      repeat
        i = i + 1
        if raw:sub(i,i) == "\\" then i = i + 1 end
      until i > #raw or raw:sub(i,i) == '"'
      if raw:find("^%s*:", i+1) then
        local key = json.decode(raw:sub(start,i))
        local seen = stack[#stack]
        if not seen or not key or seen[key] then return false end
        seen[key] = true
      end
    end
    i = i + 1
  end
  return true
end

local function origin(raw)
  if type(raw) ~= "string" then return end
  local root = raw:gsub("/$", "")
  local scheme, host, suffix = root:match("^(https?)://([%w][%w.-]*)(.*)$")
  if not scheme then return end
  local port = scheme == "https" and 443 or 80
  if suffix ~= "" then
    if #suffix > 6 or not suffix:match("^:%d+$") then return end
    port = tonumber(suffix:sub(2))
    if port < 1 or port > 65535 then return end
  end
  return root, { scheme = scheme, host = host, port = port, ssl_server_name = host, ssl_verify = true }
end

local allowed = { id=true, name=true, type=true, root=true, secretRef=true, header=true }
local function profiles()
  local raw = os.getenv("BOXER_CREDENTIAL_PROFILES") or ""
  local list = json.decode(raw)
  if getmetatable(list) ~= json.array_mt or not unique(raw) then return end
  local index = {}
  for _, p in ipairs(list) do
    if type(p) ~= "table" or type(p.id) ~= "string" or #p.id > 128
       or not p.id:match("^[%w_.-]+$") or index[p.id]
       or type(p.name) ~= "string" or not p.name:find("%S") then return end
    for k,v in pairs(p) do
      if not allowed[k] or type(v) ~= "string" then return end
    end
    index[p.id] = p
  end
  return index
end

local function resolve(p, target, execute)
  local kind, name = p.type, "Authorization"
  if kind ~= "none" and target.scheme ~= "https" and target.host ~= "127.0.0.1" then return end
  local secret, header = p.secretRef or "", p.header or ""
  if secret == "BOXER_NESTING_KEY" then return end
  if kind == "none" or kind == "pass-through" then
    if secret ~= "" or header ~= "" then return end
    if kind == "none" then return {} end
  elseif kind == "oauth2" or kind == "mtls" then
    if target.scheme ~= "https" or header ~= "" or not secret:match("^[%a_][%w_]*$") then return end
    if not execute then return {} end
    local binding = auth.prepare(p, target, origin, json, unique)
    if not binding then return end
    if kind == "oauth2" then return {}, binding end
    return {}
  elseif kind == "basic" or kind == "api-key" then
    if not secret:match("^[%a_][%w_]*$") then return end
    if kind == "basic" then
      if header ~= "" then return end
    else
      name = header ~= "" and header or "X-API-Key"
      local lower = name:lower()
      if lower == budget.header:lower() or #name > 64 or lower:match("^x%-forwarded") or lower:match("^x%-kong%-")
         or (lower ~= "apikey" and lower ~= "api-key" and not lower:match("^x%-[%w-]+$")) then return end
    end
  else return end
  if not execute then return {} end
  local value
  if kind == "pass-through" then
    local headers, err = kong.request.get_headers()
    if err then return end
    value = headers.authorization
  else
    value = os.getenv(secret)
  end
  if type(value) ~= "string" or #value > 8192 or not value:find("%S") or value:find("[^ -~]") then return end
  if kind == "basic" then
    if not value:match("^[^:]+:.+$") then return end
    value = "Basic " .. ngx.encode_base64(value)
  end
  return { [name] = value }
end

local fields = { id=true, method=true, url=true, credentialRef=true, optional=true, fallback=true,
                 nestedFlowId=true, maxAttempts=true, timeoutMs=true, delayMs=true }
local function prepare(steps, execute)
  if #steps > 30 then return end
  local roots, ids, calls, index = {}, {}, {}
  local function add(raw)
    local root, target = origin((raw:gsub("^ +",""):gsub(" +$","")))
    if root then roots[root] = target end
    return root
  end
  local gateway_root = add(os.getenv("BOXER_GATEWAY_URL") or "")
  for raw in (os.getenv("BOXER_DIRECT_ROOTS") or ""):gmatch("[^,]+") do add(raw) end
  for i,s in ipairs(steps) do
    if type(s) ~= "table" or type(s.id) ~= "string" or #s.id > 64
       or not s.id:match("^[%a_][%w_]*$") or ids[s.id]
       or s.method ~= "GET" or type(s.url) ~= "string" then return end
    for k in pairs(s) do if not fields[k] then return end end
    ids[s.id] = true
    local root, path = s.url:match("^(https?://[^/]+)(/.*)$")
    local target = roots[root]
    if not target or path:find("//",1,true) or path:sub(-1) == "/" then return end
    if s.nestedFlowId ~= nil and
       (os.getenv("BOXER_NESTING_ENABLED") ~= "1" or not budget.target(s.nestedFlowId)
        or root ~= gateway_root or (target.scheme ~= "https" and target.host ~= "127.0.0.1")) then
      return
    end
    local capture = false
    for part in path:gmatch("[^/]+") do
      if part == "{id}" and not capture then capture = true
      elseif not part:match("^[%w_-]+$") then return end
    end
    local headers, token = {}
    if s.credentialRef ~= nil then
      index = index or profiles()
      local p = index and index[s.credentialRef]
      -- Never attach client identity to the shared allowlist entry.
      local bound, isolated = origin(p and p.root)
      if bound ~= root then return end
      target = isolated
      headers, token = resolve(p, target, execute)
      if not headers then return end
    end
    calls[i] = { target=target, path=path, token=token, headers=headers, capture=capture }
  end
  return calls, ids
end

return { prepare=prepare, unique=unique, origin=origin }
