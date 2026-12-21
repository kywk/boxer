-- Run with resty against the exact JSON document to be deployed.
local json = require("cjson.safe").new()
json.decode_invalid_numbers(false)
json.decode_max_depth(64)
json.decode_array_with_array_mt(true)
local policy = require "kong.plugins.boxer.policy"
local validate = require "kong.plugins.boxer.graph"
local jq = require "kong.plugins.boxer.jq_single"

local file = assert(io.open(assert(arg[1], "missing Kong JSON file"), "rb"))
local raw = file:read("*a")
file:close()
local doc = json.decode(raw)
assert(type(doc) == "table" and doc._format_version and policy.unique(raw),
       "expected Kong declarative JSON with unique keys")

local count = 0
local function visit(entity)
  if entity.plugins then
    assert(getmetatable(entity.plugins) == json.array_mt, "expected plugins array")
    for _,plugin in ipairs(entity.plugins) do
      if plugin.name == "boxer" then
        local plan = assert(validate(plugin.config))
        if plan.targets then assert(jq.check(plan.nodes)) end
        count = count + 1
      end
    end
  end
  for _,key in ipairs({"services", "routes", "consumers", "consumer_groups"}) do
    if entity[key] then
      assert(getmetatable(entity[key]) == json.array_mt, "expected entity array")
      for _,child in ipairs(entity[key]) do visit(child) end
    end
  end
end
visit(doc)
assert(count > 0, "no boxer configuration found")
print("Boxer configurations checked: " .. count)
