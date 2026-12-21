-- Conservative even inside literals. Reject escapes (including interpolation),
-- comments, variables and module/builtin access before native compilation.
local forbidden = {}
for word in ("import include module modulemeta env input inputs input_filename input_line_number debug stderr halt halt_error def recurse repeat until while"):gmatch("%S+") do
  forbidden[word] = true
end

local function safe(program)
  if #program > 4096 or not program:find("%S") or program:find("[%z$#\\]") then
    return nil, "unsupported jq program"
  end
  for word in program:gmatch("[%a_][%w_]*") do
    if forbidden[word] then return nil, "restricted jq token" end
  end
  return true
end

local worker = assert(debug.getinfo(1,"S").source:match("^@(.*/)")) .. "worker.lua"
local active = 0
local limit = 262144
local errors = { [2]="compile", [3]="input", [4]="evaluation", [5]="limit" }
local json = require("cjson.safe").new()
json.decode_invalid_numbers(false)
json.decode_max_depth(64)

local ffi = require "ffi"
ffi.cdef[[
  char *realpath(const char *path, char *resolved);
  int faccessat(int dirfd, const char *path, int mode, int flags);
]]

-- Protocol 1 ships a static executable. Reject aliases and writable ancestors
-- as well as writable binaries. Check the effective Gateway identity on Linux.
local function approved(path)
  if ffi.os ~= "Linux" or not path:match("^/opt/boxer/workers/[%w][%w._+-]*/boxer%-jq%-worker$") then
    return false
  end
  local resolved = ffi.new("char[4096]")
  if ffi.C.realpath(path,resolved) == nil or ffi.string(resolved) ~= path then return false end
  local function access(file,mode)
    return ffi.C.faccessat(-100,file,mode,512) -- AT_FDCWD, AT_EACCESS
  end
  if access(path,1) ~= 0 then return false end
  while path do
    if access(path,2) == 0 then return false end
    local err = ffi.errno()
    if err ~= 13 and err ~= 30 then return false end -- EACCES, EROFS
    path = path:match("^(.+)/[^/]+$")
  end
  return true
end

local function now()
  ngx.update_time()
  return ngx.now()
end

local function exchange(proc,data,deadline)
  local function ready()
    local ms = math.ceil((deadline-now())*1000)
    if ms <= 0 then return false end
    proc:set_timeouts(ms,ms,ms,ms)
    return true
  end
  if not ready() then return nil,"timeout" end
  local written,err = proc:write(data)
  if written ~= #data or not proc:shutdown("stdin") then
    return nil,err=="timeout" and "timeout" or "environment"
  end
  local chunks,size = {},0
  while true do
    if not ready() then return nil,"timeout" end
    local chunk,why = proc:stdout_read_any(8192)
    if not chunk then
      if why=="closed" then break end
      return nil,why=="timeout" and "timeout" or "environment"
    end
    if chunk=="" then return nil,"format" end
    size = size+#chunk
    if size>limit then return nil,"limit" end
    chunks[#chunks+1] = chunk
  end
  if not ready() then return nil,"timeout" end
  local ok,reason,code = proc:wait()
  if ok==nil then return nil,reason=="timeout" and "timeout" or "environment" end
  if now()>=deadline then return nil,"timeout",true end
  if not ok or reason~="exit" or code~=0 then
    return nil,reason=="exit" and errors[code] or "environment",true
  end
  return table.concat(chunks),nil,true
end

local function run(program,body,deadline,mode)
  local path = os.getenv("BOXER_JQ_WORKER")
  local argv
  if path then
    if not approved(path) then return nil,"path" end
    argv = {path,"--protocol","1","--mode",mode,"--program-bytes",tostring(#program)}
  else
    local input = mode=="check" and "check" or tostring(#program)
    argv = {
      "/usr/bin/prlimit", "--as=134217728", "--cpu=1", "--core=0", "--",
      "/usr/local/bin/luajit", worker, input, "0", "0", "0", mode,
    }
  end
  if now()>=deadline then return nil,"timeout" end
  local proc = require("ngx.pipe").spawn(argv,{environ={"LANG=C"}})
  if not proc then return nil,"environment" end
  local ok,output,err,reaped = pcall(exchange,proc,program..body,deadline)
  if not reaped then
    pcall(proc.kill,proc,9)
    proc:set_timeouts(nil,nil,nil,200)
    proc:wait()
  end
  if not ok then return nil,"environment" end
  return output,err
end

local function parse(output,mode)
  if mode=="check" then
    if output=="" then return true end
    return nil,"format"
  end
  if mode=="array" and #output+1>limit then return nil,"limit" end
  local rows,start = {},1
  while start<=#output do
    local stop = output:find("\n",start,true)
    if not stop then return nil,"format" end
    if #rows>=64 then return nil,"limit" end
    local row = output:sub(start,stop-1)
    if row:find("%c") or row:find("^%s") or row:find("%s$") or json.decode(row)==nil then
      return nil,"format"
    end
    rows[#rows+1],start = row,stop+1
  end
  if mode=="array" then return "["..table.concat(rows,",").."]" end
  if #rows==1 then return rows[1] end
  return nil,"format"
end

local function execute(program, body, mode, deadline)
  if active>=4 then return nil,"busy" end
  if not body or #body>limit or not safe(program) then return nil,"input" end
  deadline = math.min(deadline,now()+1)
  active = active+1
  local ok,output,err = pcall(run,program,body,deadline,mode)
  active = active-1
  if not ok then return nil,"environment" end
  if not output then return nil,err end
  local result,category = parse(output,mode)
  if now()>=deadline then return nil,"timeout" end
  return result,category
end
-- Only configuration validation calls this. Never spawn during init or
-- recompile the whole graph on the request execution path.
local function check(nodes)
  local phase = ngx.get_phase()
  if phase ~= "content" and phase ~= "timer" then return nil, "unsupported phase" end
  local seen, deadline = {}, now()+1
  for _,node in ipairs(nodes) do
    local program = node.jq
    if program and not seen[program] then
      local ok, err = execute(program, "", "check", deadline)
      if not ok then return nil, "boxer jq check failed: " .. err end
      seen[program] = true
    end
  end
  return true
end

return { safe=safe, execute=execute, check=check }
