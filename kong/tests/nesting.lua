-- Synthetic HMAC vector and real OpenResty scheduling with a recording transport.
local budget = require "kong.plugins.boxer.budget"
local json = require("cjson").new()
json.decode_array_with_array_mt(true)
local id = "12345678-1234-4234-8234-123456789abc"
local child = "12345678-1234-4234-8234-123456789def"
local key = string.rep("x",32)
local vector = "v1:"..id..":2:12:1800000000123:"..
               "a3ada128c5e65fe23653ab6d0ea5bf1db2659b10ed99cf98fa9d0019a769750f"
assert(budget.sign(key,id,2,1800000000123) == vector)
assert(budget.verify(vector,id,key,1800000000000).remaining == 12)
assert(not budget.verify(vector,id,key,1800000000123))
assert(not budget.verify(vector,id,key,1799999997000))
assert(not budget.verify(vector,child,key,1800000000000))
assert(not budget.verify(vector:gsub(":12:",":11:"),id,key,1800000000000))

local root = "http://127.0.0.1:8000"
local env = { BOXER_GATEWAY_URL=root, BOXER_DIRECT_ROOTS="https://direct" }
local reads = 0
os.getenv = function(name)
  if name == "BOXER_NESTING_KEY" then reads = reads+1 end
  return env[name]
end
local inbound, truncated
_G.kong = {request={
  get_method=function() return "GET" end,
  get_headers=function() return {["x-boxer-budget"]=inbound},truncated end,
}}
local sent, status, wait
local client = {
  connect=function() return true end, close=function() end, set_timeout=function() end,
  request=function(_,request)
    sent[#sent+1] = request.headers
    ngx.sleep(wait)
    return {status=status}
  end,
}
package.loaded["resty.http"] = {new=function() return client end}
local runtime = require "kong.plugins.boxer.runtime"
local step = {id="x",method="GET",url=root.."/child",nestedFlowId=child,timeoutMs=500}
local plan = {flowId=id,steps={step},response={body="$x"}}
local function expect(code,count,p)
  sent = {}
  local body, actual, reason = runtime.execute(p or plan)
  assert(actual == code,reason or body)
  assert(#sent == count,#sent)
end
assert(not runtime.validate(plan))
env.BOXER_NESTING_ENABLED = "1"
assert(runtime.validate(plan) and reads == 0)
expect(500,0)
env.BOXER_NESTING_KEY = key:sub(2)
expect(500,0)
env.BOXER_NESTING_KEY = key.."é"
expect(500,0)
env.BOXER_NESTING_KEY = key
step.url = "https://direct/x"
assert(not runtime.validate(plan))
env.BOXER_GATEWAY_URL,step.url = "http://gateway","http://gateway/x"
assert(not runtime.validate(plan))
env.BOXER_GATEWAY_URL,step.url = "https://gateway","https://gateway/x"
assert(runtime.validate(plan))
env.BOXER_GATEWAY_URL,step.url = root,root.."/child"
step.nestedFlowId = ""
assert(not runtime.validate(plan))
step.nestedFlowId = child
local static = {flowId=id,steps={},response={body="true"}}
local function now() ngx.update_time(); return math.floor(ngx.now()*1000) end
local function sign(depth,ms) return budget.sign(key,id,depth,ms) end
inbound = {sign(2,now()+500),sign(2,now()+500)}
expect(400,0,static)
inbound = "invalid"
expect(400,0,static)
inbound,truncated = nil,"truncated"
expect(400,0)
truncated = nil
status,wait = 204,0.002
local before = now()
expect(nil,1)
local function check(i,depth,deadline)
  local value = sent[i][budget.header]
  local ctx = assert(budget.verify(value,child,key,now()))
  assert(ctx.depth == depth and ctx.deadline*1000 <= deadline+0.01)
end
check(1,2,now()+500)
assert(now() >= before)
local expires = now()+300
inbound = sign(2,expires)
expect(nil,1)
check(1,3,expires)
inbound = sign(3,now()+500)
expect(500,0)
step.nestedFlowId = nil
expect(nil,1)
assert(next(sent[1]) == nil)
step.credentialRef = "test"
local profile = {id="test",name="test",root=root,type="api-key",secretRef="TEST",header="X-BOXER-budget"}
env.BOXER_CREDENTIAL_PROFILES = json.encode({profile})
assert(not runtime.validate(plan))
profile.header,profile.secretRef = nil,"BOXER_NESTING_KEY"
env.BOXER_CREDENTIAL_PROFILES = json.encode({profile})
assert(not runtime.validate(plan))
step.credentialRef,step.nestedFlowId = nil,child
inbound,status,step.maxAttempts,step.delayMs = nil,503,3,1
expect(500,2)
assert(sent[1] ~= sent[2])
status,step.maxAttempts,step.delayMs = 204,nil,nil
plan.program = json.decode([=[
 [{"op":"set","id":"xs","value":[1,2,3]},
  {"op":"each","id":"out","items":"$xs","concurrency":3,
   "do":[{"op":"call","step":"x"}],"yield":"$x"}]
]=])
plan.response.body = "$out"
assert(runtime.validate(plan))
expect(500,2)
inbound = sign(2,now()+500)
expect(500,2)
plan.program,plan.response.body = nil,"$x"
inbound,wait = sign(2,now()+40),0.2
expect(504,1)
env.BOXER_NESTING_ENABLED = nil
inbound = sign(2,now()+500)
expect(400,0,static)
print("PASS Q19 HMAC, policy, static ingress, depth, timeout, isolation, retry and parallel debits")
