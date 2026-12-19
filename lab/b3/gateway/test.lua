local json = require "cjson"
local http = require "resty.http"
local config = json.decode(io.open("/tmp/config.json"):read("*a"))
local conf = config.services[1].routes[1].plugins[1].config
local nodes = conf.nodes
local function apply(status)
  local r = assert(http.new():request_uri("http://127.0.0.1:8001/config", {
    method="POST", headers={["Content-Type"]="application/json"}, body=json.encode(config)
  }))
  assert(r.status==status, r.body)
end
local function reject(t,key,value,label)
  local old = t[key]
  t[key] = value
  apply(400)
  t[key] = old
  print("PASS rejected ",label or (key.."="..value))
end
reject(conf,"upstream","unknown")
reject(conf,"maxCalls",2)
reject(conf,"maxConcurrent",11)
reject(nodes[7].inputs,"payload","service_response.body")
reject(nodes[3].inputs,"sku","missing")
reject(nodes[5].inputs,"reply","price.body")
reject(nodes[3],"id","tax")
reject(nodes[3],"method","POST")
reject(nodes[7],"jq","input")
reject(nodes[3].retry,"maxAttempts",4)
reject(nodes[3].retry,"backoffMs",-1)
reject(nodes[7],"after",{"product"},"before proxy depends on product via after")
-- Keep the same unused GET for the positive case at the exact three-call budget.
local unused = {id="unused",type="call",service="catalog",method="GET",
  path="/tax/{region}",inputs={region="request.path.region"}}
table.insert(nodes,unused)
reject(unused.inputs,"region","unused.body","unused GET cycle")

local function counts()
  return json.decode(assert(http.new():request_uri("http://127.0.0.1:9102/counts")).body)
end
assert(counts().hits==0,"traffic during configuration rejection")
local function submit(status,code,attempts)
  local before = counts()
  apply(201)
  ngx.sleep(0.5)
  local r = assert(http.new():request_uri("http://127.0.0.1:8000/orders/TW?native=1",{
    method="POST",body='{ "item":"book", "extra":false }',
    headers={["Content-Type"]="application/json",Authorization="secret",Cookie="secret",["X-API-Key"]="secret"}
  }))
  assert(r.status==status,r.status.." "..r.body)
  local after = counts()
  local blocked = code=="BOXER_MAPPING" or code=="BOXER_INVALID_CONFIG"
  local orders = blocked and 0 or 1
  local gets = blocked and 0 or (attempts and 1 or 2)
  attempts = attempts or 0
  assert(after.hits-before.hits==orders+gets+attempts
    and after.orders-before.orders==orders and after.gets-before.gets==gets
    and after.attempts-before.attempts==attempts,json.encode(after))
  if code then
    assert(json.decode(r.body).code==code,r.body)
    if blocked then print("PASS ",code," upstream hits=0") end
    return
  end
  local body=json.decode(r.body)
  assert(body.sku=="B7" and body.total==105 and body.status==200)
  print("PASS POST ",status," ",r.body)
end
local program = nodes[7].jq
nodes[7].jq = "1,2"
submit(502,"BOXER_MAPPING")
nodes[7].jq = program
submit(201)
assert(counts().peak==1)
print("PASS serial maxCalls=3 unused GET skipped")
table.remove(nodes)
table.remove(nodes,7)
table.remove(nodes,6)
nodes[1].status=0
submit(201)
nodes[1].status=202
conf.maxConcurrent=2
submit(202)
assert(counts().peak==2)
print("PASS parallel peak=2")
local price = nodes[3]
local function scenario(name,budget,attempts,status,code)
  price.path = "/"..name.."/{sku}"
  conf.maxCalls = budget
  submit(status,code,attempts)
  print("PASS ",name," maxCalls=",budget," POST=1 tax=1 price=",attempts," ",code or status)
end
scenario("recover",4,2,202)
scenario("limited",3,1,500,"BOXER_LIMIT_EXCEEDED")
scenario("deadline",4,1,502,"BOXER_UPSTREAM")
scenario("permanent",4,1,502,"BOXER_UPSTREAM")
price.retry = {maxAttempts=3,backoffMs=10,exponential=true}
scenario("always",5,3,502,"BOXER_UPSTREAM")
price.retry = nil
scenario("default",4,1,502,"BOXER_UPSTREAM")
price.path,conf.maxCalls = "/prices/{sku}",3
local service = config.services[1]
local route = service.routes[1]
service.url = conf.services.catalog
submit(500,"BOXER_INVALID_CONFIG")
service.url = conf.services.orders
route.methods = {"GET","POST"}
submit(500,"BOXER_INVALID_CONFIG")
service.plugins, route.plugins = route.plugins, nil
route.paths = {"/"}
apply(201)
ngx.sleep(0.5)
for _,path in ipairs({"/other","/orders/TW"}) do
  local r = assert(http.new():request_uri("http://127.0.0.1:8000"..path,{
    method=path=="/other" and "POST" or "GET"
  }))
  assert(r.status==200 and json.decode(r.body).pass,r.body)
  print("PASS service bypass ",path)
end
conf.timeoutMs=2999
submit(202)
service.plugins[1].config = {
  mode="aggregate",path="/other",services=conf.services,
  nodes={{id="result",type="response",status=200,inputs={body="request.body"}}}
}
apply(400)
print("PASS rejected service aggregate")
