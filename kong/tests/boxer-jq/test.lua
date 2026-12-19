local json = require "cjson"
local function request(port,path,data,media)
  return assert(require("resty.http").new():request_uri("http://127.0.0.1:"..port..path,{
    method=data and "POST" or "GET", body=data, headers={["Content-Type"]=media or "application/json"}
  }))
end

local routes = {}
local service = {name="echo",url="http://127.0.0.1:9108",retries=0,routes=routes}
local function load()
  return request(8001,"/config",json.encode({_format_version="3.0",services={service}}))
end
local function route(name,config)
  routes[#routes+1]={name=name,paths={"/"..name},plugins={{name="boxer-jq",config=config}}}
end
for _,program in ipairs({'include "x"; .','import "x" as x; .','$ENV','env','input','"\\(env)"','while(true;.)'}) do
  route("bad",{request_jq_program=program})
  assert(load().status==400,program)
  routes[1]=nil
end
route("pre",{request_jq_program='.trace += ["req"]'})
route("post",{response_jq_program='.trace += ["res"]'})
route("both",{request_jq_program=".[]",request_jq_program_options={join_output=true},
  request_if_media_type={"text/plain"},response_jq_program=".",
  response_if_status_code={201,404},response_if_media_type={"text/plain"},
  response_jq_program_options={sort_keys=true,ascii_output=true,compact_output=false}})
route("raw",{response_jq_program=".[]",response_jq_program_options={raw_output=true}})
route("zero",{request_jq_program="empty"})
route("identity",{request_jq_program="."})
route("syntax",{request_jq_program=".["})
route("limit",{request_jq_program="range(0;100)"})
route("math",{request_jq_program=". + 1"})
local file=assert(io.open("/tmp/dual.yaml"))
local plugin=assert(require("lyaml").load(file:read("*a")))
file:close()
routes[#routes+1]={name="dual",paths={"/dual"},plugins={plugin}}
route("cpu",{request_jq_program="range(0;1000000000) | select(. < 0)"})
local r=load()
assert(r.status==201,r.body)
local function hits() return tonumber(request(9108,"/hits").body) end
local function check(path,input,status,expected,media,blocked)
  local before=hits()
  local res=request(8000,"/"..path,input,media)
  print(path," ",res.status," ",json.encode(res.body):sub(1,120))
  assert(res.status==status and (not expected or res.body==expected),path)
  assert(hits()==before+(blocked and 0 or 1))
  if res.headers["Content-Length"] then assert(tonumber(res.headers["Content-Length"])==#res.body) end
end
local data='{"trace":[]}'
check("pre",data,200,'{"trace":["req"]}\n',"application/json; charset=utf-8")
check("pre",data,200,data,"text/plain")
check("post",data,200,'{"trace":["res"]}\n')
check("post?text=1",data,200,data)
check("post?status=201",data,201,data)
check("post?status=204",data,204,"")
check("post?status=404",data,404,data)
check("both",'["a","b"]',200,"ab","text/plain")
for _,status in ipairs({201,404}) do
  check("both?text=1&status="..status,'{"z":"台","a":1}',status,'{\n  "a": 1,\n  "z": "\\u53f0"\n}\n')
end
check("raw",'["台","b"]',200,"台\nb\n")
check("zero","{}",200,"")
check("identity","",200,"")
check("identity","null",200,"null\n")
check("dual?verify_request=1",data,200,'{"trace":["req","res"]}\n')
check("identity","9007199254740993",200,"9007199254740993\n")
check("math","9007199254740992",200,"9007199254740992\n")
check("identity","bad",400,nil,nil,true)
check("post","bad",502)
check("syntax","{}",500,nil,nil,true)
check("limit","{}",500,nil,nil,true)
local before=hits()
local done=false
local slow=ngx.thread.spawn(function()
  local response=request(8000,"/cpu","{}")
  done=true
  return response.status
end)
ngx.sleep(0.1)
check("identity","[]",200,"[]\n")
assert(not done,"worker blocked or slow probe ended too soon")
local ok,status=ngx.thread.wait(slow)
assert(ok and status==500 and hits()==before+1)
print("cpu 500, concurrent identity 200, no slow upstream hit")
print("PASS")
