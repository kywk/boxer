-- Loaded by resty in the same image that will run the packaged plugin.
local root, name, version = arg[1], arg[2], arg[3]
package.path = root .. "/?.lua;" .. root .. "/?/init.lua;" .. package.path

local handler = require("kong.plugins." .. name .. ".handler")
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

if arg[4] == "1" then
  local ffi = require "ffi"
  ffi.load("/usr/local/kong/lib/libjq.so.1")
  print("libjq.so.1: loaded")
end
if arg[5] == "1" then
  local ffi = require "ffi"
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
