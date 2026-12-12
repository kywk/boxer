local http = require "resty.http"
local json = require("cjson.safe").new()
json.decode_array_with_array_mt(true)
json.decode_invalid_numbers(false)
json.decode_max_depth(64)
local limit = 2000000

local function gateway()
  local root = (os.getenv("BOXER_GATEWAY_URL") or ""):gsub("/$", "")
  local scheme, host, suffix = root:match("^(https?)://([%w][%w.-]*)(.*)$")
  if not scheme then return end
  local port = scheme == "https" and 443 or 80
  if suffix ~= "" then
    if #suffix > 6 or not suffix:match("^:%d+$") then return end
    port = tonumber(suffix:sub(2))
    if port < 1 or port > 65535 then return end
  end
  return { scheme = scheme, host = host, port = port, ssl_verify = true }, root
end

local function operation(step, id, url)
  if type(step) ~= "table" or step.id ~= id or step.method ~= "GET" or step.url ~= url then
    return false
  end
  for k in pairs(step) do
    if k ~= "id" and k ~= "method" and k ~= "url" then return false end
  end
  return true
end

local function validate(plan)
  local target, root = gateway()
  if not target or #plan.steps ~= 2 then return false end
  local customer = root .. "/customers/{id}"
  if not operation(plan.steps[1], "customer", customer)
     or not operation(plan.steps[2], "policies", customer .. "/policies") then return false end
  local body = plan.response.body
  if type(body) ~= "table" or getmetatable(body) or not next(body) then return false end
  local count = 0
  for _, ref in pairs(body) do
    count = count + 1
    if count > 16 or (ref ~= "$customer" and ref ~= "$policies" and ref ~= "$policies.items") then
      return false
    end
  end
  plan.target = target
  return true
end

local function read(client, target, path)
  local ok, err = client:connect(target)
  if not ok then return nil, err end
  local res
  res, err = client:request({ method = "GET", path = path })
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
local function fetch(target, path, deadline)
  local budget = math.min(3, deadline - ngx.now())
  if budget <= 0 then return nil, "timeout" end
  local client = http.new()
  client:set_timeout(math.ceil(budget * 1000))
  local timer = ngx.thread.spawn(function()
    ngx.sleep(budget)
    return nil, "timeout"
  end)
  local call = ngx.thread.spawn(read, client, target, path)
  local ok, value, err = ngx.thread.wait(call, timer)
  ngx.thread.kill(timer)
  ngx.thread.kill(call)
  client:close()
  if not ok then return nil end
  return value, err
end

local function execute(plan)
  local deadline = ngx.now() + 10
  local capture = kong.request.get_uri_captures().named.id
  -- Decode a path segment once, preserving literal plus signs.
  local id = capture and capture:gsub("%%(%x%x)", function(h) return string.char(tonumber(h, 16)) end)
  if kong.request.get_method() ~= "GET" or not id or #id == 0 or #id > 256
     or id == "." or id == ".." or id:find("[/%c%%\\]") then
    return nil, 400, "BOXER_INVALID_INPUT"
  end
  id = id:gsub("[^%w._~-]", function(c) return string.format("%%%02X", c:byte()) end)
  local outputs = {}
  for _, step in ipairs(plan.steps) do
    local path = "/customers/" .. id .. (step.id == "policies" and "/policies" or "")
    local value, err = fetch(plan.target, path, deadline)
    if value == nil then
      if err == "timeout" then return nil, 504, "BOXER_TIMEOUT" end
      return nil, 502, "BOXER_UPSTREAM_FAILED"
    end
    outputs["$" .. step.id] = value
  end
  local policies = outputs["$policies"]
  if type(policies) == "table" then outputs["$policies.items"] = policies.items end
  local result, sizes, size = {}, {}, 0
  for key, ref in pairs(plan.response.body) do
    local value = outputs[ref]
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
  local body = json.encode(result)
  if not body then return nil, 500, "BOXER_MAPPING_FAILED" end
  if ngx.now() >= deadline then return nil, 504, "BOXER_TIMEOUT" end
  return body
end

return { validate = validate, execute = execute }
