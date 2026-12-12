-- Real OpenResty threads, deterministic HTTP outcomes and dispatch counters.
local json = require("cjson").new()
json.decode_array_with_array_mt(true)
local root = "http://127.0.0.1:8000"
local sent, active, peak = 0,0,0
local client = {
  connect=function() return true end, close=function() end, set_timeout=function() end,
  request=function(_,req)
    sent,active = sent+1,active+1
    peak = math.max(peak,active)
    ngx.sleep(req.path == "/1" and 0.02 or 0.002)
    active = active-1
    local status = ({ ["/fail"]=503, ["/bad"]=400, ["/empty"]=204 })[req.path] or 200
    local body = json.encode(req.path)
    if req.path == "/large" then body = string.rep("x",2000001) end
    return { status=status, body_reader=function()
      local chunk = body
      body = nil
      return chunk
    end }
  end,
}
package.loaded["resty.http"] = { new=function() return client end }
_G.kong = { request={ get_method=function() return "GET" end, get_headers=function() return {} end } }
local runtime = require "kong.plugins.boxer.runtime"
local function decode(s) return assert(json.decode(s)) end
local step = { id="x", method="GET", url=root.."/fail", maxAttempts=3, delayMs=1 }
local p = { steps={step}, response={body="$x"} }
local function execute(expected, count)
  assert(runtime.validate(p))
  sent,peak = 0,0
  local body, status, code = runtime.execute(p)
  assert((body or status) == expected, tostring(body or code))
  assert(sent == count, sent)
end

execute(502,3)
step.url = root.."/bad"
execute(502,1)
step.optional = true
execute("null",1)
step.fallback = decode("[]")
execute("[]",1)
step.url = root.."/large"
execute(500,1)
step.optional,step.fallback = nil,nil
step.url,step.maxAttempts,step.delayMs,step.timeoutMs = root.."/fail",0,0,0
p.program = decode('[{"op":"call","step":"x","onError":[{"op":"set","id":"x","value":false}]}]')
execute("false",1)
p.program[1].onError = decode('[{"op":"call","step":"x"}]')
p.onError = decode('[{"op":"call","step":"x"}]')
execute(502,3)
p.onError = decode('[{"op":"set","id":"x","value":42}]')
execute("42",2)

step.url = root.."/{id}"
p.response.body = "$out"
p.onError = decode('[{"op":"set","id":"out","value":false}]')
p.program = decode([=[
 [{"op":"set","id":"xs","value":[]},
  {"op":"each","id":"out","items":"$xs","concurrency":10,
   "do":[{"op":"call","step":"x","arg":"$item"}],"yield":"$x"}]
]=])
execute("[]",0)
local xs,expected = p.program[1].value,{}
for i=1,20 do xs[i]=tostring(i); expected[i]="/"..i end
execute(json.encode(expected),20)
assert(peak == 10,peak)
xs[21]="21"
execute(500,0)
xs[21]=nil
p.program[3] = decode(json.encode(p.program[2]))
p.program[3].id = "more"
execute(500,30)
p.program[3] = nil
p.program[2]["do"] = decode([=[
 [{"op":"fork","strategy":"all","branches":[
   [{"op":"call","step":"x","arg":"$item"}],
   [{"op":"set","id":"idx","value":"$index"}]]}]
]=])
p.program[2].yield = "$idx"
for i=1,20 do expected[i]=i-1 end
execute(json.encode(expected),20)
assert(peak <= 10)
print("PASS D4 retries, fallback, error handlers, size, 0/20/21 items, ordering, nested workers and 30 calls")

p.response.body, p.onError = "$x",nil
local call = decode('[{"op":"call","step":"x","arg":"1"}]')
for k,v in pairs({ optional=1, fallback=false, delayMs=1001, timeoutMs=-1, maxAttempts=4, method="POST" }) do
  p.program = call
  local old = step[k]
  step[k] = v
  assert(not runtime.validate(p),k)
  step[k] = old
end
for _,raw in ipairs({
  '[]','{}','[{"op":"call","step":"x","lua":"return true"}]',
  '[{"op":"call","step":"x","onError":[{"op":"set","id":"y","value":0}]}]',
  '[{"op":"set","id":"x","value":{"eval":"x"}}]',
  '[{"op":"set","id":"x","value":"$x"}]',
  '[{"op":"set","id":"x","value":1},{"op":"set","id":"y","value":"$x.__proto__"}]',
  '[{"op":"set","id":"x","value":1},{"op":"set","id":"x","value":2}]',
  '[{"op":"if","test":true,"then":[{"op":"set","id":"x","value":1}],"else":[{"op":"set","id":"y","value":2}]}]',
  '[{"op":"fork","strategy":"all","branches":[[{"op":"call","step":"x"}],[{"op":"call","step":"x"}]]}]',
  '[{"op":"fork","strategy":"all","branches":[[{"op":"call","step":"x"}],[{"op":"set","id":"y","value":"$x"}]]}]',
}) do
  p.program = decode(raw)
  assert(not runtime.validate(p),raw)
end
p.program = call
for i=2,51 do p.program[i] = {op="set",id="v"..i,value=i} end
assert(not runtime.validate(p))
p.program[51] = nil
assert(runtime.validate(p))
p.program = decode('[{"op":"set","id":"x","value":1}]')
for i=1,5 do
  p.program = setmetatable({{op="if", test=true, ["then"]=p.program,
    ["else"]=decode('[{"op":"set","id":"x","value":2}]')}},json.array_mt)
end
assert(not runtime.validate(p))
print("PASS D4 invalid fields, scope, expression, node and depth limits")
