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

local function run(program, body, deadline, mode)
  local proc = require("ngx.pipe").spawn({
    "/usr/bin/prlimit", "--as=134217728", "--cpu=1", "--core=0", "--",
    "/usr/local/bin/luajit", worker, tostring(#program), "0", "0", "0", mode,
  }, { environ = {"LANG=C"} })
  if not proc then return end
  local function remaining()
    return math.max(1, math.ceil((deadline-ngx.now())*1000))
  end
  local data = program .. body
  proc:set_timeouts(math.min(500,remaining()),1200,100,200)
  local written = proc:write(data)
  proc:shutdown("stdin")
  local result
  if written == #data and ngx.now() < deadline then
    proc:set_timeouts(100,math.min(1200,remaining()),100,200)
    result = proc:stdout_read_all()
  end
  if not result then proc:kill(9) end
  local ok, reason, code = proc:wait()
  if ok and reason == "exit" and code == 0 then return result end
end

local function execute(program, body, mode, deadline)
  if active >= 4 or not body or #body > 262144 or not safe(program) then return end
  active = active + 1
  local ok, output = pcall(run, program, body, deadline, mode)
  active = active - 1
  if not ok or not output then return end
  -- Compact JSON contains no literal LF. Worker emits one LF per value.
  if mode == "array" then return "[" .. output:sub(1,-2):gsub("\n",",") .. "]" end
  if mode == "first" then return output:match("^([^\n]+)\n") end
  return output:match("^([^\n]+)\n$")
end
return { safe=safe, execute=execute }
