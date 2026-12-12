-- Validation follows every path. A scope entry is true when definitely bound,
-- false when only some paths bind it (reserved, but unavailable to readers).
local json = require "cjson"
local function array(v) return getmetatable(v) == json.array_mt end
local function copy(t)
  local out = {}
  for k,v in pairs(t) do out[k] = v end
  return out
end

local forbidden = { __proto__=true, constructor=true, prototype=true }
local function identifier(id)
  return type(id) == "string" and #id <= 64 and id:match("^[%a_][%w_]*$") and not forbidden[id]
end

local function reference(ref, scope)
  assert(type(ref) == "string")
  local id, tail = ref:match("^%$([%w_]+)(.*)$")
  assert(scope[id] and not forbidden[id])
  local rest, depth = tail:gsub("%.([%w_-]+)", function(key)
    assert(not forbidden[key])
    return ""
  end)
  assert(rest == "" and depth <= 63)
end

local function expression(v, scope)
  assert(v ~= nil)
  if type(v) == "string" and v:sub(1,1) == "$" then
    reference(v, scope)
  elseif type(v) == "table" and not array(v) and next(v) then
    local key = next(v)
    assert(next(v,key) == nil)
    if key == "count" then
      reference(v.count, scope)
    else
      assert(key == "eq" and array(v.eq) and #v.eq == 2)
      expression(v.eq[1], scope)
      expression(v.eq[2], scope)
    end
  end
end

local function number(n, max, default)
  if n == nil or n == 0 then return default end
  assert(type(n) == "number" and n % 1 == 0 and n >= 1 and n <= max)
  return n
end

local fields = {
  call = { step=true, arg=true, onError=true },
  set = { id=true, value=true },
  ["if"] = { test=true, ["then"]=true, ["else"]=true },
  switch = { value=true, cases=true, default=true },
  fork = { strategy=true, branches=true },
  each = { id=true, items=true, ["do"]=true, yield=true, concurrency=true },
}

local function mapping(body)
  if type(body) == "string" then return { [""] = body } end
  if type(body) == "table" and not getmetatable(body) and next(body) then return body end
end

local function sequential(steps)
  local list = {}
  for i,s in ipairs(steps) do list[i] = { op="call", step=s.id } end
  return setmetatable(list, json.array_mt)
end

local function validate(plan, calls)
  local steps, nodes = {}, 0
  for i,s in ipairs(plan.steps) do
    assert(identifier(s.id))
    assert(s.optional == nil or type(s.optional) == "boolean")
    assert(s.fallback == nil or s.optional)
    number(s.maxAttempts,3,1)
    number(s.timeoutMs,3000,3000)
    number(s.delayMs,1000,100)
    steps[s.id] = { step=s, capture=calls[i].capture }
  end

  local function block(list, scope, depth)
    assert(array(list) and #list > 0 and depth <= 5)
    local minimum = 0
    for _,n in ipairs(list) do
      nodes = nodes + 1
      assert(nodes <= 50 and type(n) == "table" and fields[n.op])
      for k in pairs(n) do assert(k == "op" or fields[n.op][k]) end
      local op = n.op
      local function child(branch)
        local vars = copy(scope)
        local cost = block(branch, vars, depth+1)
        return vars, cost
      end
      if op == "if" or op == "switch" then
        local paths = {}
        if op == "if" then
          expression(n.test, scope)
          assert(n["then"] and n["else"])
          paths = { n["then"], n["else"] }
        else
          expression(n.value, scope)
          assert(type(n.cases) == "table" and not array(n.cases) and next(n.cases) and n.default)
          paths[1] = n.default
          for _,branch in pairs(n.cases) do paths[#paths+1] = branch end
        end
        local seen, least = {}, math.huge
        for _,path in ipairs(paths) do
          local vars, cost = child(path)
          least = math.min(least, cost)
          for k,v in pairs(vars) do
            if scope[k] == nil then seen[k] = (seen[k] or 0) + (v and 1 or 0) end
          end
        end
        for k,count in pairs(seen) do scope[k] = count == #paths end
        minimum = minimum + least
      elseif op == "fork" then
        assert(n.strategy == "all" and array(n.branches) and #n.branches >= 2 and #n.branches <= 10)
        local merged = {}
        for _,branch in ipairs(n.branches) do
          local vars, cost = child(branch)
          minimum = minimum + cost
          for k,v in pairs(vars) do
            if scope[k] == nil then
              assert(merged[k] == nil)
              merged[k] = v
            end
          end
        end
        for k,v in pairs(merged) do scope[k] = v end
      else
        local id = n.id or n.step
        assert(identifier(id) and scope[id] == nil)
        if op == "call" then
          local def = assert(steps[id])
          minimum = minimum + 1
          if n.arg ~= nil then
            assert(def.capture)
            expression(n.arg, scope)
          end
          if n.onError ~= nil then
            assert(not def.step.optional)
            local recovered = child(n.onError)
            assert(recovered[id])
          end
        elseif op == "each" then
          reference(n.items, scope)
          number(n.concurrency,10,1)
          local vars = copy(scope)
          vars.item, vars.index = true, true
          block(n["do"], vars, depth+1)
          expression(n.yield, vars)
        else
          expression(n.value, scope)
        end
        scope[id] = true
      end
    end
    assert(minimum <= 30)
    return minimum
  end

  local function check(list)
    local scope, count = {}, 0
    block(list, scope, 1)
    for _,ref in pairs(assert(mapping(plan.response.body))) do
      count = count + 1
      assert(count <= 30)
      reference(ref, scope)
    end
  end
  assert(plan.program ~= false)
  check(plan.program or sequential(plan.steps))
  if plan.onError ~= nil then check(plan.onError) end
end

return { validate=validate, mapping=mapping, sequential=sequential, copy=copy, array=array, number=number }
