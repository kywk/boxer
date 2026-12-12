local ssl = require "ngx.ssl"
local sha256 = require "resty.sha256"
local hex = require("resty.string").to_hex

local fields = {
  oauth2 = { tokenURL=true, clientId=true, clientSecret=true, scope=true },
  mtls = { certPEM=true, keyPEM=true },
}

local function form(value)
  return (value:gsub("[^%w._*-]", function(c)
    return c == " " and "+" or string.format("%%%02X", c:byte())
  end))
end

local function oauth(t, origin)
  if not t.tokenURL or not t.clientId or not t.clientSecret then return end
  for _, v in ipairs({t.clientId,t.clientSecret}) do
    if #v > 8192 or not v:find("%S") or v:find("%c") then return end
  end
  local root, path = t.tokenURL:match("^(https://[^/]+)(/.*)$")
  local _, target = origin(root)
  if not target or path:find("[^%w/._~%-]") or path:find("//",1,true)
     or (path.."/"):find("/%.%.?/") then return end
  local body = "grant_type=client_credentials"
  if t.scope and t.scope ~= "" then
    if t.scope:find('[^ !#-Z^-~]') or t.scope:find("^ ") or t.scope:find(" $")
       or t.scope:find("  ") then return end
    body = body .. "&scope=" .. form(t.scope)
  end
  target.pool = "boxer:oauth2:" .. root
  local basic = "Basic " .. ngx.encode_base64(form(t.clientId)..":"..form(t.clientSecret))
  -- resty.http may modify request headers. Keep parallel calls independent.
  return { target=target, request=function()
    return { method="POST", path=path, body=body, headers={
      ["Content-Type"]="application/x-www-form-urlencoded", Authorization=basic,
    } }
  end }
end

local function prepare(p, target, origin, json, unique)
  local raw = os.getenv(p.secretRef)
  if not raw or #raw > 131072 then return end
  local t = json.decode(raw)
  if type(t) ~= "table" or not unique(raw) then return end
  for k,v in pairs(t) do
    if not fields[p.type][k] or type(v) ~= "string" then return end
  end
  if p.type == "oauth2" then return oauth(t, origin) end
  if not t.certPEM or not t.keyPEM or t.keyPEM:find("ENCRYPTED",1,true)
     or not ssl.parse_pem_cert or not ssl.parse_pem_priv_key then return end
  target.ssl_client_cert = ssl.parse_pem_cert(t.certPEM)
  target.ssl_client_priv_key = ssl.parse_pem_priv_key(t.keyPEM)
  if not target.ssl_client_cert or not target.ssl_client_priv_key then return end
  local digest = sha256:new()
  digest:update(t.certPEM)
  target.pool = "boxer:mtls:" .. p.root .. ":" .. p.id .. ":" .. hex(digest:final())
  return true
end

local function bearer(t)
  if type(t) ~= "table" or type(t.token_type) ~= "string"
     or t.token_type:lower() ~= "bearer" or t.error ~= nil
     or type(t.access_token) ~= "string" or #t.access_token > 8192
     or not t.access_token:match("^[%w._~+/%-]+=*$") then return end
  return { Authorization="Bearer " .. t.access_token }
end

return { prepare=prepare, bearer=bearer }
