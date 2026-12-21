-- Run in the Boxer OSS image with resty -I <workspace> and BOXER_AGGREGATE_SERVICES
-- set to {"mock":"http://127.0.0.1:9101"}. Keep the real isolated jq worker.
local json = require("cjson.safe").new()
json.decode_array_with_array_mt(true)
local hits, path = {}, "/test/paid"
local payload = {
  ["/paid"]='[{"id":1,"p":true}]',
  ["/free"]='[{"id":1,"p":false}]',
  ["/common"]='[{"id":1,"name":"A"},{"id":"1"}]',
}
package.loaded["kong.plugins.boxer.runtime"] = {
  fetch=function(_,req)
    local key = req.path
    hits[key]=(hits[key] or 0)+1
    return {status=200,body=assert(json.decode(payload[key]))}
  end,
}
local kong = {request={
  get_raw_path=function() return path end,
  get_method=function() return "GET" end,
  get_raw_body=function() return "" end,
}}
rawset(_G,"kong",kong)
local engine = require "kong.plugins.boxer.aggregate"
local function call(id)
  return {id=id,type="call",method="GET",service="mock",path="/"..id}
end
local choose = {id="tier",type="switch",inputs={tier="request.path.tier"},jq=".tier",
  cases={paid="paid.body"},["else"]="free.body"}
local condition = {id="choice",type="branch",inputs={tier="request.path.tier"},jq='.tier != "skip"',
  ["then"]="tier",["else"]="common.body"}
local join = {id="combined",type="merge",mode="byKey",key="id",branches={"choice","common.body"}}
local result = {id="result",type="merge",mode="named",inputs={rows="combined",code="common.status"}}
local conf = {mode="aggregate",path="/test/{tier}",services=json.decode(os.getenv("BOXER_AGGREGATE_SERVICES")),
  nodes={call("paid"),call("free"),call("common"),choose,condition,join,result,
    {id="out",type="response",status=200,inputs={body="result"}}}}
local function run(tier)
  hits, path = {}, "/test/"..tier
  return engine.execute(assert(engine.validate(conf)))
end

for _,tier in ipairs({"paid","free","skip"}) do
  local output = assert(json.decode((run(tier))))
  assert(output.code==200 and #output.rows==2 and output.rows[1].name=="A")
  assert(output.rows[2].id=="1" and hits["/common"]==1)
  if tier=="skip" then assert(output.rows[1].p==nil)
  else assert(output.rows[1].p==(tier=="paid")) end
  for _,id in ipairs({"paid","free"}) do
    assert((hits["/"..id] or 0)==(tier==id and 1 or 0))
  end
end
join.mode,join.key="array",nil
assert(#json.decode((run("paid"))).rows==3)
join.mode,join.branches="object",{"choice","common"}
choose.cases.paid="paid"
assert(json.decode((run("paid"))).rows.status==200)
condition.jq="false"
condition["else"]="request.path.tier"
join.mode,join.inputs,join.branches="named",{name="choice"},nil
assert(json.decode((run("paid"))).rows.name=="paid" and not hits["/paid"])
condition["else"]="request.body"
assert(json.decode((run("paid"))).rows.name==json.null)
kong.request.get_header=function(k) if k=="Content-Type" then return "application/json" end end
kong.request.get_raw_body=function() return "false" end
assert(json.decode((run("paid"))).rows.name==false)
kong.request.get_raw_body=function() return '"'..string.rep("a",140000)..'"' end
join.inputs.extra="choice"
local _,tooBig,reason=run("paid")
assert(tooBig==502 and reason=="BOXER_MAPPING")
join.inputs.extra=nil
kong.request.get_raw_body=function() return "" end
condition.jq="1"
local _,status,code=run("paid")
assert(status==502 and code=="BOXER_MAPPING")
choose.cases.paid="result"
assert(not engine.validate(conf)) -- cycle in an unselected path
choose.cases.paid="unknown"
assert(not engine.validate(conf))
-- A node skipped before the native proxy may still be required afterwards.
choose.cases.paid="paid.body"
condition.jq="false"
condition["else"]="common.body"
conf.mode,conf.upstream,conf.method="proxy","mock","GET"
conf.nodes[#conf.nodes+1]={id="forward",type="service_request",inputs={body="choice"}}
result.inputs.later="tier"
local sent
kong.ctx={plugin={}}
kong.router={
  get_route=function() return {} end,
  get_service=function() return {name="mock",host="127.0.0.1",protocol="http",port=9101} end,
}
kong.service={
  request={set_raw_body=function(raw) sent=raw end,set_header=function() end,clear_header=function() end},
  response={get_status=function() return 204 end},
}
run("paid")
assert(sent and not hits["/paid"] and hits["/common"]==1)
local pending=assert(kong.ctx.plugin.proxy)
local output=json.decode((engine.execute(pending.plan,pending)))
assert(output.later[1].p and hits["/paid"]==1 and hits["/common"]==1)
choose["else"]="service_response.body"
assert(not engine.validate(conf))
print("PASS nested branch/switch, lazy calls, shared dependencies, merge modes, validation")
