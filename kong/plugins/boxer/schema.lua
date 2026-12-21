local typedefs = require "kong.db.schema.typedefs"
local aggregate = require "kong.plugins.boxer.aggregate"
local validate = aggregate.validate
local jq = require "kong.plugins.boxer.jq_single"

local strings = { type="map", keys={type="string"}, values={type="string"} }
local node = {
  type="record", fields={
    { id={type="string", required=true} },
    { type={type="string", required=true, one_of={"call","jq","branch","switch","merge","response","service_request"}} },
    { ["then"]={type="string"} },
    { ["else"]={type="string"} },
    { cases=strings },
    { branches={type="array", elements={type="string"}, len_min=1, len_max=50} },
    { mode={type="string", one_of={"named","object","array","byKey"}} },
    { key={type="string"} },
    { service={type="string"} },
    { method={type="string"} },
    { path={type="string"} },
    { inputs=strings },
    { after={type="array", elements={type="string"}, len_max=50} },
    { timeoutMs={type="integer", between={1,3000}} },
    { retry={type="record", required=false, fields={
      { maxAttempts={type="integer", required=true, between={1,3}} },
      { backoffMs={type="integer", between={0,10000}} },
      { exponential={type="boolean"} },
      { jitter={type="boolean"} },
      { safe={type="boolean"} },
    }} },
    { jq={type="string", len_max=4096} },
    { outputMode={type="string"} },
    { status={type="integer"} },
    { headers=strings },
  },
}

local schema = {
  name = "boxer",
  entity_checks = {
    { only_one_of = { "route", "service" } },
    { custom_entity_check = {
      field_sources = { "service", "config" },
      fn = function(entity)
        if entity.service and entity.service ~= ngx.null and entity.config.mode ~= "proxy" then
          return false, "service scope requires proxy mode"
        end
        return true
      end,
    } },
  },
  fields = {
    { route = { type = "foreign", reference = "routes" } },
    { service = { type = "foreign", reference = "services" } },
    { consumer = typedefs.no_consumer },
    { protocols = { type = "set", required = true, default = { "http", "https" },
                    elements = { type = "string", one_of = { "http", "https" } } } },
    { config = {
      type = "record",
      fields = {
        { mode = { type="string", one_of={"aggregate","proxy"} } },
        { upstream = { type="string" } },
        { method = { type="string" } },
        { timeoutMs = { type="integer", between={1,10000} } },
        { maxCalls = { type="integer", between={1,30} } },
        { maxConcurrent = { type="integer", between={1,10} } },
        { path = { type="string" } },
        { services = strings },
        { nodes = { type="array", len_min=1, len_max=50, elements=node } },
        { plan = { type = "string", len_max = 65536 } },
        { plan_hash = { type = "string", len_eq = 64, match = "^[0-9a-f]+$" } },
      },
      entity_checks = {
        { custom_entity_check = {
          field_sources = { "plan", "plan_hash", "mode", "path", "services", "nodes", "method", "upstream", "timeoutMs", "maxCalls", "maxConcurrent" },
          fn = function(conf)
            local plan, err = validate(conf)
            if not plan then return false, err end
            -- DB-less startup runs in init. Require the offline gate there.
            if plan.targets and ngx.get_phase() == "content" then
              local ok, why = jq.check(plan.nodes)
              return ok == true, why
            end
            return true
          end,
        } },
      },
    } },
  },
}

-- Kong OSS lacks consumer groups and raises on unknown typedefs.
if rawget(typedefs, "no_consumer_group") then
  table.insert(schema.fields, { consumer_group = typedefs.no_consumer_group })
end

return schema
