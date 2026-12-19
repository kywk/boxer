local json = require("cjson.safe").new()
json.decode_array_with_array_mt(true)
local policy = require "kong.plugins.boxer.policy"
local fetch = require("kong.plugins.boxer.runtime").fetch

-- B2 accepts just this reviewed graph. Kong fills omitted record fields with null.
local endpoint = "/customers/{id}/overview"
local filter = [[{
  id: .customer.id,
  name: .customer.name,
  activePolicies: [.policies.items[] | select(.active == true) | .id]
}
]]
local nodes = {
  { id="customer", type="call", service="customer-api", method="GET",
    path="/customers/{id}", inputs={id="request.path.id"} },
  { id="policies", type="call", service="policy-api", method="GET",
    path="/customers/{id}/policies", inputs={id="request.path.id"} },
  { id="compose", type="jq", outputMode="single", jq=filter,
    inputs={customer="customer.body", policies="policies.body"} },
  { id="result", type="response", status=200, headers={["Content-Type"]="application/json"},
    inputs={body="compose"} },
}

local function matches(actual, expected)
  if type(expected) ~= "table" then return actual == expected end
  if type(actual) ~= "table" then return false end
  for k,v in pairs(expected) do
    if not matches(actual[k],v) then return false end
  end
  for k,v in pairs(actual) do
    if expected[k] == nil and v ~= ngx.null then return false end
  end
  return true
end

local function present(v)
  return v ~= nil and v ~= ngx.null
end

local function validate(conf)
  if not (present(conf.mode) or present(conf.path) or present(conf.services) or present(conf.nodes)) then
    return require("kong.plugins.boxer.plan")(conf)
  end
  if present(conf.plan) or present(conf.plan_hash) or conf.mode ~= "aggregate"
     or conf.path ~= endpoint or not matches(conf.nodes,nodes) then
    return nil, "unsupported aggregate graph"
  end
  local raw = os.getenv("BOXER_AGGREGATE_SERVICES") or ""
  local allowed = json.decode(raw)
  local targets = {}
  if type(allowed) ~= "table" or not policy.unique(raw) or not matches(conf.services,allowed) then
    return nil, "untrusted aggregate services"
  end
  for name in pairs(allowed) do
    if name ~= "customer-api" and name ~= "policy-api" then return nil, "unexpected service" end
  end
  for i=1,2 do
    local _, target = policy.origin(allowed[nodes[i].service])
    if not target or (target.scheme ~= "https" and target.host ~= "127.0.0.1") then
      return nil, "invalid aggregate origin"
    end
    targets[i] = target
  end
  return { targets=targets, response=nodes[4] }
end

local function execute(plan)
  local id = kong.request.get_raw_path():match("^/customers/([%w_~-]+)/overview$")
  if kong.request.get_method() ~= "GET" or not id or #id > 256 then
    return nil, 400, "BOXER_INVALID_INPUT"
  end
  local deadline = ngx.now() + 3
  local pending, input = {}, {}
  for i=1,2 do
    local n = nodes[i]
    pending[i] = ngx.thread.spawn(fetch, plan.targets[i],
      {method=n.method, path=(n.path:gsub("{id}",id))}, deadline)
  end
  for i=1,2 do
    local ok, value = ngx.thread.wait(pending[i])
    if ok and type(value) == "table" then input[nodes[i].id] = value end
  end
  local customer, items = input.customer, input.policies and input.policies.items
  if not customer or customer.id ~= id or type(customer.name) ~= "string"
     or getmetatable(items) ~= json.array_mt then
    return nil, 502, "BOXER_UPSTREAM"
  end
  for _,item in ipairs(items) do
    if type(item) ~= "table" or type(item.id) ~= "string" or type(item.active) ~= "boolean" then
      return nil, 502, "BOXER_UPSTREAM"
    end
  end
  local result = require("kong.plugins.boxer.jq_single")(filter, assert(json.encode(input)))
  if not result then return nil, 502, "BOXER_MAPPING" end
  return result
end

return { validate=validate, execute=execute }
