local json = require "cjson"
local http = require "resty.http"
local file = assert(io.open("/b2/fixture.json", "r"))
local case = json.decode(file:read("*a"))
file:close()

local function request(port, path, method)
    local client = http.new()
    client:set_timeout(15000)
    return assert(client:request_uri("http://127.0.0.1:" .. port .. path, {
        method = method or "GET",
    }))
end

local function counts()
    local response = request(9104, "/counts")
    assert(response.status == 200, "counts status " .. response.status)
    return json.decode(response.body)
end

-- kong start 已載入 KONG_DECLARATIVE_CONFIG。只對 Proxy 送一次業務請求。
assert(counts().total == 0, "mock already called")
local response = request(8000, case.request.path, case.request.method)
local receipts = counts()
print("B2_RESULT " .. json.encode({
    response = {status = response.status, headers = response.headers, body = response.body},
    receipts = receipts,
}))
