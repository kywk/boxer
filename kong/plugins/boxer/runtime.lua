local http = require "resty.http"
local json = require("cjson.safe").new()
json.decode_array_with_array_mt(true)
json.decode_invalid_numbers(false)
json.decode_max_depth(64)
local limit = 2000000

local policy = require "kong.plugins.boxer.policy"

local function mapping(body)
  if type(body) == "string" then return { [""] = body } end
  if type(body) == "table" and not getmetatable(body) and next(body) then return body end
end

local function validate(plan)
  local calls, ids = policy.prepare(plan.steps, false)
  local fields = mapping(plan.response.body)
  if not calls or not fields then return false end
  local count = 0
  for _,ref in pairs(fields) do
    count = count + 1
    if count > 30 or type(ref) ~= "string" then return false end
    local id, tail = ref:match("^%$([%w_]+)(.*)$")
    if not ids[id] then return false end
    local remainder, depth = tail:gsub("%.[%w_-]+", "")
    if depth > 63 or remainder ~= "" then return false end
  end
  return true
end

local function read(client, target, path, headers)
  local ok, err = client:connect(target)
  if not ok then return nil, err end
  local res
  res, err = client:request({ method = "GET", path = path, headers = headers })
  if not res then return nil, err end
  if res.status == 204 then return json.null end
  if res.status < 200 or res.status >= 300 then return nil end
  local chunks, size = {}, 0
  while true do
    local chunk, problem = res.body_reader(8192)
    if problem then return nil, problem end
    if not chunk then break end
    size = size + #chunk
    if size > limit then return nil end
    chunks[#chunks + 1] = chunk
  end
  return json.decode(table.concat(chunks))
end

-- Socket timeouts alone restart on each chunk. Race the whole call against one timer.
local function fetch(target, path, headers, deadline)
  local budget = math.min(3, deadline - ngx.now())
  if budget <= 0 then return nil, "timeout" end
  local client = http.new()
  client:set_timeout(math.ceil(budget * 1000))
  local timer = ngx.thread.spawn(function()
    ngx.sleep(budget)
    return nil, "timeout"
  end)
  local call = ngx.thread.spawn(read, client, target, path, headers)
  local ok, value, err = ngx.thread.wait(call, timer)
  ngx.thread.kill(timer)
  ngx.thread.kill(call)
  client:close()
  if not ok then return nil end
  return value, err
end

local function input()
  local capture = kong.request.get_uri_captures().named.id
  -- Decode a path segment once, preserving literal plus signs.
  local id = capture and capture:gsub("%%(%x%x)", function(h) return string.char(tonumber(h, 16)) end)
  if not id or #id == 0 or #id > 256
     or id == "." or id == ".." or id:find("[/%c%%\\]") then
    return nil
  end
  return id:gsub("[^%w._~-]", function(c) return string.format("%%%02X", c:byte()) end)
end

local function execute(plan)
  local deadline = ngx.now() + 10
  if kong.request.get_method() ~= "GET" then return nil, 400, "BOXER_INVALID_INPUT" end
  local calls = policy.prepare(plan.steps, true)
  if not calls then return nil, 500, "BOXER_INVALID_CONFIG" end
  local outputs, id = {}, nil
  for _, call in ipairs(calls) do
    if call.capture then
      id = id or input()
      if not id then return nil, 400, "BOXER_INVALID_INPUT" end
      call.path = call.path:gsub("{id}", function() return id end)
    end
  end
  for i, call in ipairs(calls) do
    local value, err = fetch(call.target, call.path, call.headers, deadline)
    if value == nil then
      if err == "timeout" then return nil, 504, "BOXER_TIMEOUT" end
      return nil, 502, "BOXER_UPSTREAM_FAILED"
    end
    outputs[plan.steps[i].id] = value
  end
  local result, sizes, size = {}, {}, 0
  for key, ref in pairs(mapping(plan.response.body)) do
    local value = outputs
    for part in ref:gmatch("[%w_-]+") do
      if type(value) ~= "table" then return nil, 500, "BOXER_MAPPING_FAILED" end
      value = value[part]
    end
    if value == nil then return nil, 500, "BOXER_MAPPING_FAILED" end
    if not sizes[ref] then
      local encoded = json.encode(value)
      if not encoded then return nil, 500, "BOXER_MAPPING_FAILED" end
      sizes[ref] = #encoded
    end
    size = size + sizes[ref]
    if size > 2 * limit then return nil, 500, "BOXER_MAPPING_FAILED" end
    result[key] = value
  end
  if type(plan.response.body) == "string" then result = result[""] end
  local body = json.encode(result)
  if not body then return nil, 500, "BOXER_MAPPING_FAILED" end
  if ngx.now() >= deadline then return nil, 504, "BOXER_TIMEOUT" end
  return body
end

return { validate = validate, execute = execute }
