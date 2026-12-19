-- Only for a fresh, isolated DB-less test container.
local http = require "resty.http"
local json = require "cjson"
local id = "a04296b1-b548-4854-8550-30c3317c3f07"
local route = "d04296b1-b548-4854-8550-30c3317c3f07"
local config = {
  plan = [[{"planVersion":1,"flowId":"hello","revision":1,"steps":[],"response":{"status":200,"body":{"ok":true}}}]],
  plan_hash = "0358f6cd96e5bb81b91b5e7149102cd951634d119e7db1b8da909264f178bec3"
}
local second = "b04296b1-b548-4854-8550-30c3317c3f07"
local other = "e04296b1-b548-4854-8550-30c3317c3f07"
local plan = config.plan:gsub("hello", "second")
local digest = require("resty.sha256"):new()
digest:update(plan)
local config2 = {plan=plan,plan_hash=require("resty.string").to_hex(digest:final())}
local function request(path, opts, status)
  local res = assert(http.new():request_uri("http://127.0.0.1:" .. path, opts))
  print(path, " ", res.status, " ", res.headers["Content-Type"], " ", res.headers["Access-Control-Allow-Origin"] or "-")
  assert(res.status == status, res.body:sub(1,300))
  return res.body
end
request("8001/config", {method="POST", headers={["Content-Type"]="application/json"},
  body=json.encode({_format_version="3.0", routes={{id=route,paths={"/hello"},
    plugins={{id=id,name="boxer",config=config}}},
    {id=other,paths={"/second"},plugins={{id=second,name="boxer",config=config2}}}}})}, 201)
ngx.sleep(1)
local plugin = json.decode(request("8001/default/plugins/"..id, {headers={Origin="http://127.0.0.1:8002"}}, 200))
assert(plugin.id == id and plugin.name == "boxer" and plugin.route.id == route)
assert(plugin.config.plan == config.plan and plugin.config.plan_hash == config.plan_hash)
print("Boxer readback OK ",plugin.updated_at)
local p2 = json.decode(request("8001/default/plugins/"..second,nil,200))
assert(p2.id == second and p2.route.id == other and p2.config.plan == config2.plan and p2.config.plan_hash == config2.plan_hash)
print("Second Boxer readback OK ", p2.updated_at)
local html = request("8002/default/plugins/boxer/" .. id, nil, 200)
local folder = assert(html:match('src="/(boxer%-manager%-%d+%-%d+)/host.js"'))
for _, path in ipairs({"host.js","protocol.js","editor/index.html?instanceId="..id,"editor/preview.js"}) do
  local body = request("8002/"..folder.."/"..path,nil,200)
  assert(body:find("Boxer") or body:find("boxer") or body:find("accepts"))
end
