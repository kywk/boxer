# Gateway IR 產碼工具

本模組依 [go.mod](go.mod) 使用 Go 1.26.1。只接受 [Gateway IR](../docs/architecture/gateway-ir.md)。使用 boxer/v1 YAML 時，請改用 [Boxer CLI](../docs/guides/quickstart.md)。

CLI 可將 Gateway IR 另存為受管草稿。CLI 與 HTTP service 也能產生獨立的 Go handler 或 Lua 模組，供整合測試。這些模板不含受管服務的授權、部署和完整執行預算。

## 遷移 v1.0

在 codegen 目錄執行下列範例。每個 HTTP 節點都要指定一次 `-operation 節點ID=operationRef`，輸出必須是新檔。

```bash
go run ./cmd migrate -input testdata/migrate-v1.json -output draft.json \
  -host api.example.test -operation lookup=customer -operation list=policies
```

- 只轉換單一路徑的 GET 呼叫與 200 回應。入口的單一 `:參數` 轉為 `{id}`，各呼叫須以同一參數作為路徑區段。回應使用平面物件對應，例如 `{'items': policies.items}`。只接受 X-Boxer-Test 回應標頭。
- 僅支援固定重試間隔、最多三次嘗試、每次最多 3000 ms。retry.delay 預設 1000 ms。skip 或 default-value 須加 `-confirm-optional` 才轉為選用。非預設策略需支援結構化流程的管理端。線性步驟省略 program 與 onError。
- 遇到直接網址、分支、子流程、未知版本或不支援的運算即停止。保留原檔，逐一核對操作的方法、路徑和授權。另存的 draftVersion 為 1，適用於新建流程，未連線目錄或發布。請先透過管理端驗證並比對結果。

## 匯出前檢查與最小驗證

獨立模板僅接受 v1.0、具名上游、JSONata 欄位／純量／相等比較／計數／平面物件，以及單層 all 分支各一次 HTTP 呼叫後接同一 Join。拒絕未展開子流程、JMESPath、重試、備援、錯誤邊、自訂標頭、請求本文與多步平行等設定。模擬器僅讀取提供的 mock，缺少資料時不會連線。

執行 `go test ./...` 驗證原檔保護、草稿對應、策略限制、IR 範例與匯出拒絕案例。另在編輯器以 URL 上游和空 mock 執行，應提示缺少資料且不發出請求。Lua 產碼測試未涵蓋安裝後的 Kong。

## 使用方式

### Codegen CLI

```bash
# IR → Go handler
go run ./cmd/main.go -input testdata/flow-user-profile.json -target golang -output handler.go

# IR → Kong Plugin Lua
go run ./cmd/main.go -input testdata/flow-user-profile.json -target kong -output handler.lua

# IR → Kong Plugin Lua + kong.yaml (decK declarative config)
go run ./cmd/main.go -input testdata/flow-user-profile.json -target kong -output handler.lua -deck
# → handler.lua + kong.yaml（需另行設定實際路由與外掛）
```

### Codegen HTTP Service

```bash
go run ./cmd/main.go serve [-addr :8080]
```

API：

```
POST /api/codegen
Content-Type: application/json

{
  "ir":     { ...GatewayIR },
  "target": "golang" | "kong"
}

Response:
{
  "code":          "...生成的程式碼...",
  "filename":      "handler_xxx.go" | "handler_xxx.lua",
  "prerequisites": { "upstreams": ["user-service", ...] },
  "warnings":      [],
  "cached":        false
}
```

- 相同 IR + target 的請求會自動 cache（SHA256 hash）
- 內建 CORS middleware，可直接被前端呼叫
- 前端 vite dev server 預設 proxy `/api/codegen` 到 `localhost:8080`

### Demo Server

在隔離副本的 `codegen/` 選一組範例執行。服務會佔用目前終端機，請另開終端機執行 curl。切換案例前按 Ctrl+C 停止前一個服務。

```bash
# Condition 分支
go run ./demo -input testdata/flow-user-profile.json -mock testdata/mock-user-vip.json
curl "http://localhost:9090/api/user/?userId=42"

# Switch 多路分支
go run ./demo -input testdata/flow-order-switch.json -mock testdata/mock-order-digital.json
curl "http://localhost:9090/api/order/?orderId=ORD-001"

# Fork/Join 並行
go run ./demo -input testdata/flow-dashboard.json -mock testdata/mock-dashboard.json
curl "http://localhost:9090/api/dashboard/?userId=42"
```

## 套件結構

```
codegen/
├── cmd/main.go                        # CLI 入口 + serve 子命令
├── ir/types.go                        # Go IR 型別（對應前端 Zod schema）
├── core/graph.go                      # 拓樸排序 + 圖分析 + prerequisites
├── targets/
│   ├── golang/generator.go            # Go handler 生成器
│   └── kong/
│       ├── generator.go               # Kong Plugin Lua 生成器（function-per-node）
│       └── deck.go                    # kong.yaml (decK) 生成器
├── server/server.go                   # Codegen HTTP service（cache + CORS）
├── runtime/upstream.go                # Upstream 介面（Mock + HTTP 實作）
├── demo/main.go                       # E2E demo server（IR interpreter）
└── testdata/
    ├── flow-user-profile.json         # condition 分支
    ├── flow-order-switch.json         # switch 多路分支
    ├── flow-dashboard.json            # fork/join 並行
    ├── mock-user-vip.json
    ├── mock-order-digital.json
    └── mock-dashboard.json
```

## 生成的程式碼特性

### Go Handler

- `http.HandlerFunc` 閉包，注入 `upstream` interface
- condition/switch 用 `goto` + label 實現分支（只有被跳轉的節點才生成 label）
- fork 用 `sync.WaitGroup.Go`（Go 1.25 以上） 真正並行，分支邏輯 inline 進 goroutine，`sync.Mutex` 保護 vars
- join 支援 merge / array / custom 三種策略
- JSONata 表達式全部 runtime evaluate（`jsonata-go`）
- `interpolate()` 處理 `${ctx.params.xxx}` 路徑插值

### Kong Plugin (Lua)

- function-per-node 模式：每個節點一個 `local function`，回傳下一個 node ID
- dispatcher 迴圈：`while next_node do fn = nodes[next_node]; next_node = fn(ctx) end`
- fork 用 `ngx.thread.spawn` + `ngx.thread.wait` 實現並行
- JSONata 表達式全部 runtime evaluate（`resty.jsonata`）
- `ctx:interpolate()` 處理路徑參數插值

### kong.yaml (decK)

- 自動生成 service + route + plugin 配置
- 自動列出所有 upstream 及預設 K8s service target
- 僅供整合參考，部署前需驗證外掛、路由擷取及上游設定
