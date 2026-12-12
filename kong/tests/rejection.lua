-- 模擬已通過管理端、但在執行時損壞的設定。
local handler = require "kong.plugins.boxer.handler"
local raw = [[{"planVersion":1,"flowId":"hello","revision":1,"steps":[],"response":{"status":200,"body":{"ok":true}}}]]
local digest = "0358f6cd96e5bb81b91b5e7149102cd951634d119e7db1b8da909264f178bec3"

local function reject(conf)
  local logged = false
  local mock = {
    router = { get_route = function() return { id = "hello" } end },
    log = { err = function(...)
      assert(table.concat({...}) == "boxer_rejected request_id=test")
      logged = true
    end },
    response = { exit = function(status, body)
      assert(status == 500 and body.code == "BOXER_INVALID_CONFIG" and body.requestId == "test")
      for field in pairs(body) do
        assert(field == "code" or field == "requestId")
      end
      return "stopped"
    end },
  }
  setfenv(handler.access, setmetatable({
    kong = mock, ngx = { var = { kong_request_id = "test" } },
  }, { __index = _G }))
  assert(handler:access(conf) == "stopped" and logged)
end

reject({ route_id = "hello", plan = raw .. " ", plan_hash = digest })
reject({ route_id = "other", plan = raw, plan_hash = digest })
reject({ route_id = "hello", service_id = "unexpected", plan = raw, plan_hash = digest })
print("PASS masked runtime rejection")
