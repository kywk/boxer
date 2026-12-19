local aggregate = require "kong.plugins.boxer.aggregate"
local validate = aggregate.validate
local runtime = require "kong.plugins.boxer.runtime"
local Boxer = { VERSION = "0.6.0", PRIORITY = 10 }

function Boxer:access(conf)
  local route = kong.router.get_route()
  local ok, plan = pcall(validate, conf)
  local request_id = ngx.var.kong_request_id or ngx.var.request_id
  local service = kong.router.get_service()
  local scoped = conf.service_id and service and service.id == conf.service_id
  local valid = scoped and not conf.route_id and plan and plan.upstream
    or not conf.service_id and route and route.id == conf.route_id
  if not ok or not plan or not route or not valid or conf.consumer_id or conf.consumer_group_id then
    kong.log.err("boxer_rejected request_id=", request_id)
    return kong.response.exit(500, { code = "BOXER_INVALID_CONFIG", requestId = request_id })
  end

  if plan.targets then plan.serviceScope = scoped end
  local success, body, status, code = pcall(plan.targets and aggregate.execute or runtime.execute, plan)
  if not success then
    return kong.response.exit(500, { code = "BOXER_INTERNAL", requestId = request_id })
  end
  if status then
    return kong.response.exit(status, { code = code, requestId = request_id })
  end
  if plan.upstream then return end
  if plan.targets then return kong.response.exit(plan.status, body, {["Content-Type"]="application/json"}) end
  local headers = plan.response.headers or {}
  headers["Content-Type"] = "application/json"
  headers["X-Boxer-Plan-Hash"] = conf.plan_hash
  kong.log.notice("boxer_applied node_id=", kong.node.get_id(),
                  " route_id=", route.id, " plugin_id=", kong.plugin.get_id(),
                  " version=", Boxer.VERSION, " revision=", plan.revision,
                  " plan_hash=", conf.plan_hash, " request_id=", request_id)
  return kong.response.exit(plan.response.status, body, headers)
end

function Boxer:response()
  local ctx = kong.ctx.plugin.proxy
  if not ctx or kong.response.get_source() ~= "service" then return end
  local ok, body, status, code = pcall(aggregate.execute, ctx.plan, ctx)
  if not ok then status, code = 500, "BOXER_INTERNAL" end
  if status then
    body = { code = code, requestId = ngx.var.kong_request_id or ngx.var.request_id }
  end
  for _,name in ipairs({"Content-Length","Content-Encoding","ETag","Content-MD5","Content-Range"}) do
    kong.response.clear_header(name)
  end
  kong.response.set_header("Content-Type","application/json")
  return kong.response.exit(status or ctx.plan.status, body)
end

return Boxer
