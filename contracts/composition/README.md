# B3 共用 Go 流程執行器與模擬

在 contracts 目錄執行 `go test -race -count=1 -timeout 15s ./composition`。本頁限定父層套件，子目錄的產碼與 Gateway 需另驗能力。

## B5 Go 產碼整合

啟動時用 `Parse[Flow]` 與 `Parse[Environment]` 解析內嵌 YAML，保留 Source 供驗證。每條路由建一個可並行重用的 Executor，建立後勿修改文件。以下假設 allow 為部署端服務與目的地允許清單，sendOne 為實際 HTTP 函式。

```go
executor, err := composition.NewExecutor(flow, env, allow, composition.CallFunc(sendOne))
if err != nil {
    return err
}
// 在 handler 內傳入已解碼的 JSON、已篩選的標頭及 escaped path。
reply, err := executor.Execute(r.Context(), composition.Request{
    Endpoint: composition.Endpoint{Method: r.Method, Path: r.URL.EscapedPath()},
    Body: body, Headers: headers,
})
```

- `Caller.Call(context.Context, CallRequest) (Reply, error)` 每次只送一次，需支援並行、遵循 context，禁止自動重新導向或隱藏重試。BaseURL 已通過 allow，Path 為獨立路徑，實作須固定 scheme、host、基底路徑，套用網路政策與標頭過濾。輸入唯讀，本文使用 JSON 型別（物件 map[string]any、陣列 []any）。Attempt 從 1 開始，Index 為逐項索引，其餘為 -1。
- 收到 HTTP 回應（含非 2xx）回傳 Reply 與 nil。串流讀取限制 2 MiB，超限回傳 `ErrResponseTooLarge`，核心另檢查重新編碼後的 JSON 大小。一般傳輸錯誤可重試。使用 `errors.As` 取得 `*composition.Failure`，另處理 context 取消及期限。對外只送核准欄位。成功時以 Reply 的 Status、Headers、Body 寫一次回應。
- `Simulate`、`Test` 使用相同執行器，僅注入 mock，無網路。產碼勿嵌入測試資料。原 B2 產碼器若自行解讀節點，必須在支援前拒絕新版欄位，以免略過錯誤策略。

## 本版 YAML 子集

欄位拼法為本套件暫定。aggregate 入口沿用 GET。proxy 入口及 call 支援 GET、HEAD、OPTIONS、POST、PUT、PATCH、DELETE。兩者都需唯一 response，inputs.body 引用輸出。節點 ID 唯一，`after` 強制先後，`requiredEffect: true` 的 call 一定執行且失敗會向上傳遞（可明訂 default 或 branch）。其他節點僅在相依路徑上求值，每請求每節點最多一次，含共用分支。未選分支仍驗證循環、欄位與授權。

```yaml
spec:
  endpoint: {method: POST, path: /items}
  mode: proxy
  upstream: customer-api
  nodes:
    - {id: prepare, type: jq, inputs: {v: request.body}, jq: '.v + {via: "boxer"}', outputMode: single}
    - {id: send, type: service_request, inputs: {body: prepare}}
    - {id: read, type: jq, inputs: {v: service_response.body}, jq: '.v', outputMode: single}
    - {id: result, type: response, inputs: {body: read}}
```

proxy 的 upstream 對應 Environment.services 邏輯名稱。省略 service_request 會傳入原始解碼本文，保留請求方法與路徑。原上游以 `service_response` 派送一次，Proxy 為 true。response.status 省略或為 0 保留原上游狀態（含 404），標頭以 response.headers 為準。原始位元組與 query 由外層處理，本介面只傳 JSON 與路徑。

### 呼叫、策略與上限

```yaml
- id: primary
  type: call
  service: customer-api
  method: GET
  path: /customers/{id}
  inputs: {id: request.path.id}
  successStatuses: [404]
  timeoutMs: 500
  retry: {maxAttempts: 2, backoffMs: 20, exponential: true, jitter: true}
  onError: branch
  fallback: backup.body
- {id: backup, type: call, service: customer-api, method: GET, path: /backup}
```

- call 可指定固定 headers、路徑參數及 inputs.body（若路徑有 {body} 則用於路徑）。成功為 2xx 加 successStatuses。輸出 status、headers、body、durationMs、error、skipped。408、429、5xx、逾時與傳輸失敗可重試，預設一次，最多三次含首次。GET、HEAD、OPTIONS 以外重送需 `retry.safe: true`。支援固定或指數退避、抖動及 Retry-After，等待超出剩餘期限就結束重試。
- 耗盡後 onError 預設 fail，skip 回傳 skipped，default 以 default 常值補 body，branch 將 fallback 引用值放入 body，三者保留遮罩後的 error。必要呼叫禁止 skip。
- spec.timeoutMs 預設及上限 10000，單次 timeoutMs 3000，maxCalls 30，maxConcurrent 10，節點上限 50。原上游、逐項、備援與重試共用期限及額度。硬上限與 mock 樣本不足直接終止。
- TestSuite 的 case 可設 requestBody、repeatLast（預設 false）。mocks 依節點 ID 提供序列，delayMs 實際等待。並行 forEach 每個索引預留 maxAttempts 筆（預設 1），包含未用的重試位置，依輸入順序排列。expect.calls 的 path 可用 `/{item}` 比對逐項路徑。

### 資料及控制

| type | 設定及行為 |
|---|---|
| static、set | value 常值、inputs.value 引用，均以節點 ID 命名 |
| merge | mode 為 named 時用 inputs。object、array、byKey 用 branches 有序引用清單。物件後值覆蓋，陣列串接，byKey 另指定 key，依首次出現排序，缺鍵或非純量鍵失敗 |
| validation | inputs.value 配 schema，只接受 type 及物件的 required、巢狀 properties，成功傳回原值，失敗提供欄位位置 |
| branch、switch | jq 使用具名 inputs，單筆布林選 then 或 else，switch 將字串、數字或布林轉為字串比對 cases，未命中走 else。目標皆為引用 |
| parallel、allSettled | branches 有序引用清單。parallel.mode 預設 all，等待完成後傳遞錯誤。allSettled 輸出依序為 fulfilled/value 或 rejected/error。必要副作用失敗仍阻止成功回應 |
| forEach | inputs.items 陣列，maxItems 預設與上限 20，concurrency 預設 1、上限 10。選 jq 單值運算（.item、.index）或 call 欄位搭配路徑 {item} 收集本文。onError 為 fail、skip、default 搭配 default 值、settled，保留輸入順序 |

### 快取、紀錄與錯誤處理

Go 產碼請一併納入 `cache.go`、`recovery.go`，新增功能只使用 Go 標準庫。Environment 的 `spec.workspace` 可省略，未設定時使用空工作區。快取鍵包含環境名稱、工作區、流程名稱、公開或個人範圍、身分及動態純量鍵，以 JSON 編碼後取 SHA-256。獨立部署共用 Redis 時須給不同環境或工作區名稱。

- `spec.cache: {backend: local, maxEntries: 128}` 是預設行為。每個 Executor 獨立，最多設定 1024 筆，JSON 合計上限 16 MiB，滿載先淘汰最早到期的項目。兩種後端每筆上限 2 MiB，ttlMs 預設 60000，可設 1 到 86400000。
- `spec.cache: {backend: redis, address: 'redis.internal:6379'}` 需通過 `allow("redis", "redis://redis.internal:6379")`。每次操作一條 RESP2 TCP 連線，期限取一秒與流程剩餘時間較短者。僅支援可信私網內免驗證的單點 Redis，未支援 TLS、AUTH、叢集或瀏覽器直連。若要跨流程共用，須在各自的 cache 明訂相同 `sharedGroup`。
- 預設由宿主將已驗證且含租戶範圍的身分透過 `composition.WithCacheIdentity(ctx, subject)` 傳給 Execute。未提供時依節點故障策略處理。只有整個環境快取皆為公開資料時才設 `cache.public: true`。模擬以 case.identity 指定身分，每案例建立空的本機快取，永不連線或寫正式紀錄。

以下節點用於 aggregate，命中時略過 source，未命中時先呼叫再寫入。proxy 仍會執行原上游。

```yaml
- {id: read, type: cache, operation: get, inputs: {key: request.path.id}}
- {id: source, type: call, service: customer-api, method: GET, path: '/{id}', inputs: {id: request.path.id}}
- {id: save, type: cache, operation: set, inputs: {key: request.path.id, value: source.body}, ttlMs: 30000, onError: ignore}
- {id: fresh, type: set, after: [save], inputs: {value: source.body}}
- {id: pick, type: branch, inputs: {hit: read.hit}, jq: .hit, then: read.value, else: fresh}
- {id: audit, type: log, inputs: {customer: pick}, requiredEffect: true}
- {id: result, type: response, status: 200, inputs: {body: pick}}
```

- get 回傳 hit、value、error，支援快取 null，故障預設 `onError: miss`，也可選 fail。delete 僅需 inputs.key。set、delete 都要明訂 fail 或 ignore，後者保留遮罩後的 error。用 after、資料引用或 requiredEffect 安排執行。
- log 使用標準 slog，保留節點 ID 與具名欄位，所有輸入值一律替換為 `[REDACTED]`。requestId 是 X-Request-ID 的 SHA-256 前 16 bytes，未提供時隨機產生，以十六進位表示。
- `parallel` 的 all 可開啟 `failFast: true`。首個錯誤會停派並取消該區塊的專屬工作，共用節點仍遵循流程期限。已完成的副作用不回滾。
- 流程可設 `spec.onError: {jq: '{status: 502, headers: {"X-Code": .error.code}, body: .error}'}`。只提供遮罩後的 .error，處理一次，須輸出 status（200–599）、body 與選填字串標頭。處理失敗回傳 ON_ERROR。硬上限、取消、逾時耗盡流程期限與 mock 樣本不足直接終止。

未知欄位與節點明拒。尚無完整 JSON Schema、子流程、提前回應、OAuth、動態 URL、非 url 服務提供者、表單與 query DSL。一般相依節點循序求值，需明訂 parallel 或 forEach 才並行。未驗證正式 HTTP、Gateway 或跨目標一致性。

## P5

以 `Parse[Flow]`、`Parse[Environment]`、`Parse[Suite]` 讀取[三份範例](../../docs/composition/examples/)。Source 留存 YAML 節點、順序、註解與位置。變更 editor.positions 不影響 Spec。把原始解析結果交給 `Validate(flow, env, allow)` 和 `ValidateSuite(suite, flow, env)`。allow 必須明確核准每個引用的服務與 URL，未提供時拒絕。解析與驗證不連線。

| 單處變更 | Go 診斷位置 | 原因 |
|---|---|---|
| customer.body 改成 unknown.body | composition.yaml 28:19，compose inputs.customer | 來源不存在 |
| customer 的 id 改讀 compose | composition.yaml 28:19，compose inputs.customer | 回到 customer 形成循環 |
| 移除 policy-api 綁定 | composition.yaml 20:16，policies service | 缺少環境綁定 |
| policy-api 換成未授權網域 | environment.yaml 12:12，policies services.policy-api.url | 目的地被拒 |

使用 `ValidateWithWarnings(flow, env, allow)` 可取得未使用節點的定位警告。TestSuite 檢查目標、案例名稱、方法、呼叫引用與 mock 樣本。`Test` 核對完整呼叫集合、次數、方法、路徑、回應狀態、標頭與 JSON 本文。

## P3

建議保留純 Go 引擎作為流程內 jq 候選。active-only 合併與篩選得到 HTTP 200、application/json、`{"id":"C001","name":"Alice","activePolicies":["P001"]}`。另驗證追加一次、型別錯誤、超過 2⁵³ 的整數加法、null 和空陣列。

- single 僅接受一筆。array 零筆回空陣列，超出指定筆數即拒絕整批。first 取首筆，暫定零筆報錯。
- RunJQ 使用 context。預先取消、50 ms 期限中止無輸出無限迴圈、無限輸出超過兩筆上限皆通過。期限不涵蓋強制打斷編譯或單次昂貴運算，筆數限制也無法限制單筆大小及記憶體。
- 未驗證 Lua、Kong、企業版委派、HTTP 本文外掛順序及共存時的實際轉換次數。
