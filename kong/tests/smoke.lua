local json = require "cjson"
local http = require "resty.http"
local sha = require "resty.sha256"
local hex = require("resty.string").to_hex

local function hash(s)
  local digest = sha:new()
  digest:update(s)
  return hex(digest:final())
end

local raw = [[{"planVersion":1,"flowId":"hello","revision":1,"steps":[],"response":{"status":200,"body":{"ok":true}}}]]
assert(hash(raw) == "0358f6cd96e5bb81b91b5e7149102cd951634d119e7db1b8da909264f178bec3")
local key = hex(require("resty.random").bytes(16))
local route = "d04296b1-b548-4854-8550-30c3317c3f07"
local boxer = { name = "boxer", config = {plan = raw, plan_hash = hash(raw)} }
local config = {
  _format_version = "3.0",
  consumers = { { username = "tester", keyauth_credentials = { { key = key } },
                  acls = { { group = "allowed" } } },
                { username = "blocked", keyauth_credentials = { { key = key .. "x" } } } },
  routes = { { id = route, name = "hello", paths = { "/hello" }, protocols = { "http" },
               plugins = {
                 { name = "key-auth" },
                 { name = "acl", config = { allow = { "allowed" } } },
                 { name = "request-termination", config = { status_code = 503 } },
               } } },
  plugins = { boxer },
}

local function apply(status, pattern)
  local res = assert(http.new():request_uri("http://127.0.0.1:8001/config", {
    method = "POST", headers = { ["Content-Type"] = "application/json" },
    body = json.encode(config),
  }))
  assert(res.status == status, "expected " .. status .. ", got " .. res.status .. " for " .. tostring(pattern))
  if pattern then assert(res.body:find(pattern), res.body) end
  if status == 201 then ngx.sleep(1) end
end

apply(400, "route")
boxer.route = { id = route }
boxer.config.plan = raw .. " "
apply(400, "hash")
for _, invalid in ipairs({ "{", raw:gsub('"planVersion":1', '"planVersion":2'),
                            raw:gsub("%[%]", "{}"), (raw:gsub("%[%]", '[{"lua":"return true"}]')) }) do
  boxer.config = { plan = invalid, plan_hash = hash(invalid) }
  apply(400, "plan")
end
boxer.config = { plan = raw, plan_hash = hash(raw) }
apply(201)

local function probe(credential, expected)
  local res = assert(http.new():request_uri("http://127.0.0.1:8000/hello", {
    headers = { apikey = credential },
  }))
  assert(res.status == expected, "expected " .. expected .. ", got " .. res.status .. " " .. res.body)
  if expected == 200 then assert(res.body == '{"ok":true}') end
end

probe(nil, 401)
probe(key .. "x", 403)
probe(key, 200)
boxer.enabled = false
apply(201)
probe(key, 503)

local count = 0
for line in io.lines("/tmp/proxy.log") do
  if line:find("boxer_applied", 1, true) then
    assert(line:find("node_id=[%x%-]+") and line:find("route_id=" .. route, 1, true))
    assert(line:find("revision=1 plan_hash=" .. hash(raw), 1, true))
    count = count + 1
  end
end
assert(count == 1, count)
print("PASS route, hash, plan, 401, 403, 200, disabled 503, node evidence")
