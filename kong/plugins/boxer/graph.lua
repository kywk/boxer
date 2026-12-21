local json = require "cjson.safe"
local policy = require "kong.plugins.boxer.policy"
local jq = require "kong.plugins.boxer.jq_single"
local methods = {GET=true, POST=true, PUT=true, PATCH=true, DELETE=true}
local reserved = {request=true, response=true, service_request=true, service_response=true}
local fields = {
  call={service=true, method=true, path=true, timeoutMs=true, retry=true},
  jq={jq=true, outputMode=true},
  branch={jq=true, ["then"]=true, ["else"]=true},
  switch={jq=true, cases=true, ["else"]=true},
  merge={mode=true, key=true, branches=true},
  service_request={},
  response={status=true, headers=true},
}

local function identifier(s)
  return s:match("^%a[%w_]*$")
end

local function parameters(path)
  assert(#path <= 2048 and path:sub(1,1)=="/" and not path:find("//",1,true))
  local names, count = {}, 0
  for part in path:gmatch("[^/]+") do
    local key = part:match("^{(%a[%w_]*)}$")
    if key then
      count = count+1
      assert(count<=32 and not names[key])
      names[key] = true
    else
      assert(part:match("^[%w_~-]+$"))
    end
  end
  return names
end

local function targets(services)
  local raw = os.getenv("BOXER_AGGREGATE_SERVICES") or ""
  local allowed = json.decode(raw)
  assert(type(allowed)=="table" and next(allowed) and policy.unique(raw))
  local result = {}
  for name,url in pairs(allowed) do
    assert(services[name]==url)
    local _, target = policy.origin(url)
    assert(target and (target.scheme=="https" or target.host=="127.0.0.1"))
    result[name] = target
  end
  for name in pairs(services) do assert(result[name]) end
  return result
end

local function limit(value, max, default)
  if value==nil then return default end
  assert(value>=1 and value<=max and value%1==0)
  return value
end

-- Normalize Kong's optional record fields without modifying cached config.
local function record(src)
  local dst = {}
  for k,v in pairs(src) do if v~=ngx.null then dst[k]=v end end
  return dst
end

local function indexNodes(nodes, plan, proxy)
  local index = {}
  assert(#nodes>=1 and #nodes<=50)
  for _,src in ipairs(nodes) do
    local n = record(src)
    assert(identifier(n.id) and not reserved[n.id] and not index[n.id] and fields[n.type])
    for k in pairs(n) do
      assert(k=="id" or k=="type" or k=="inputs" or k=="after" or fields[n.type][k])
    end
    n.inputs, n.deps = n.inputs or {}, {}
    local count = 0
    for key in pairs(n.inputs) do
      count = count+1
      assert(count<=50 and identifier(key))
    end
    if n.type=="call" then
      assert(plan.targets[n.service] and n.method=="GET")
      n.timeout = limit(n.timeoutMs,3000,3000)/1000
      if n.retry then
        n.retry = record(n.retry)
        assert(limit(n.retry.maxAttempts,3))
      end
      local keys = parameters(n.path)
      for k in pairs(keys) do assert(n.inputs[k]) end
      for k in pairs(n.inputs) do assert(keys[k]) end
    elseif n.type=="jq" then
      assert(jq.safe(n.jq))
      assert(n.outputMode=="single" or n.outputMode=="array" or n.outputMode=="first")
    elseif n.type=="branch" or n.type=="switch" then
      assert(jq.safe(n.jq) and n["else"])
      if n.type=="branch" then
        assert(n["then"])
      else
        local size = 0
        for _ in pairs(n.cases) do size=size+1 end
        assert(size>=1 and size<=50)
      end
      n.choices = {}
    elseif n.type=="merge" then
      if n.mode=="named" then
        assert(count>0 and not n.branches and not n.key)
      else
        assert(count==0 and #n.branches>=1 and #n.branches<=50)
        assert((n.mode=="object" or n.mode=="array") and not n.key
          or n.mode=="byKey" and n.key and n.key~="")
      end
    else
      assert(count==1 and n.inputs.body)
      if n.type=="service_request" then
        assert(proxy and not plan.before)
        plan.before = n
      else
        assert(not plan.response)
        plan.response = n
        n.status = n.status or 0
        assert(proxy and n.status==0 or n.status>=200 and n.status<=599)
        for k,v in pairs(n.headers or {}) do
          assert(k=="Content-Type" and v=="application/json")
        end
      end
    end
    index[n.id] = n
    plan.nodes[#plan.nodes+1] = n
  end
  assert(plan.response)
  return index
end

local function bindDependencies(nodes, index, params, proxy)
  for _,n in ipairs(nodes) do
    local function edge(ref, control, conditional)
      if not control then
        if ref=="request.body" or params[ref:match("^request%.path%.(%a[%w_]*)$")] then return end
        if proxy and ref=="service_response.body" then
          n.needsService = true
          return
        end
      end
      local id = ref:match("^[^.]+")
      local dep = index[id]
      assert(dep and dep.type~="response" and dep.type~="service_request")
      assert(ref==id or not control and dep.type=="call" and
        (ref==id..".body" or ref==id..".status"))
      if conditional then n.choices[ref] = dep else n.deps[id] = dep end
    end
    for _,ref in pairs(n.inputs) do edge(ref,false) end
    for _,ref in ipairs(n.after or {}) do edge(ref,true) end
    for _,ref in ipairs(n.branches or {}) do edge(ref,false) end
    if n.choices then
      edge(n["else"],false,true)
      if n["then"] then edge(n["then"],false,true) end
      for _,ref in pairs(n.cases or {}) do edge(ref,false,true) end
    end
  end
end

local function assignPhases(plan, proxy, maxCalls)
  -- Validate even unreachable subgraphs. Only schedule the two roots' closures.
  local calls = proxy and 1 or 0
  local function visit(n, phase)
    assert(not n.visiting)
    if n.phase then return end
    assert(phase~="before" or not n.needsService)
    n.visiting = true
    for _,dep in pairs(n.deps) do visit(dep,phase) end
    for _,dep in pairs(n.choices or {}) do visit(dep,phase) end
    n.visiting, n.phase = nil, phase
    if phase~="unused" and n.type=="call" then calls=calls+1 end
  end
  if plan.before then visit(plan.before,"before") end
  visit(plan.response,"after")
  for _,n in ipairs(plan.nodes) do visit(n,"unused") end
  plan.maxCalls = limit(maxCalls,30,30)
  assert(calls<=plan.maxCalls)
end

local function compile(c)
  local proxy = c.mode=="proxy"
  assert(proxy or c.mode=="aggregate")
  assert(not c.plan and not c.plan_hash)
  local plan = {
    targets=targets(c.services), path=c.path, upstream=c.upstream,
    method=c.method or (not proxy and "GET"),
    timeout=limit(c.timeoutMs,10000,3000)/1000,
    width=limit(c.maxConcurrent,10,2), nodes={},
  }
  assert(proxy and plan.targets[c.upstream] and methods[plan.method]
    or not proxy and not c.upstream and plan.method=="GET")
  local params = parameters(c.path)
  local index = indexNodes(c.nodes, plan, proxy)
  bindDependencies(plan.nodes, index, params, proxy)
  assignPhases(plan, proxy, c.maxCalls)
  return plan
end

return function(conf)
  local c = record(conf)
  if c.service_id and c.mode ~= "proxy" then return nil, "service requires proxy" end
  if c.plan or c.plan_hash then
    for _,key in ipairs({"mode","services","nodes","path","method","upstream","maxConcurrent","maxCalls","timeoutMs"}) do
      if c[key]~=nil then return nil,"mixed plan and graph" end
    end
    return require("kong.plugins.boxer.plan")(conf)
  end
  local ok, plan = pcall(compile,c)
  if ok then return plan end
  return nil,"invalid boxer graph or untrusted services"
end
