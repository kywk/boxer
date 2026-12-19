local pipe = require "ngx.pipe"
local worker = assert(debug.getinfo(1,"S").source:match("^@(.*/)")) .. "worker.lua"
local H = { VERSION = "0.1.0", PRIORITY = 1000 }
local active = 0

local function execute(program, body, opts)
  -- libjq JV_PRINT_PRETTY + SPACE1 (two spaces), ASCII, SORTED
  local flags = (opts.compact_output and 0 or 513)
              + (opts.ascii_output and 2 or 0) + (opts.sort_keys and 8 or 0)
  local proc = pipe.spawn({
    "/usr/bin/prlimit", "--as=134217728", "--cpu=1", "--core=0", "--",
    "/usr/local/bin/luajit", worker, tostring(#program), tostring(flags),
    (opts.raw_output or opts.join_output) and "1" or "0", opts.join_output and "1" or "0",
  }, { environ = {"LANG=C"} })
  if not proc then return end
  proc:set_timeouts(500, 1200, 100, 200)
  local written = proc:write(program .. body)
  proc:shutdown("stdin")
  local result
  if written then result = proc:stdout_read_all() end
  if not result then proc:kill(9) end
  local ok, reason, code = proc:wait()
  if ok and reason == "exit" and code == 0 then return result end
  if reason == "exit" and code == 3 then return nil, 400 end
end

local function matches(values, actual)
  if type(values) ~= "table" then return false end
  for _, value in ipairs(values) do
    if value == actual then return true end
  end
  return false
end

local function transform(conf, side, source)
  local program = conf[side.."_jq_program"]
  if type(program) ~= "string" then return end
  local media = (source.get_header("Content-Type") or ""):match("^%s*([^;%s]+)")
  if not media or not matches(conf[side.."_if_media_type"], media:lower()) then return end
  local encoding = source.get_header("Content-Encoding")
  if encoding and encoding:lower() ~= "identity" then return nil, 415 end
  local body, err = source.get_raw_body()
  if err then return nil, 413 end
  if not body or body == "" then return end
  if #body > 262144 then return nil, 413 end
  if active >= 4 then return nil, 503 end
  active = active + 1
  local ok, output, status = pcall(execute, program, body, conf[side.."_jq_program_options"])
  active = active - 1
  if not ok or not output then return nil, status or 500 end
  return output
end

local function clear(target)
  for _, name in ipairs({"Content-Length","Content-MD5","Digest","ETag"}) do
    target.clear_header(name)
  end
end

function H:access(conf)
  local body, status = transform(conf, "request", kong.request)
  if status then return kong.response.exit(status, {message="jq request failed"}) end
  if body then
    clear(kong.service.request)
    kong.service.request.set_raw_body(body)
  end
end

function H:response(conf)
  if kong.response.get_source() ~= "service" or kong.request.get_method() == "HEAD" then return end
  local status = kong.service.response.get_status()
  if status == 204 or status == 304 or not matches(conf.response_if_status_code,status) then return end
  local body, err = transform(conf, "response", kong.service.response)
  if not err and not body then return end
  clear(kong.response)
  if err then
    kong.response.clear_header("Content-Encoding")
    return kong.response.exit(502, {message="jq response failed"})
  end
  return kong.response.exit(status, body)
end
return H
