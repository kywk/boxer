local json = require "cjson"
local http = require "resty.http"
local sha = require "resty.sha256"
local hex = require("resty.string").to_hex
local budget = require "kong.plugins.boxer.budget"
local root = os.getenv("BOXER_GATEWAY_URL")
local function uuid(i) return "12345678-1234-4234-8234-123456789ab"..i end
local routes = {}
for i=1,4 do
  local steps, body = json.empty_array, true
  if i < 4 then
    steps = {{id="child",method="GET",url=root.."/level"..(i+1),nestedFlowId=uuid(i+1)}}
    body = "$child"
  end
  local raw = json.encode({planVersion=1,flowId=uuid(i),revision=1,steps=steps,
                           response={status=200,body=body}})
  local digest = sha:new()
  assert(digest:update(raw))
  routes[i] = {paths={"/level"..i},plugins={{name="boxer",
               config={plan=raw,plan_hash=hex(digest:final())}}}}
end
local res = assert(http.new():request_uri("http://127.0.0.1:8001/config",{
  method="POST",headers={["Content-Type"]="application/json"},
  body=json.encode({_format_version="3.0",routes=routes}),
}))
assert(res.status == 201,res.status)
ngx.sleep(1)
local function probe(i,value,status)
  local r = assert(http.new():request_uri(root.."/level"..i,{headers={[budget.header]=value}}))
  assert(r.status == status,r.status.." "..r.body)
  if status == 200 then assert(r.body == "true") end
end
probe(2,nil,200)
probe(1,nil,502)
local signed = budget.sign(os.getenv("BOXER_NESTING_KEY"),uuid(4),2,math.floor(ngx.now()*1000)+2000)
probe(4,signed,200)
probe(3,signed,400)
probe(4,{signed,signed},400)
probe(4,"invalid",400)
print("PASS Q19 Kong three levels, fourth denied, signed static response, target and duplicate rejection")
