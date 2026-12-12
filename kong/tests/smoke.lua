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

if os.getenv("B01_ONLY") ~= "1" then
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
end

local fixture = assert(io.open("/boxer/b01.json"))
local plan = fixture:read("*a"):gsub("http://gateway", "http://127.0.0.1:8000")
fixture:close()
local overview = {
  name = "overview", methods = { "GET" }, hosts = { "api.example.test" },
  paths = { "~/customers/(?<id>[^/]+)/overview$" },
  plugins = { { name = "boxer", config = { plan = plan, plan_hash = hash(plan) } } },
}
-- The two mock operations share only the isolated test worker.
local mock = {
  name = "operations", paths = { "/customers" },
  plugins = { { name = "pre-function", config = { access = { [=[
    local h = kong.request.get_headers()
    if h.authorization or h.cookie or h.apikey or next(kong.request.get_query()) then
      return kong.response.exit(403)
    end
    local path = kong.request.get_raw_path()
    if path == "/customers/slow" then ngx.sleep(4) end
    if path == "/customers/C%20%2B001" then
      return kong.response.exit(200, { id = "C +001" })
    end
    if path == "/customers/C%20%2B001/policies" then
      return kong.response.exit(200, { items = { { id = "P01" } } })
    end
    return kong.response.exit(503, { detail = "private" })
  ]=] } } } },
}
config.routes = { overview, mock }
config.plugins = nil
local bad = plan:gsub("127.0.0.1", "localhost")
overview.plugins[1].config = { plan = bad, plan_hash = hash(bad) }
apply(400, "unsupported plan")
overview.plugins[1].config = { plan = plan, plan_hash = hash(plan) }
apply(201)
local function overview_probe(id, status)
  local res = assert(http.new():request_uri("http://127.0.0.1:8000/customers/" .. id .. "/overview?q=private", {
    headers = { Host = "api.example.test", Authorization = key, Cookie = key, apikey = key },
  }))
  assert(res.status == status, res.status .. " " .. res.body)
  local body = json.decode(res.body)
  if status == 200 then
    assert(res.headers["X-Boxer-Plan-Hash"] == hash(plan))
    assert(res.headers["X-Boxer-Test"] == "overview")
    assert(body.customer.id == "C +001" and body.policies[1].id == "P01")
  else
    assert(body.requestId and body.code and not res.body:find("private"))
    assert(not res.headers["X-Boxer-Plan-Hash"])
  end
end
overview_probe("C%20+001", 200)
overview_probe("failed", 502)
overview_probe("slow", 504)
print("PASS B01 gateway, capture, mapping, headers, credential isolation, 502, 504")

if os.getenv("B01_ONLY") ~= "1" then
  local d4 = json.decode(plan)
  d4.steps[3] = { id="miss", method="GET", url="http://127.0.0.1:8000/customers/missing",
                  optional=true, maxAttempts=2, delayMs=1, fallback=false }
  d4.program = json.decode([=[
    [{"op":"fork","strategy":"all","branches":[
      [{"op":"call","step":"customer"},{"op":"set","id":"name","value":"$customer.id"}],
      [{"op":"call","step":"policies"},{"op":"set","id":"total","value":{"count":"$policies.items"}}]
    ]},
    {"op":"if","test":{"eq":["$total",1]},
      "then":[{"op":"set","id":"choice","value":"yes"}],
      "else":[{"op":"set","id":"choice","value":"no"}]},
    {"op":"switch","value":"$choice","cases":{"yes":[{"op":"call","step":"miss"}]},
      "default":[{"op":"set","id":"miss","value":true}]},
    {"op":"each","id":"ids","items":"$policies.items","concurrency":2,
     "do":[{"op":"set","id":"policy","value":"$item.id"}],"yield":"$policy"}]
  ]=])
  d4.response.body = { name="$name", total="$total", miss="$miss", ids="$ids" }
  local function install(status)
    local raw4 = json.encode(d4)
    overview.plugins[1].config = { plan=raw4, plan_hash=hash(raw4) }
    apply(status)
  end
  d4.program[1].strategy = "race"
  install(400)
  d4.program[1].strategy = "all"
  install(201)
  local res = assert(http.new():request_uri("http://127.0.0.1:8000/customers/C%20+001/overview", {
    headers = { Host="api.example.test" },
  }))
  assert(res.status == 200, res.body)
  local data = json.decode(res.body)
  assert(data.name == "C +001" and data.total == 1 and data.miss == false and data.ids[1] == "P01")
  print("PASS D4 installed Kong fork, set, count, if, switch, optional, each and strategy rejection")

  config.routes = { {
    name = "dynamic", paths = { "/d3" },
    plugins = { { name = "pre-function", config = { access = { [=[
      local h = kong.request.get_headers()
      local path = kong.request.get_raw_path()
      local expected = {
        ["/d3/1"] = "", ["/d3/2"] = "caller", ["/d3/3"] = "initial",
        ["/d3/4"] = "Basic " .. ngx.encode_base64("test:fixture"),
      }
      if h.cookie or (h.authorization or "") .. (h["x-test-key"] or "") ~= expected[path] then
        return kong.response.exit(403)
      end
      return kong.response.exit(200, { data = { ok = false } })
    ]=] } } } },
  } }
  apply(201)
end
