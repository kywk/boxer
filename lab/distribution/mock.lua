-- All listeners are inside this run's network-none Kong container.
local json = require "cjson.safe"
local f = assert(io.open("/qa/cases-live.json"))
local data = assert(json.decode(f:read("*a")))
f:close()
local receipts = ngx.shared.dist_receipts
local function send(value, status)
    ngx.status = status or 200
    ngx.print(assert(json.encode(value)))
end

if ngx.var.server_port == "9190" then
    if ngx.var.uri == "/select" and ngx.req.get_method() == "POST" then
        if (receipts:get("active") or 0) ~= 0 then return ngx.exit(409) end
        ngx.req.read_body()
        local name = ngx.req.get_body_data()
        if not data.cases[name] then return ngx.exit(404) end
        receipts:flush_all()
        receipts:flush_expired()
        assert(receipts:set("case", name))
        return send({caseId = name})
    elseif ngx.var.uri == "/counts" then
        local deadline = ngx.now() + 3
        while (receipts:get("active") or 0) > 0 and ngx.now() < deadline do
            ngx.sleep(0.01)
        end
        local calls = {}
        for i = 1, receipts:get("total") or 0 do
            calls[i] = assert(json.decode(receipts:get("call:" .. i)))
        end
        return send({caseId = receipts:get("case"), calls = calls, pending = receipts:get("active") or 0})
    elseif ngx.var.uri == "/source" then
        -- Read the actual worker's loaded modules, alongside the Admin schema probe.
        local h = package.loaded["kong.plugins.boxer.handler"]
        local s = package.loaded["kong.plugins.boxer.schema"]
        local result = {worker = os.getenv("BOXER_JQ_WORKER"), aggregateEnv = os.getenv("BOXER_AGGREGATE_SERVICES") ~= nil}
        if h then
            result.handler = debug.getinfo(h.access, "S").source
            result.version = h.VERSION
        end
        if s then
            for _, check in ipairs(s.entity_checks or {}) do
                if check.custom_entity_check then
                    result.schema = debug.getinfo(check.custom_entity_check.fn, "S").source
                    break
                end
            end
        end
        return send(result)
    end
    return ngx.exit(404)
end

local caseId = receipts:get("case")
local case = assert(data.cases[caseId])
local service = data.portServices[ngx.var.server_port]
local method, path = ngx.req.get_method(), ngx.var.request_uri
local fixture
for _, route in ipairs(case.routes) do
    if route.service == service and route.method == method and route.path == path then
        fixture = route
        break
    end
end
local attempt = assert(receipts:incr("attempt:" .. service .. ":" .. method .. ":" .. path, 1, 0))
ngx.req.read_body()
local raw = ngx.req.get_body_data()
local body = raw and json.decode(raw)
local call = {caseId = caseId, node = fixture and fixture.node or "unexpected", service = service,
    method = method, path = path, attempt = attempt, body = body,
    credentialsForwarded = not not (ngx.var.http_authorization or ngx.var.http_cookie or ngx.var.http_x_api_key)}
local index = assert(receipts:incr("total", 1, 0))
assert(receipts:set("call:" .. index, assert(json.encode(call))))
local reply = fixture and fixture.replies[attempt]
if not reply then return send({error = "unexpected mock call"}, 404) end
receipts:incr("active", 1, 0)
ngx.sleep((reply.delayMs or 0) / 1000)
receipts:incr("active", -1)
return send(reply.body, reply.status)
