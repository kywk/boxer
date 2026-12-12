local runtime = require "kong.plugins.boxer.runtime"
local json = require "cjson"
local checks = ngx.shared.checks
local root = "https://127.0.0.1:9443"
local wrong = "https://127.0.0.1:9444"
local function file(name)
  local f = assert(io.open("/tmp/"..name))
  local data = f:read("*a")
  f:close()
  return data
end
local random = require "resty.random"
local hex = require("resty.string").to_hex
local function nonce() return hex(random.bytes(20,true)) end
local oauth = {tokenURL=root.."/token", clientId="a:b", clientSecret=nonce().." +", scope="a b+c"}
checks:set("expected","Basic "..ngx.encode_base64("a%3Ab:"..oauth.clientSecret:sub(1,-3).."+%2B"))
checks:set("issued",nonce())
local pair = {certPEM=file("client.crt"),keyPEM=file("client.key")}
local profiles = {
  {id="cert",name="client",type="mtls",root=root,secretRef="PAIR"},
  {id="orders",name="reader",type="oauth2",root=root,secretRef="OAUTH"},
}
local env = {BOXER_DIRECT_ROOTS=root..","..wrong..",http://127.0.0.1",
             BOXER_CREDENTIAL_PROFILES=json.encode(profiles)}
os.getenv = function(k) return env[k] end
rawset(_G,"kong",{request={get_method=function() return "GET" end,
  get_headers=function() error("unexpected caller headers") end}})
local cert = {id="a",method="GET",url=root.."/cert",credentialRef="cert"}
local orders = {id="b",method="GET",url=root.."/orders",credentialRef="orders"}
local public = {id="c",method="GET",url=root.."/public"}
local plan = {steps={cert,orders,public},response={body="$c"}}
assert(runtime.validate(plan))
local function expect(status)
  local result,actual = runtime.execute(plan)
  assert(actual == status and (status or result == "true"),actual)
end
expect(500)
env.PAIR, env.OAUTH = json.encode(pair),json.encode(oauth)
expect(nil)
assert(checks:get("/cert")==1 and checks:get("/token")==1 and checks:get("/orders")==1)
plan.steps,plan.response.body = {orders},"$b"
for _,url in ipairs({"http://127.0.0.1/token",root.."/a#x",root.."@evil/token"}) do
  oauth.tokenURL=url
  env.OAUTH=json.encode(oauth)
  expect(500)
end
for _,url in ipairs({wrong.."/token",root.."/redirect",root.."/deny",root.."/token"}) do
  oauth.tokenURL=url
  env.OAUTH=json.encode(oauth)
  checks:set("issued",nonce().."\r\nx")
  expect(502)
end
assert(not checks:get("/unexpected") and checks:get("/orders")==1)
plan.steps,plan.response.body = {cert},"$a"
pair.keyPEM=file("wrong.key")
env.PAIR=json.encode(pair)
expect(502)
assert(checks:get("/cert")==1)
pair.keyPEM=file("client.key")
env.PAIR=json.encode(pair)
profiles[1].root,cert.url=wrong,wrong.."/cert"
env.BOXER_CREDENTIAL_PROFILES=json.encode(profiles)
expect(502)
assert(not checks:get("wrong"))
for _,step in ipairs({cert,orders}) do
  plan.steps,plan.response.body={step},"$"..step.id
  step.url="http://127.0.0.1/test"
  for _,p in ipairs(profiles) do p.root="http://127.0.0.1" end
  env.BOXER_CREDENTIAL_PROFILES=json.encode(profiles)
  assert(not runtime.validate(plan))
end
print("PASS D5 OAuth2, mTLS, identity isolation, hostname checks and rejection")
