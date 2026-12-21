-- Loaded by resty in the same image that will run the packaged plugin.
local root, name, version = arg[1], arg[2], arg[3]
package.path = root .. "/?.lua;" .. root .. "/?/init.lua;" .. package.path

if name == "boxer" then
  local paths = package.path .. ";" .. (arg[4] or "")
  for line in io.lines(root .. "/SHA256SUMS") do
    local file = line:match("  %./(kong/plugins/boxer/.*%.lua)$")
    if file then
      local stem = file:sub(1, -5)
      local module = stem:gsub("/", ".")
      assert(not package.loaded[module] and not package.preload[module], "shadow: " .. module)
      for pattern in paths:gmatch("[^;]+") do
        local candidate = pattern:gsub("%?", stem)
        if candidate ~= root .. "/" .. file then
          local handle = io.open(candidate, "r")
          if handle then
            handle:close()
            error("shadow: " .. candidate)
          end
        end
      end
    end
  end
end

local handler = require("kong.plugins." .. name .. ".handler")
if name == "boxer" then
  assert(debug.getinfo(handler.access, "S").source == "@" .. root .. "/kong/plugins/boxer/handler.lua",
         "shadow: unexpected handler source")
end
assert(handler.VERSION == version, "plugin handler VERSION differs from package VERSION")
-- Kong initializes edition-specific schema dependencies during startup.
assert(loadfile(root .. "/kong/plugins/" .. name .. "/schema.lua"))
print("Lua runtime: " .. jit.version .. " " .. jit.arch)
print("Loaded handler and compiled schema file: " .. name .. " " .. version)

if package.loaded["kong.plugins.boxer.budget"] then
  local ffi = require "ffi"
  assert(ffi.C.CRYPTO_memcmp("probe", "probe", 5) == 0, "OpenSSL CRYPTO_memcmp unavailable")
  print("OpenSSL CRYPTO_memcmp: OK")
end

require "ngx.pipe"
if arg[5] == "protocol1" then
  assert(os.getenv("BOXER_JQ_WORKER"), "worker environment missing")
  local jq = require "kong.plugins.boxer.jq_single"
  local function probe(program,body,mode,expected,category)
    ngx.update_time()
    local result,err = jq.execute(program,body,mode,ngx.now()+1)
    assert(result==expected and err==category, "worker probe " .. mode .. ": " .. (err or "unexpected result"))
  end
  probe(".trace","","check",true)
  probe("[","","check",nil,"compile")
  probe('.trace += ["probe"]','{"trace":[]}',"single",'{"trace":["probe"]}')
  probe("range(65)","null","array",nil,"limit")
  return
end
do
  local ffi = require "ffi"
  ffi.load("/usr/local/kong/lib/libjq.so.1")
  print("libjq.so.1: loaded")

  local seccomp = ffi.load("libseccomp.so.2")
  print("libseccomp.so.2: loaded")
  local ok, v = pcall(function()
    ffi.cdef[[
      struct boxer_seccomp_version { unsigned int major, minor, micro; };
      const struct boxer_seccomp_version *seccomp_version(void);
    ]]
    return seccomp.seccomp_version()
  end)
  if ok and v ~= nil then
    print(string.format("libseccomp version: %d.%d.%d", v.major, v.minor, v.micro))
  end
end
