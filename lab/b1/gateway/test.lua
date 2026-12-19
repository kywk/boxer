local json = require "cjson"
local function req(port,path,data)
  local r = assert(require("resty.http").new():request_uri("http://127.0.0.1:"..port..path,{
    method=data and "POST" or "GET", body=data,headers={["Content-Type"]="application/json"}
  }))
  return r.status,r.body
end
local function admin(path,data)
  local status,body=req(8001,path,data and json.encode(data))
  print(path," ",status," ",status==201 and "" or body:sub(1,900))
  return status,body
end
local call={id="customer",type="call",service="customer-api"}
local filter={id="compose",type="jq",jq=".customer",inputs={customer="customer.body"}}
local plugin={name="b1",config={nodes={call,filter}}}
local route={name="probe",paths={"~/(aggregate|pre|post|text|large|fail|delegate)$"},strip_path=false,plugins={plugin}}
local config={_format_version="3.0",services={{name="origin",url="http://127.0.0.1:9108",retries=0,
  routes={route,{name="other",paths={"/other"},strip_path=false}}}}}
assert(admin("/config",config)==201)
local code,readback=admin("/routes/probe/plugins")
assert(code==200 and json.decode(readback).data[1].config.nodes[2].inputs.customer=="customer.body")
for _,node in ipairs({{id="a",type="bad"},{id="a",type="call"},{id="a",type="jq",service="x",jq="."},{type="jq",jq="."}}) do
  plugin.config.nodes={node}
  print("invalid ",json.encode(node))
  assert(admin("/config",config)==400)
end
plugin.config.nodes={call,filter}
local function counts() return select(2,req(9108,"/counts")) end
local function probe(path,expected,total,content)
  local before=counts()
  local status,body=req(8000,"/"..path,'{"trace":[]}')
  print(path," ",status," ",body:sub(1,100)," ",before," -> ",counts())
  assert(status==expected and counts()==total and body:find(content,1,true),path)
end
probe("aggregate",200,"0/1",'"extra":true')
probe("pre",200,"1/1",'"pre":true')
probe("post",200,"2/2",'{"origin":{"trace":[]},"extra":true}')
probe("text",502,"3/2",'"blocked":true')
probe("large",502,"4/2",'"blocked":true')
probe("fail",503,"5/2","{}")
probe("other",200,"6/2",'{"trace":[]}')
local _,schema=req(8001,"/schemas/plugins/jq")
for _,field in ipairs(json.decode(schema).fields) do
  if field.config then print("jq schema ", json.encode(field.config.fields)) end
end
route.plugins[2]={name="jq",config={request_jq_program='.trace += ["req"]',response_jq_program='.trace += ["res"]'}}
if admin("/config",config)==201 then probe("delegate",200,"7/2",'["req","res"]') end
