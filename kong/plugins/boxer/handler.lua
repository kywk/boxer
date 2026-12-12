local validate = require "kong.plugins.boxer.plan"
local Boxer = { VERSION = "0.1.0", PRIORITY = 10 }

function Boxer:access(conf)
  local route = kong.router.get_route()
  local ok, plan = pcall(validate, conf)
  local request_id = ngx.var.kong_request_id or ngx.var.request_id
  if not ok or not plan or not route or route.id ~= conf.route_id
     or conf.service_id or conf.consumer_id or conf.consumer_group_id then
    kong.log.err("boxer_rejected request_id=", request_id)
    return kong.response.exit(500, { code = "BOXER_INVALID_CONFIG", requestId = request_id })
  end

  kong.log.notice("boxer_applied node_id=", kong.node.get_id(),
                  " route_id=", route.id, " plugin_id=", kong.plugin.get_id(),
                  " version=", Boxer.VERSION, " revision=", plan.revision,
                  " plan_hash=", conf.plan_hash, " request_id=", request_id)
  return kong.response.exit(plan.response.status, plan.response.body,
                            { ["Content-Type"] = "application/json" })
end

return Boxer
