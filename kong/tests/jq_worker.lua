-- Standalone LuaJIT unit test. No Gateway or native worker required.
local worker = "/opt/boxer/workers/0.1.0-dev/boxer-jq-worker"
local path,writable = worker,false
os.getenv = function(key) assert(key=="BOXER_JQ_WORKER"); return path end
package.loaded.ffi = {
  os="Linux", cdef=function() end, new=function() return {} end,
  string=function(buf) return buf.path end, errno=function() return 13 end,
  C={
    realpath=function(file,buf) buf.path=file; return buf end,
    faccessat=function(_,file,mode)
      if mode==1 or file==writable then return 0 end
      return -1
    end,
  },
}
package.loaded["cjson.safe"] = {new=function()
  return {decode_invalid_numbers=function() end,decode_max_depth=function() end,
          decode=function(row) return tonumber(row) end}
end}
local clock,spawns,kills,waits = 0,0,0,0
ngx = {update_time=function() end, now=function() return clock end}
local output,code,block = "1\n",0,false
local argv,data
local proc = {}
function proc:set_timeouts(ms) assert(not ms or ms>0 and ms<=1000) end
function proc:write(bytes) data=bytes; return #bytes end
function proc:shutdown(dir) return dir=="stdin" end
function proc:stdout_read_any()
  if block then coroutine.yield(); return nil,"timeout" end
  if self.sent or output=="" then return nil,"closed" end
  self.sent=true
  return output
end
function proc:kill(sig) assert(sig==9); kills=kills+1 end
function proc:wait()
  waits=waits+1
  if code=="late" then clock=clock+0.1; return true,"exit",0 end
  return code==0,"exit",code
end
package.loaded["ngx.pipe"] = {spawn=function(args,opts)
  assert(table.concat(opts.environ)=="LANG=C")
  spawns,argv=spawns+1,args
  return setmetatable({},{__index=proc})
end}
local jq = require "kong.plugins.boxer.jq_single"
local function run(mode) return jq.execute('"台"',"null",mode or "single",clock+2) end
assert(run()=="1" and data=='"台"null')
assert(table.concat(argv," ")==worker.." --protocol 1 --mode single --program-bytes 5")
output=""
local phase = "init"
ngx.get_phase = function() return phase end
package.loaded["kong.db.schema.typedefs"] = {}
package.loaded["kong.plugins.boxer.aggregate"] = {validate=function(plan) return plan end}
local schema = require "kong.plugins.boxer.schema"
local validate
for _,field in ipairs(schema.fields) do
  if field.config then validate = field.config.entity_checks[1].custom_entity_check.fn end
end
local plan = {targets={}, nodes={{type="branch",jq="."},{type="switch",jq="."}}}
local start = spawns
assert(validate(plan) and spawns==start)
phase="content"
assert(validate(plan) and spawns==start+1 and data=="." and argv[5]=="check")
code=2
local valid,why = validate(plan)
assert(valid==false and why=="boxer jq check failed: compile")
code=0
assert(run("array")=="[]" and not run("first"))
output="1\n2\n"
assert(run("array")=="[1,2]" and not run("single") and not run("first"))
for _,bad in ipairs({"1","1\n\n","bad\n",("1\n"):rep(65),("1"):rep(262143).."\n"}) do
  output=bad
  assert(not run("array"))
end
output,code="1\n",4
assert(select(2,run())=="evaluation")
code="late"
assert(select(2,jq.execute(".","null","single",clock+0.05))=="timeout")
code=0
local before=spawns
writable="/opt/boxer/workers"
assert(not run())
writable,path=false,""
assert(not run() and spawns==before)
path,block=worker,true
local threads={}
for i=1,4 do
  threads[i]=coroutine.create(run)
  assert(coroutine.resume(threads[i]))
end
assert(select(2,run())=="busy" and spawns==before+4)
for _,thread in ipairs(threads) do
  local ok,result,err=coroutine.resume(thread)
  assert(ok and not result and err=="timeout")
end
assert(kills==4 and waits==spawns)
block=false
assert(run()=="1")
path=nil
assert(run()=="1" and argv[1]=="/usr/bin/prlimit" and argv[7]:match("/worker.lua$") and argv[12]=="single")
output=""
assert(validate(plan) and argv[1]=="/usr/bin/prlimit" and argv[8]=="check")
print("jq worker unit checks passed")
