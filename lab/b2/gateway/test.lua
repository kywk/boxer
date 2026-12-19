local json = require "cjson"
local http = require "resty.http"
local config = json.decode(io.open("/tmp/config.json"):read("*a"))
local origin = "http://127.0.0.1:9103"
local route = config.routes[1]
assert(route.methods[1]=="GET" and route.paths[1]=="~/customers/[^/]+/overview$")
assert(route.plugins[1].name=="boxer")
local conf = route.plugins[1].config
assert(conf.services["customer-api"] == "https://customer.example.invalid")
assert(conf.services["policy-api"] == "https://policy.example.invalid")
local bindings = json.decode(os.getenv("BOXER_AGGREGATE_SERVICES"))
local function apply(status)
  local r = assert(http.new():request_uri("http://127.0.0.1:8001/config", {
    method="POST", headers={["Content-Type"]="application/json"}, body=json.encode(config)
  }))
  assert(r.status == status, "expected "..status.." got "..r.status)
end
local function reject(t,k,v)
  local old = t[k]
  t[k] = v
  apply(400)
  t[k] = old
  print("PASS rejected ",k)
end
apply(400)
print("PASS rejected untrusted sandbox origins")
for name,url in pairs(bindings) do conf.services[name] = url end
apply(201)
print("PASS service-less route loaded")
config.services = {{name="origin", url=origin, retries=0, routes=config.routes}}
config.routes = nil
apply(201)
reject(conf,"plan","{}")
reject(conf.nodes[3],"jq","env")
reject(conf.nodes[1],"path","/other")
reject(conf.services,"customer-api","http://127.0.0.1:9103")
reject(conf.nodes[4].headers,"Set-Cookie","unexpected")
ngx.sleep(1)
local res = assert(http.new():request_uri("http://127.0.0.1:8000/customers/C001/overview",{
  headers={Authorization="Bearer fixture",Cookie="fixture=1",["X-API-Key"]="fixture"}
}))
assert(res.status == 200, "proxy "..res.status)
assert(res.headers["Content-Type"] == "application/json")
local body = json.decode(res.body)
assert(body.id=="C001" and body.name=="Alice" and #body.activePolicies==1 and body.activePolicies[1]=="P001")
local n=0
for _ in pairs(body) do n=n+1 end
assert(n==3)
local counts = assert(http.new():request_uri(origin.."/counts")).body
local c=json.decode(counts)
assert(c.customer==1 and c.policies==1 and c.origin==0 and c.first=="policies" and c.overlap)
print("GET /customers/C001/overview 200 application/json ",res.body)
print("PASS ",counts)
