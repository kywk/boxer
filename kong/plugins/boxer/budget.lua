local ffi = require "ffi"
local hmac = require "resty.openssl.hmac"
local hex = require("resty.string").to_hex
ffi.cdef[[int CRYPTO_memcmp(const void *a, const void *b, size_t len);]]

local M = { header = "X-Boxer-Budget" }
local grants = { [2]=12, [3]=5 }

function M.target(id)
  return type(id) == "string" and #id == 36
     and id:match("^%x%x%x%x%x%x%x%x%-%x%x%x%x%-%x%x%x%x%-%x%x%x%x%-%x%x%x%x%x%x%x%x%x%x%x%x$")
     and id ~= "00000000-0000-0000-0000-000000000000"
end

local function key()
  if os.getenv("BOXER_NESTING_ENABLED") ~= "1" then return end
  local value = os.getenv("BOXER_NESTING_KEY")
  if value and #value >= 32 and not value:find("[^%z\1-\127]") then return value end
end

local function mac(secret, data)
  local signer = assert(hmac.new(secret, "sha256"))
  return hex(assert(signer:final(data)))
end

function M.sign(secret, target, depth, deadline_ms)
  local data = string.format("v1:%s:%d:%d:%.0f",target,depth,grants[depth],deadline_ms)
  return data .. ":" .. mac(secret,data)
end

function M.verify(value, flow, secret, now)
  if type(value) ~= "string" or #value > 128 or not secret then return end
  local data, target, depth, calls, ms, signature =
    value:match("^(v1:([%x%-]+):([23]):([1-9]%d?):([1-9]%d*)):([0-9a-f]+)$")
  if not data or #signature ~= 64 or not M.target(target) or target ~= flow
     or ffi.C.CRYPTO_memcmp(mac(secret,data),signature,64) ~= 0 then return end
  depth, calls, ms = tonumber(depth), tonumber(calls), tonumber(ms)
  if calls > grants[depth] or ms <= now or ms > now+3000 then return end
  return { depth=depth, remaining=calls, deadline=ms/1000, secret=secret }
end

function M.start(plan)
  local headers, err = kong.request.get_headers(1000)
  if err then return end
  local value = headers["x-boxer-budget"]
  ngx.update_time()
  local now = ngx.now()
  if value ~= nil then
    return M.verify(value,plan.flowId,key(),math.floor(now*1000))
  end
  local ctx = { depth=1, remaining=30, deadline=now+10 }
  for _,step in ipairs(plan.steps) do
    if step.nestedFlowId then
      ctx.secret = key()
      if not ctx.secret then return nil, "config" end
      break
    end
  end
  return ctx
end

function M.cost(ctx, call)
  local cost = call.token and 2 or 1
  if not call.step.nestedFlowId then return cost end
  local grant = grants[ctx.depth+1]
  if grant then return cost+grant end
end

return M
