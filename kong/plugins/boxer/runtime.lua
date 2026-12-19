local nesting = require "kong.plugins.boxer.budget"
local http = require "resty.http"
local json = require("cjson.safe").new()
json.decode_array_with_array_mt(true)
json.decode_invalid_numbers(false)
json.decode_max_depth(64)
local limit = 2000000

local auth = require "kong.plugins.boxer.auth"
local policy = require "kong.plugins.boxer.policy"

local program = require "kong.plugins.boxer.program"

local function validate(plan)
  local calls = policy.prepare(plan.steps, false)
  if not calls then return false end
  local ok = pcall(program.validate, plan, calls)
  return ok
end

local function read(client, target, request, token, graph)
  if target.ssl_client_cert and type(client.sock.setclientcert) ~= "function" then return nil end
  local ok, err = client:connect(target)
  if not ok then return nil, err end
  local res
  res, err = client:request(request)
  if not res then return nil, err end
  if graph then
    if graph ~= "proxy" and (res.status < 200 or res.status >= 300) then
      if res.status == 408 or res.status == 429 or res.status >= 500 and res.status <= 599 then
        return nil, "retry", res.headers["Retry-After"]
      end
      return nil
    end
    if res.status == 204 or res.status == 304 then
      return {status=res.status, body=json.null}
    end
  else
    if token and res.status ~= 200 then return nil end
    if res.status == 204 then return json.null end
    if res.status == 502 or res.status == 503 or res.status == 504 then return nil, "retry" end
    if res.status < 200 or res.status >= 300 then return nil end
  end
  local chunks, size = {}, 0
  while true do
    local chunk, problem = res.body_reader(8192)
    if problem then return nil, problem end
    if not chunk then break end
    size = size + #chunk
    if size > (token and 65536 or graph and 262144 or limit) then return nil, "limit" end
    chunks[#chunks + 1] = chunk
  end
  local raw = table.concat(chunks)
  local value = json.decode(raw)
  if graph then
    if value == nil or not policy.unique(raw) then return nil end
    return {status=res.status, body=value}
  end
  if token then
    if value and policy.unique(raw) then return auth.bearer(value) end
    return nil
  end
  return value
end

-- Socket timeouts alone restart on each chunk. Race the whole call against one timer.
local function fetch(target, request, deadline, token, graph)
  local budget = deadline - ngx.now()
  if budget <= 0 then return nil, "timeout" end
  local client = http.new()
  client:set_timeout(math.ceil(budget * 1000))
  local timer = ngx.thread.spawn(function()
    ngx.sleep(budget)
    return nil, "timeout"
  end)
  local call = ngx.thread.spawn(read, client, target, request, token, graph)
  local ok, value, err, retryAfter = ngx.thread.wait(call, timer)
  ngx.thread.kill(timer)
  ngx.thread.kill(call)
  client:close()
  if not ok then return nil end
  if graph == "call" and err and err ~= "timeout" and err ~= "limit" then
    return nil, "retry", retryAfter
  end
  return value, err
end

local function segment(id)
  if type(id) ~= "string" or #id == 0 or #id > 256
     or id == "." or id == ".." or id:find("[/%c%%\\]") then return nil end
  return (id:gsub("[^%w._~-]", function(c) return string.format("%%%02X", c:byte()) end))
end

local function input()
  local capture = kong.request.get_uri_captures().named.id
  if capture then
    return segment((capture:gsub("%%(%x%x)", function(h) return string.char(tonumber(h,16)) end)))
  end
end

-- Only these errors can enter a handler. Internal exceptions and hard stops
-- escape all recovery paths, including optional calls.
local mapping = {500, "BOXER_MAPPING_FAILED"}
local upstream = {502, "BOXER_UPSTREAM_FAILED"}
local timeout = {504, "BOXER_TIMEOUT"}
local exhausted = {500, "BOXER_LIMIT_EXCEEDED"}
local invalid = {400, "BOXER_INVALID_INPUT"}
local function recoverable(err)
  if err ~= mapping and err ~= upstream and err ~= timeout then error(err,0) end
end

local function stop(ctx, err)
  ctx.stop = ctx.stop or err
  error(ctx.stop,0)
end

local function check(ctx)
  if ctx.stop then error(ctx.stop,0) end
  ngx.update_time()
  if ngx.now() >= ctx.deadline then stop(ctx,timeout) end
end

local function evaluate(v, vars)
  if type(v) == "string" and v:sub(1,1) == "$" then
    local value = vars
    for part in v:gmatch("[%w_-]+") do
      if type(value) ~= "table" or program.array(value) then error(mapping) end
      value = value[part]
    end
    if value == nil then error(mapping) end
    return value
  elseif type(v) == "table" and v.count then
    local items = evaluate(v.count,vars)
    if not program.array(items) then error(mapping) end
    return #items
  elseif type(v) == "table" and v.eq then
    local a,b = evaluate(v.eq[1],vars), evaluate(v.eq[2],vars)
    if type(a) == "table" or type(a) ~= type(b) then error(mapping) end
    return a == b
  end
  return v
end

local transient = { retry=true, timeout=true, closed=true, ["connection refused"]=true,
                    ["connection reset by peer"]=true, ["no route to host"]=true }

local function invoke(ctx,n,vars)
  local call = ctx.calls[n.step]
  local s, path = call.step, call.path
  if call.capture then
    local id
    if n.arg ~= nil then
      id = segment(evaluate(n.arg,vars))
      if not id then error(mapping) end
    else
      id = input()
      if not id then stop(ctx,invalid) end
    end
    path = path:gsub("{id}", function() return id end)
  end
  local attempts = program.number(s.maxAttempts,3,1)
  local delay = program.number(s.delayMs,1000,100)/1000
  local seconds = program.number(s.timeoutMs,3000,3000)/1000
  local cost = nesting.cost(ctx,call)
  if not cost then stop(ctx,exhausted) end
  for i=1,attempts do
    check(ctx)
    if ctx.remaining < cost then stop(ctx,exhausted) end
    if i > 1 then
      if ngx.now()+delay >= ctx.deadline then stop(ctx,timeout) end
      ngx.sleep(delay)
      check(ctx)
      if ctx.remaining < cost then stop(ctx,exhausted) end
    end
    -- No yield between the last balance check and this per-attempt debit.
    ctx.remaining = ctx.remaining - cost
    local deadline = math.min(ctx.deadline, ngx.now()+seconds)
    local headers = call.headers
    if call.token then
      local err
      headers, err = fetch(call.token.target,call.token.request(),deadline,true)
      check(ctx)
      if not headers then
        if err == "limit" then stop(ctx,exhausted) end
        stop(ctx,err == "timeout" and timeout or upstream)
      end
    end
    if s.nestedFlowId then
      local ms = math.floor(deadline*1000)
      deadline = ms/1000
      headers = program.copy(headers)
      headers[nesting.header] = nesting.sign(ctx.secret,s.nestedFlowId,ctx.depth+1,ms)
    end
    local value, err = fetch(call.target,{method="GET",path=path,headers=headers},deadline)
    check(ctx)
    if value ~= nil then return value end
    if err == "limit" then stop(ctx,exhausted) end
    if i == attempts or not transient[err] then
      if s.optional then
        if s.fallback ~= nil then return s.fallback end
        return json.null
      end
      error(err == "timeout" and timeout or upstream)
    end
  end
end

-- The parent runs one worker inline. Nested groups can always make progress
-- when all nine extra workers are occupied. No yield between taking jobs.
local function parallel(ctx, count, width, fn)
  local results, failures, threads, cursor = {}, {}, {}, 0
  local function worker()
    while cursor < count and not ctx.stop do
      cursor = cursor + 1
      local i = cursor
      local ok, value = pcall(fn,i)
      if ok then results[i] = value else failures[i] = value end
    end
  end
  for _=2,math.min(count,width) do
    if ctx.free == 0 or cursor >= count then break end
    ctx.free = ctx.free - 1
    threads[#threads+1] = ngx.thread.spawn(worker)
  end
  worker()
  for _,thread in ipairs(threads) do
    local ok, err = ngx.thread.wait(thread)
    ctx.free = ctx.free + 1
    if not ok then stop(ctx,err) end
  end
  check(ctx)
  for i=1,count do
    if failures[i] then error(failures[i],0) end
  end
  return results
end

local function size(ctx,value)
  local encoded = json.encode(value)
  if not encoded then error(mapping) end
  if #encoded > 2*limit then stop(ctx,exhausted) end
  return #encoded
end

local function run(ctx, list, vars)
  for _,n in ipairs(list) do
    check(ctx)
    ctx.work = ctx.work + 1
    if ctx.work > 10000 then stop(ctx,exhausted) end
    local op = n.op
    if op == "call" then
      local ok, value = pcall(invoke,ctx,n,vars)
      if not ok then
        check(ctx)
        recoverable(value)
        if not n.onError then error(value,0) end
        local local_vars = program.copy(vars)
        run(ctx,n.onError,local_vars)
        value = local_vars[n.step]
      end
      vars[n.step] = value
    elseif op == "set" then
      vars[n.id] = evaluate(n.value,vars)
    elseif op == "if" then
      local test = evaluate(n.test,vars)
      if type(test) ~= "boolean" then error(mapping) end
      run(ctx,test and n["then"] or n["else"],vars)
    elseif op == "switch" then
      local key = evaluate(n.value,vars)
      if type(key) ~= "string" then error(mapping) end
      run(ctx,n.cases[key] or n.default,vars)
    elseif op == "fork" then
      local branches = parallel(ctx,#n.branches,10,function(i)
        local branch = program.copy(vars)
        run(ctx,n.branches[i],branch)
        return branch
      end)
      for _,branch in ipairs(branches) do
        for k,v in pairs(branch) do vars[k] = v end
      end
    elseif op == "each" then
      local items = evaluate(n.items,vars)
      if not program.array(items) then error(mapping) end
      if #items > 20 then stop(ctx,exhausted) end
      local results = parallel(ctx,#items,program.number(n.concurrency,10,1),function(i)
        local inner = program.copy(vars)
        inner.item, inner.index = items[i], i-1
        run(ctx,n["do"],inner)
        local value = evaluate(n.yield,inner)
        ctx.collected = ctx.collected + size(ctx,value)
        if ctx.collected > 2*limit then stop(ctx,exhausted) end
        return value
      end)
      vars[n.id] = setmetatable(results,json.array_mt)
    else
      error("unsupported instruction")
    end
  end
end

local function render(ctx,list,body)
  local vars, result, total = {}, {}, 0
  run(ctx,list,vars)
  for key,ref in pairs(program.mapping(body)) do
    local value = evaluate(ref,vars)
    total = total + size(ctx,value)
    if total > 2*limit then stop(ctx,exhausted) end
    result[key] = value
  end
  if type(body) == "string" then result = result[""] end
  local encoded = json.encode(result)
  if not encoded then error(mapping) end
  check(ctx)
  return encoded
end

local function execute(plan)
  local ctx, problem = nesting.start(plan)
  if problem then return nil, 500, "BOXER_INVALID_CONFIG" end
  if not ctx then return nil,unpack(invalid) end
  if #plan.steps == 0 and not plan.program then return plan.response.body end
  ctx.free, ctx.work, ctx.collected, ctx.calls = 9, 0, 0, {}
  if kong.request.get_method() ~= "GET" then return nil, 400, "BOXER_INVALID_INPUT" end
  local calls = policy.prepare(plan.steps,true)
  if not calls then return nil, 500, "BOXER_INVALID_CONFIG" end
  for i,call in ipairs(calls) do
    call.step = plan.steps[i]
    ctx.calls[call.step.id] = call
    if not plan.program and call.capture and not input() then return nil,unpack(invalid) end
  end
  local ok, result = pcall(render,ctx,plan.program or program.sequential(plan.steps),plan.response.body)
  if not ok and not ctx.stop and plan.onError and
      (result == upstream or result == timeout or result == mapping) then
    ok, result = pcall(render,ctx,plan.onError,plan.response.body)
  end
  if ok then return result end
  if ctx.stop then result = ctx.stop end
  if result == mapping or result == upstream or result == timeout or result == exhausted or result == invalid then
    return nil,unpack(result)
  end
  error(result,0)
end

return { validate=validate, execute=execute, fetch=fetch }
