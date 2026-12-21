# 伺服器驗證與發布介面

受管實例請先看[管理 API](../docs/architecture/management-api.md)。以下區分計畫 API、未登錄綁定的匯出流程與已登錄的受管實例。

## 執行計畫的測試與固定版本子流程

以下路徑皆以 `/api/v1/workspaces/{workspaceId}/flows/{flowId}` 為前綴，需要 Developer 以上權限。只使用去識別化的合成資料。案例存在 PostgreSQL，與草稿及發布版本分開。案例內容可由同工作區有權限的成員讀取，請勿放入認證資料。

- `GET /test-cases` 列出 caseId 和名稱。以 `POST /test-cases` 建立案例，回傳完整案例與 caseId。
- `GET /test-cases/{caseId}` 讀取案例。以 `PUT` 傳入與建立相同的完整內容取代案例，省略 caseId。以 `DELETE` 刪除。
- `POST /tests` 傳入 `{"draftVersion":2,"caseId":"回傳的 UUID","mode":"mock"}`。mode 可省略，拒絕其他模式。草稿版本不符回 409。請求上限 128 KiB。

建立案例的範例如下。

```json
{
  "name": "B01",
  "input": {"id":"C01"},
  "mocks": {
    "customer": [{"status":200,"body":{"id":"C01"},"delayMs":10}],
    "policies": [{"status":200,"body":{"items":["P01"]}}]
  },
  "expected": {"status":200,"body":{"customer":{"id":"C01"},"policies":["P01"]}}
}
```

每個 step ID 對應依嘗試順序消耗的回應陣列。缺資料回 422，問題路徑為 `mocks.<step ID>`，即使選用操作也不會改連真實服務。入口 id 僅作合法性檢查，不參與回應選取。expected 供客戶端比對。成功完成模擬時 HTTP 200，結果的 status 為模擬狀態，另含 calls、elapsedMs 和逐次呼叫的 trace。成功的流程也回傳 headers 和 body。

模擬前先套用與發布相同的目錄授權和契約檢查。模擬支援串行、call（不含 arg）、set（常值、參照、count）、單層 fork/all、選用與備援、節點及全域 onError。依分支順序模擬，使用各分支最長的虛擬耗時，並未測量實際並行效能。逾時或 502、503、504 才重試。超過 30 次呼叫或耗盡 10 秒預算直接停止。其他模擬語法回 422。

## 編譯時展開

在草稿 program 最外層放入 `{"op":"include","flowId":"同工作區的 UUID","revision":1}`。只讀不可變版本，重新驗證來源授權、計畫與雜湊。最多展開五層，禁止循環。子流程沿用入口 id，限串行呼叫及參照投影，不支援子流程全域處理器。子回應 body 各欄位名稱成為父流程變數，重名會被拒絕。子流程的標頭不會帶入父回應。

內部操作以 `_sub<指令索引>_` 開頭，索引從 0 起算。例如第一個指令引用的子流程在案例使用 `_sub0_customer`。父流程不可直接讀取這些內部變數。送往 Runtime 的計畫只包含展開結果。需要支援 program 的契約版本，舊契約會拒絕新增欄位。尚未支援跨 HTTP 聚合的可信預算傳遞，編譯時拒絕可辨識的受管入口，無法判斷外部別名或代理改寫。

## 未登錄實例的 Composition 匯出與發布（v2）

預設只提供 `target: kong-export`。只在隔離環境設定 `BOXER_COMPOSITION_KONG_ENABLED=1` 與專用的 `BOXER_COMPOSITION_KONG_HOST`。沿用 `BOXER_KONG_ADMIN`、`BOXER_KONG_TOKEN`、`BOXER_KONG_WORKSPACES` 與逗號分隔的 `BOXER_KONG_PROBES`。探測網址須為無路徑的獨立 Proxy 根網址。Kong 須允許 Admin API 寫入、安裝支援原生 Composition 的 boxer，且其 `BOXER_AGGREGATE_SERVICES` 須與流程使用的服務一致。受管路由應由單一管理服務獨占寫入，Kong 的讀回比對無法防止外部寫入者在檢查與寫入之間修改設定。

1. 以工作區 Developer 以上權限對 `/api/v2/workspaces/{workspaceId}/flows/{flowId}/validate` 送出 `POST {"target":"kong","draftVersion":1}`。限有登入工作階段、GET、單一 `{id}`、aggregate、2xx 回應、工作區本地且免憑證的目錄呼叫。服務來源限 HTTPS 或 127.0.0.1 HTTP。拒絕共享授權與本機匿名示範身分。
2. Publisher 或 Admin 以 `Idempotency-Key` 對同一流程的 `/deployments` 送出 `POST {"previewId":"預覽的 UUID"}`。重送相同請求可取回同一作業。回滾時改以 `{"target":"kong","sourceRevision":2}` 重新預覽和發布，只接受設定、環境及目的地均相符的已確認版本。
3. 讀取 Location 指向的作業及工作區 `/audit-events`。首發先隔離再掛載，控制面讀回一致且各節點以 `C001` 探測得到預期 HTTP 狀態才回報 `CP_ACCEPTED`。原生圖沒有版本雜湊回應標頭，`OBSERVED` 僅記錄 HTTP 結果，無法證明實際服務版本。
4. 探測失敗且設定仍符合候選版本時，首發回到 `ISOLATED`，可重新預覽相同設定後再啟用。更新則還原先前設定並讀回，記為 `COMPENSATED`。若結果為 `UNKNOWN` 或程序中斷停在 `APPLYING`，後續受管發布會遭拒，須人工核對資料庫、路由、外掛及各節點，避免盲目重送。

合成驗證使用 `BOXER_LAB_PG=postgres:16.11-alpine` 的一次性 PostgreSQL，以及 `TestManagement/managed` 建立的本機 HTTP 測試伺服器。此案例未驗證實體 Kong 拓撲。

## 受管實例與預覽

- 平台先登錄 `managed_targets`、`managed_revisions`、`managed_bindings`。沿用 `workspaceAdmin`，每工作區一個目標，`admin_root` 必須與後端解析結果完全相同。實例及專屬 Route 由平台核實，版本採新增保存。未登錄的實例回 404。
- 僅在平台已查證 Traditional 原子更新時，設定 `topology=traditional`、`runtime_version`、`write_proof=atomic` 與有限的 `proof_until`。證據失效立即撤銷。含 jq 的產物須先通過目標 jq 及資料揭露審查，再將完整 `artifactHash` 放入 `approved_artifacts` 字串陣列。政策或執行版本變更時同步清除舊核准。必要 Mock 測試由平台提供 `suite_yaml`，環境名稱為 `catalog`。
- Cookie 用戶從 v2 GET 取得 `X-CSRF-Token`，寫入時帶同源 Origin 與該標頭。實例回應提供 `baseRevision`、`baseline`、`environmentVersion`。草稿首次 PUT 帶 `If-None-Match: *`，後續帶草稿的強 ETag。
- `TestManagedControl` 使用隔離的 `BOXER_TEST_DATABASE_URL` 與本機模擬 Admin API，測試環境不設定 `BOXER_KONG_WORKSPACES`。

## 受管部署

沿用 [v2 管理契約](../docs/architecture/management-api.md)。Publisher 自行驗證、檢視差異後，以同一身分 POST `{"previewId":"…","reason":"…"}` 確認。發布與查證各帶 `Idempotency-Key`。202 後輪詢 Location，僅 `ACTIVE` 表示已生效。GET 回傳 `revisionId`、`baseRevision`、`expectedHash`、`previousHash`、`actualHash`、`nodes`、`issues`、`actions`。若 actions 包含 `reconcile`，可 POST `{"reason":"…"}` 到該 Location 下的 `/reconcile`。查證中 `reconciling=true`，保留原狀態與隔離。回復請用歷史 revisionId 和最新實例基準重新驗證，再以新鍵部署。

### 平台前提

原生 Kong Admin API 不提供以下擴充。預設 `expected_nodes=[]`，禁止回寫。只有在已驗證下列介面、時鐘同步且停用同範圍舊寫入入口後，平台才能登錄 `managed_targets.expected_nodes` 為完整、非空且無重複的節點 ID 字串陣列，配合有效的 atomic 證明。僅有 fenced 標記仍拒絕。對固定 Admin root 使用 `/boxer/atomic/{deploymentId}`，禁止轉址及 PATCH 回退。

- POST 傳 `instanceId`、`routeId`、`remoteHash`、`expiresAt`、`config`。平台必須在同一原子操作內確認未逾期、作業未執行且未封存、完整外掛與 Route 仍符合 remoteHash，僅更動 config。摘要為 Go encoding/json 序列化 `[plugin,route]` 後的 SHA-256 小寫十六進位值。成功回傳 deploymentId 和 status，僅接受 `ACCEPTED` 或確定未改動且不會再執行的 `REJECTED_UNCHANGED`。
- GET 附 `nonce`、`instanceId`、`routeId`、`expiresAt`，只查詢並做無副作用的探測。回傳相同 nonce、deploymentId、instanceId、routeId、sealed 與 nodes。只有能證明無在途寫入且永久拒絕此作業的延遲寫入時才能回 sealed=true。查無作業紀錄本身不足以證明。各節點回 nodeId、observedAt（本次查詢期間的 RFC3339 時間）、artifactHash（與驗證同格式）及 behaviorVerified（實測符合該版本）。服務另讀回外掛及 Route 比對。中斷的 APPLYING 轉 UNKNOWN，保留封鎖等待 Publisher 查證。
- `TestManagedControl` 使用 PostgreSQL 與模擬平台，`TestManagedEvidence` 檢查無效節點證據。實體平台原子性、管理停機期間的代理流量須另行驗收。
