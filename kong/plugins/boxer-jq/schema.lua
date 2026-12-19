local typedefs = require "kong.db.schema.typedefs"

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

local fields = {}
for _, side in ipairs({"request", "response"}) do
  local options = {}
  for _, name in ipairs({"compact_output","raw_output","join_output","ascii_output","sort_keys"}) do
    options[#options+1] = { [name] = {
      type = "boolean", required = true, default = name == "compact_output",
    } }
  end
  fields[#fields+1] = { [side.."_jq_program"] = { type = "string", custom_validator = safe } }
  fields[#fields+1] = { [side.."_jq_program_options"] = {
    type = "record", fields = options, default = {},
  } }
  fields[#fields+1] = { [side.."_if_media_type"] = {
    type = "array", elements = { type = "string" }, default = {"application/json"},
  } }
end
fields[#fields+1] = { response_if_status_code = {
  type = "array", elements = { type = "integer", between = {100,599} }, default = {200},
} }

return {
  name = "boxer-jq",
  fields = {
    { protocols = typedefs.protocols_http },
    { config = { type = "record", fields = fields } },
  },
}
