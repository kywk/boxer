local typedefs = require "kong.db.schema.typedefs"
local validate = require "kong.plugins.boxer.plan"

return {
  name = "boxer",
  entity_checks = { { at_least_one_of = { "route" } } },
  fields = {
    { route = { type = "foreign", reference = "routes", required = true } },
    { service = typedefs.no_service },
    { consumer = typedefs.no_consumer },
    { consumer_group = typedefs.no_consumer_group },
    { protocols = { type = "set", required = true, default = { "http", "https" },
                    elements = { type = "string", one_of = { "http", "https" } } } },
    { config = {
      type = "record",
      fields = {
        { plan = { type = "string", required = true, len_max = 65536 } },
        { plan_hash = { type = "string", required = true, len_eq = 64, match = "^[0-9a-f]+$" } },
      },
      entity_checks = {
        { custom_entity_check = {
          field_sources = { "plan", "plan_hash" },
          fn = function(conf)
            local plan, err = validate(conf)
            return plan ~= nil, err
          end,
        } },
      },
    } },
  },
}
