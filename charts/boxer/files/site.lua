-- The packaged checker requires at least one Boxer instance. Only skip it
-- when the complete declarative JSON contains no Boxer plugin.
local json = require("cjson.safe").new()
json.decode_invalid_numbers(false)
json.decode_max_depth(64)
local file = assert(io.open(arg[1], "rb"))
local raw = file:read("*a")
file:close()
local site = json.decode(raw)
assert(type(site) == "table" and site._format_version
       and require("kong.plugins.boxer.policy").unique(raw), "invalid site JSON")

local function has_boxer(value)
  if type(value) ~= "table" then return false end
  if type(value.plugins) == "table" then
    for _, plugin in pairs(value.plugins) do
      if type(plugin) == "table" and plugin.name == "boxer" then return true end
    end
  end
  for _, child in pairs(value) do
    if has_boxer(child) then return true end
  end
  return false
end

if has_boxer(site) then
  -- ngx.pipe must be able to yield across the checker call.
  local check = assert(loadfile(arg[2]))
  check()
else
  print("Boxer configurations checked: 0")
end
