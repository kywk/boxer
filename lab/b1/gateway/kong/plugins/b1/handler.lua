local H = { PRIORITY=1100, VERSION="0.1.0" }
local json = require "cjson.safe"
local function extra()
  local r = assert(require("resty.http").new():request_uri("http://127.0.0.1:9108/extra"))
  return assert(json.decode(r.body)).ok
end

function H:access()
  local path = kong.request.get_path()
  kong.log.warn("B1 access ", path)
  if path == "/aggregate" then return kong.response.exit(200,{extra=extra()}) end
  if path == "/pre" then kong.service.request.set_raw_body('{"pre":true}') end
end

function H:response()
  local path = kong.request.get_path()
  local source = kong.response.get_source()
  kong.log.warn("B1 response ",path," ",source)
  if source ~= "service" or path == "/delegate" or path == "/pre" then return end
  local raw = kong.service.response.get_raw_body()
  if kong.service.response.get_status() ~= 200 then return end
  local body
  if not raw or #raw > 1024 or not (kong.service.response.get_header("Content-Type") or ""):find("^application/json") then
    kong.response.set_status(502)
    body = '{"blocked":true}'
  else
    assert(json.decode(raw) ~= nil)
    body = '{"origin":' .. raw .. ',"extra":' .. json.encode(extra()) .. '}'
  end
  kong.response.set_header("Content-Type","application/json")
  kong.response.clear_header("Content-Length")
  return kong.response.exit(kong.response.get_status(), body)
end
return H
