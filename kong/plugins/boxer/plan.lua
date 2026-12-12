local json = require("cjson.safe").new()
local runtime = require "kong.plugins.boxer.runtime"
local sha256 = require "resty.sha256"
local hex = require("resty.string").to_hex

json.decode_array_with_array_mt(true)
json.decode_invalid_numbers(false)
json.decode_max_depth(64)

local function integer(n)
  return type(n) == "number" and n >= 1 and n <= 9007199254740991 and n % 1 == 0
end

local function only_fields(value, allowed)
  if type(value) ~= "table" then
    return false
  end
  for key in pairs(value) do
    if not allowed[key] then
      return false
    end
  end
  return true
end

local fields = { planVersion = true, flowId = true, revision = true, steps = true, program = true, onError = true, response = true }
local response_fields = { status = true, body = true, headers = true }

local function validate(conf)
  local raw = conf.plan
  if type(raw) ~= "string" or #raw > 65536 then
    return nil, "invalid plan size"
  end
  local digest = sha256:new()
  if not digest:update(raw) or hex(digest:final()) ~= conf.plan_hash then
    return nil, "plan hash mismatch"
  end

  local plan = json.decode(raw)
  if not plan or not require("kong.plugins.boxer.policy").unique(raw) then return nil, "invalid plan" end
  if not only_fields(plan, fields) or plan.planVersion ~= 1
     or type(plan.flowId) ~= "string" or not plan.flowId:find("%S")
     or not integer(plan.revision)
     or getmetatable(plan.steps) ~= json.array_mt then
    return nil, "expected a version 1 plan with steps"
  end

  local response = plan.response
  if not only_fields(response, response_fields) or not integer(response.status)
     or response.status < 200 or response.status > 599 then
    return nil, "invalid response"
  end
  if response.headers ~= nil then
    local h = response.headers
    if not only_fields(h, { ["X-Boxer-Test"] = true }) or getmetatable(h) then
      return nil, "invalid plan headers"
    end
    local v = h["X-Boxer-Test"]
    if v ~= nil and (type(v) ~= "string" or #v > 128 or not v:match("^[%w_.-]+$")) then
      return nil, "invalid plan header value"
    end
  end
  if next(plan.steps) or plan.program ~= nil or plan.onError ~= nil then
    if response.status == 204 or response.status == 205 or response.status == 304
       or not runtime.validate(plan) then return nil, "unsupported plan" end
    return plan
  end
  if response.status == 204 or response.status == 205 or response.status == 304 then
    if response.body ~= nil and response.body ~= json.null then
      return nil, "status forbids a body"
    end
    response.body = nil
  else
    if response.body == nil then
      return nil, "missing response body"
    end
    local body = json.encode(response.body)
    if not body then
      return nil, "invalid JSON body"
    end
    response.body = body
  end
  return plan
end

return validate
