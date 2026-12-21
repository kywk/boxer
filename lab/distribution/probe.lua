local json = require "cjson.safe"
local http = require "resty.http"
local function read(name)
    local f = assert(io.open("/qa/" .. name))
    local raw = f:read("*a")
    f:close()
    return raw
end
local data = assert(json.decode(read("cases-live.json")))
local function request(port, path, method, body, headers)
    local client = http.new()
    client:set_timeout(10000)
    local r = assert(client:request_uri("http://127.0.0.1:" .. port .. path, {
        method = method or "GET", headers = headers, body = body, keepalive = false,
    }))
    return {status = r.status, headers = r.headers, body = r.body}
end
local function emit(kind, value)
    print("QA_RESULT " .. assert(json.encode({kind = kind, value = value})))
end
local function inventory(phase)
    local schema = request(8001, "/schemas/plugins/boxer")
    local bundled = request(8001, "/schemas/plugins/response-transformer")
    local plugins = request(8001, "/plugins")
    local enabled = request(8001, "/plugins/enabled")
    local names = {}
    if plugins.status == 200 then
        for _, p in ipairs(assert(json.decode(plugins.body)).data) do
            names[#names + 1] = p.name
        end
    end
    local fields = {}
    if schema.status == 200 then
        for _, field in ipairs(assert(json.decode(schema.body)).fields) do
            if field.config then
                for _, item in ipairs(field.config.fields) do
                    for name, _ in pairs(item) do fields[#fields + 1] = name end
                end
            end
        end
    end
    local info = request(9190, "/source")
    emit("inventory", {phase = phase, schema = schema.status, schemaFields = fields,
        bundledSchema = bundled.status, pluginsStatus = plugins.status, instances = names,
        enabledStatus = enabled.status, enabled = json.decode(enabled.body),
        source = json.decode(info.body)})
end
local function exercise(caseId, phase)
    local c = assert(data.cases[caseId])
    assert(request(9190, "/select", "POST", caseId).status == 200)
    local headers = {["Content-Type"] = "application/json", ["X-Request-Id"] = caseId}
    if caseId ~= "original" then
        headers.Authorization = "Bearer " .. data.marker
        headers.Cookie = "sentinel=" .. data.marker
        headers["X-Api-Key"] = data.marker
    end
    local body = c.requestBody and assert(json.encode(c.requestBody))
    local reply = request(8000, c.request.path, c.request.method, body, headers)
    local trace = request(9190, "/counts")
    assert(trace.status == 200)
    emit("case", {phase = phase, caseId = caseId, response = reply, receipts = json.decode(trace.body)})
end
local phase = arg[1]
inventory(phase)
exercise("original", phase)
if phase == "installed" then
    for _, caseId in ipairs(data.order) do exercise(caseId, phase) end
    local headers = {["Content-Type"] = "application/json"}
    local invalid = request(8001, "/config", "POST", read("invalid.json"), headers)
    emit("invalid-jq", {status = invalid.status, body = invalid.body})
    local detach = request(8001, "/config", "POST", read("baseline.json"), headers)
    emit("detach", {status = detach.status})
    assert(detach.status == 201, "could not detach Boxer")
    ngx.sleep(0.3)
    inventory("detached")
    exercise("original", "detached")
end
