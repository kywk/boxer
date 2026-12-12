-- Run in the standalone resty process against the isolated Kong mock.
local runtime = require "kong.plugins.boxer.runtime"
local policy = require "kong.plugins.boxer.policy"
local json = require "cjson"
local root = "http://127.0.0.1:8000"
local env = { BOXER_GATEWAY_URL="https://gateway", BOXER_DIRECT_ROOTS="https://one, " .. root .. "/",
              BOXER_TEST_PAIR="test:fixture", BOXER_TEST_KEY="initial" }
local getenv = os.getenv
os.getenv = function(k) return env[k] or getenv(k) end
local profiles = {}
local plan = { steps={}, response={ body="$_4.data.ok" } }
for i, kind in ipairs({"none","pass-through","api-key","basic"}) do
  local id = "_" .. i
  local p = { id=id, name=id, root=root, type=kind }
  if i == 3 then p.secretRef="BOXER_TEST_KEY"; p.header="X-Test-Key" end
  if i == 4 then p.secretRef="BOXER_TEST_PAIR" end
  profiles[i] = p
  plan.steps[i] = { id=id, method="GET", url=root .. "/d3/" .. i, credentialRef=id }
end
env.BOXER_CREDENTIAL_PROFILES = json.encode(profiles)
_G.kong = { request={
  get_method=function() return "GET" end,
  get_headers=function() return {authorization="caller",cookie="ignored"} end,
} }
assert(runtime.validate(plan))
assert(runtime.execute(plan) == "false")
env.BOXER_TEST_KEY = "rotated"
assert(policy.prepare(plan.steps,true)[3].headers["X-Test-Key"] == "rotated")
env.BOXER_TEST_KEY = ""
local _,status,code = runtime.execute(plan)
assert(status == 500 and code == "BOXER_INVALID_CONFIG")
assert(not policy.unique([[{"type":"none","\u0074ype":"basic"}]]))
profiles[1].root = "https://gateway"
env.BOXER_CREDENTIAL_PROFILES = json.encode(profiles)
assert(not runtime.validate(plan))
profiles[1].root = root
for _, kind in ipairs({"oauth2","mtls","unknown"}) do
  profiles[1].type = kind
  env.BOXER_CREDENTIAL_PROFILES = json.encode(profiles)
  assert(not runtime.validate(plan))
end
plan.steps = {{ id="_4", method="GET", url=root .. "/v_2/orders-1/{id}" }}
assert(runtime.validate(plan))
for _, suffix in ipairs({"","/","//x","/..","/%2F","/a.b","/{id}/{id}","/{id}x","/x#y","/x?y","@one/a",".evil/a"}) do
  plan.steps[1].url = root .. suffix
  assert(not runtime.validate(plan), suffix)
end
for i=1,31 do plan.steps[i] = { id="_"..i, method="GET", url=root.."/x" } end
assert(not runtime.validate(plan))
plan.steps[31] = nil
assert(runtime.validate(plan))
plan.steps[30].id = "_4"
assert(not runtime.validate(plan))
print("PASS D3 Direct, mapping, four profiles, rotation, invalid targets and bindings")
