local json = require("cjson.safe").new()
json.decode_array_with_array_mt(true)
json.decode_invalid_numbers(false)
json.decode_max_depth(64)
local policy = require "kong.plugins.boxer.policy"
local fetch = require("kong.plugins.boxer.runtime").fetch
local jq = require "kong.plugins.boxer.jq_single"
local validate = require "kong.plugins.boxer.graph"

local function segment(s)
  return type(s)=="string" and #s<=256 and s:match("^[%w_~-]+$")
end

local function capture(template, path, values)
  local pattern = template:gsub("%-","%%-"):gsub("{%w[%w_]*}","([%%w_~-]+)")
  local matches = {path:match("^"..pattern.."$")}
  if not matches[1] then return false end
  local i = 1
  for name in template:gmatch("{([%w_]+)}") do
    if not segment(matches[i]) then return false end
    values["request.path."..name] = matches[i]
    i = i+1
  end
  return true
end

local function expired(ctx)
  ngx.update_time()
  return ngx.now() >= ctx.deadline
end

local function ready(n, values)
  for id in pairs(n.deps) do if values[id]==nil then return false end end
  return true
end

local function retryDelay(policy, attempt, header)
  local delay = (policy.backoffMs or 0)/1000
  if policy.exponential then delay = delay * 2^(attempt-1) end
  if policy.jitter then delay = delay * math.random() end
  if type(header)=="string" then
    local seconds = header:match("^%s*(%d+)%s*$")
    if seconds then return math.max(delay,tonumber(seconds)) end
    local date = ngx.parse_http_time(header)
    if date then return math.max(delay,date-ngx.now()) end
  end
  return delay
end

-- Shared by all threads and both proxy phases. No yield between check and debit.
local function charge(ctx)
  if ctx.remaining==0 then
    ctx.exhausted = true
    return false
  end
  ctx.remaining = ctx.remaining-1
  return true
end

local function call(ctx,n)
  local path = n.path:gsub("{([%w_]+)}",function(k)
    return assert(segment(ctx.values[n.inputs[k]]))
  end)
  local attempts = n.retry and n.retry.maxAttempts or 1
  for attempt=1,attempts do
    if expired(ctx) then return nil,"timeout" end
    if not charge(ctx) then return nil,"limit" end
    local reply,err,header = fetch(ctx.plan.targets[n.service], {method="GET",path=path},
      math.min(ctx.deadline,ngx.now()+n.timeout),nil,"call")
    if attempt==attempts or (err~="retry" and err~="timeout") then return reply,err end
    if expired(ctx) then return nil,"timeout" end
    local delay = retryDelay(n.retry,attempt,header)
    if delay>=ctx.deadline-ngx.now() then return nil,err end
    if delay>0 then ngx.sleep(delay) end
  end
end

local function batch(ctx, nodes)
  local pending = {}
  for i,n in ipairs(nodes) do pending[i] = ngx.thread.spawn(call,ctx,n) end
  local failure
  for i,n in ipairs(nodes) do
    local ok, reply, err = ngx.thread.wait(pending[i])
    if ok and reply then
      ctx.values[n.id] = reply
      ctx.values[n.id..".body"] = reply.body
      ctx.values[n.id..".status"] = reply.status
    elseif err=="timeout" then failure=504
    else failure=failure or 502 end
  end
  return failure
end

local function schedule(ctx,phase,root)
  local values = ctx.values
  while values[root.id]==nil do
    local calls, progressed = {}, false
    for _,n in ipairs(ctx.plan.nodes) do
      if expired(ctx) then return 504 end
      if n.phase==phase and values[n.id]==nil and ready(n,values) then
        progressed = true
        if n.type=="call" then
          calls[#calls+1] = n
          if #calls==ctx.plan.width then break end
        elseif n.type=="jq" then
          local input = {}
          for key,ref in pairs(n.inputs) do input[key]=values[ref] end
          local raw = jq.execute(n.jq,json.encode(input),n.outputMode,ctx.deadline)
          if raw then values[n.id]=json.decode(raw) end
          if values[n.id]==nil then return 502,"BOXER_MAPPING" end
        else
          values[n.id] = values[n.inputs.body]
        end
      end
    end
    assert(progressed)
    local failure = batch(ctx,calls)
    if failure then return failure end
  end
end

local function bound(plan, route, service)
  local target = plan.targets[plan.upstream]
  return service and service.name == plan.upstream and service.host == target.host
    and service.protocol == target.scheme and service.port == target.port
    and (not service.path or service.path == ngx.null or service.path == "/")
    and not route.strip_path and not route.preserve_host
    and (not route.methods or route.methods == ngx.null or
      (#route.methods == 1 and route.methods[1] == plan.method) or plan.serviceScope)
end

local function run(ctx)
  local plan, values = ctx.plan, ctx.values
  local path, method = kong.request.get_raw_path(), kong.request.get_method()
  if method~=plan.method or not capture(plan.path,path,values) then
    if plan.serviceScope then return end
    return 400
  end
  if plan.upstream and not bound(plan,kong.router.get_route(),kong.router.get_service()) then
    return 500,"BOXER_INVALID_CONFIG"
  end
  local raw, err = kong.request.get_raw_body()
  if err or raw and #raw>262144 then return 413 end
  values["request.body"] = json.null
  if raw and #raw>0 then
    local media = (kong.request.get_header("Content-Type") or ""):lower():match("^%s*([^;%s]+)")
    local encoding = kong.request.get_header("Content-Encoding")
    if media~="application/json" or encoding and encoding:lower()~="identity" then return 415 end
    values["request.body"] = json.decode(raw)
    if values["request.body"]==nil or not policy.unique(raw) then return 400 end
  end
  if plan.upstream then
    if plan.before then
      local status,code = schedule(ctx,"before",plan.before)
      if status then return status,code end
      raw = json.encode(values[plan.before.id])
      if not raw or #raw>262144 then return 502,"BOXER_MAPPING" end
      kong.service.request.set_raw_body(raw)
      kong.service.request.set_header("Content-Type","application/json")
    end
    for _,name in ipairs({"Authorization","Cookie","X-API-Key","Accept-Encoding"}) do
      kong.service.request.clear_header(name)
    end
    if not charge(ctx) then return 500,"BOXER_LIMIT_EXCEEDED" end
    kong.ctx.plugin.proxy = ctx
    return
  end
  plan.status = plan.response.status
  return schedule(ctx,"after",plan.response)
end

local function resume(ctx)
  local plan = ctx.plan
  local service = kong.service.response
  local status = service.get_status()
  plan.status = plan.response.status == 0 and status or plan.response.status
  local value = json.null
  if status ~= 204 and status ~= 304 then
    local raw = service.get_raw_body()
    local media = (service.get_header("Content-Type") or ""):lower():match("^%s*([^;%s]+)")
    local encoding = service.get_header("Content-Encoding")
    if not raw or #raw > 262144 or media ~= "application/json"
       or encoding and encoding:lower() ~= "identity" or not policy.unique(raw) then return 502 end
    value = json.decode(raw)
    if value == nil then return 502 end
  end
  ctx.values["service_response.body"] = value
  return schedule(ctx,"after",plan.response)
end

local function execute(plan, pending)
  local ctx = pending or {plan=plan,values={},remaining=plan.maxCalls,deadline=ngx.now()+plan.timeout}
  local phase = pending and resume or run
  local status,code = phase(ctx)
  if ctx.exhausted then return nil,500,"BOXER_LIMIT_EXCEEDED" end
  if expired(ctx) or status==504 then return nil,504,"BOXER_TIMEOUT" end
  if status then return nil,status,code or (status==502 and "BOXER_UPSTREAM" or "BOXER_INVALID_INPUT") end
  if plan.upstream and not pending then return end
  if plan.status==204 or plan.status==304 then return nil end
  local body = json.encode(ctx.values[plan.response.id])
  if not body or #body>262144 then return nil,502,"BOXER_MAPPING" end
  return body
end

return {validate=validate,execute=execute}
