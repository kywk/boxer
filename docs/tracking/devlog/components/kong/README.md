# Boxer 共用外掛 0.6.0（D6 聚合 API 重用）

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../../README.md)。

只在預先隔離的 HTTP／HTTPS 專屬 Route 使用。每個 Route 綁一個 `boxer` 實例，禁止全域、Service、Consumer 與 Consumer Group 綁定。管理端仍須檢查 Route 歸屬、路徑衝突與授權政策。

## 安裝

將本目錄下的 `plugins/boxer/` 所有 Lua 檔一起打包到 Gateway 映像。從儲存庫根目錄建置時可用下列 Dockerfile 片段。

```dockerfile
FROM kong/kong-gateway:3.10.0.0
COPY kong/plugins/boxer/ /opt/boxer/kong/plugins/boxer/
ENV KONG_LUA_PACKAGE_PATH="/opt/boxer/?.lua;;" KONG_PLUGINS="bundled,boxer"
```

沿用既有部署時請保留其他自訂搜尋路徑與外掛。指定映像已提供 Kong PDK、OpenResty 的 cjson.safe、resty.http、resty.sha256 與 resty.string。無額外資料表。所有控制與代理節點先安裝相同版本並重啟，查核 Admin API 的 `GET /schemas/plugins/boxer` 後，再於隔離路由測試。升級時先排除不相容計畫，降版前也須確認每個實例相容。

## 設定與隔離

以下為 DB-less 的 Route 片段。請先配置驗證、授權與限流，再開放流量。測試腳本提供含 key-auth 與 ACL 的完整範例。

```yaml
routes:
  - name: hello
    paths: [/hello]
    protocols: [http, https]
    plugins:
      - name: boxer
        config:
          plan: '{"planVersion":1,"flowId":"hello","revision":1,"steps":[],"response":{"status":200,"body":{"ok":true}}}'
          plan_hash: '0358f6cd96e5bb81b91b5e7149102cd951634d119e7db1b8da909264f178bec3'
      - name: request-termination
        config:
          status_code: 503
```

- `plan` 是 JSON 字串。以 `printf '%s' "$plan" | shasum -a 256` 的第一欄填入 `plan_hash`。原始 UTF-8 位元組包含空白及換行，禁止重新序列化後沿用舊摘要。摘要只檢查完整性，設定寫入權限須另行控管。
- 本版自訂上限為 65,536 位元組、JSON 深度 64。只接受 v1、非空白 flowId、正整數 revision、D1 空 steps 固定回應或 B01、D3、D4 動態計畫。status 限 200–599，204、205、304 的 body 只能省略或填 null，其餘須提供 JSON 值。本文經 cjson 重新編碼，需精確保留的大整數請用字串。禁止動態 Lua。
- access 優先序為 10。確認驗證、授權、限流先執行，request-termination 在後。範例刻意不綁 Service，停用 Boxer 時保留 503 保護。既有後端路由須先隔離流量，單獨停用外掛無法阻止 Kong 轉送。
- 每次請求重新驗摘要與 Route。執行期設定異常回 500，僅含 `code=BOXER_INVALID_CONFIG` 與 `requestId`。從受保護的 notice 日誌查找 `boxer_applied`，以時間、node_id、route_id、plugin_id、version、revision、plan_hash、request_id 核對探測回應。這筆紀錄代表已選定回應，未涵蓋後續過濾。缺少節點證據時保留 UNKNOWN。

## 隔離驗證

從儲存庫根目錄執行 `sh kong/tests/smoke.sh`。需本機已有上述映像。腳本使用一次性容器、唯讀掛載、無外部網路，僅操作容器內的 DB-less Admin API。先以模擬 PDK 驗證錯誤遮罩，再驗證全域綁定、摘要及無效計畫遭拒、401／403／200、停用後 503 與唯一一筆節點證據。未涵蓋 Enterprise 授權、多節點同步及正式設定容量。

## B01 部署

各設定驗證節點與代理節點使用同一個受信任的 Gateway 根網址。Kong 3.10 啟動時同時設定下列環境變數，確認產生的 nginx.conf 主區段有 `env BOXER_GATEWAY_URL;`。使用自訂模板時保留其他 env 指令，變更後重啟節點。

```sh
export BOXER_GATEWAY_URL=http://gateway
export KONG_NGINX_MAIN_ENV=BOXER_GATEWAY_URL
```

依[共用契約](../contracts/README.md)產生 plan 字串及摘要，綁定至以下 Route，沿用入口驗證與限流。外掛從 `kong.request.get_uri_captures().named.id` 取得參數。兩個目標操作必須另行配置，限免憑證呼叫，禁止回指聚合入口。HTTPS 使用憑證驗證，需配置受信任 CA。

```yaml
name: overview
hosts: [api.example.test]
methods: [GET]
paths: ['~/customers/(?<id>[^/]+)/overview$']
```

成功執行會附上 `X-Boxer-Plan-Hash`，搭配節點日誌驗證。請保護設定寫入權限，先由 Go 嚴格解析原文，Lua 外掛另檢查重複鍵。僅測 B01 可執行 `B01_ONLY=1 sh kong/tests/smoke.sh`，使用容器內兩條模擬操作驗證路徑編碼、憑證隔離、映射、標頭、502 與 504。

## D3 目的地與認證

依[動態計畫契約](../contracts/README.md#d3-動態計畫)設定各節點。使用 Nginx 主區段模板逐一保留所需的環境變數名稱，例如 `env BOXER_DIRECT_ROOTS;`、`env BOXER_CREDENTIAL_PROFILES;` 及代理節點的 `env ORDERS_READ_KEY;`。請勿把機密值寫進模板、外掛設定或計畫。重新啟動後確認所有 worker 都已更新。使用 HTTPS 前須安裝受信任 CA。Direct 不會套用 Gateway 路由政策，管理端需另行檢查授權及避免循環呼叫。

完整 smoke 另以獨立 resty 程序模擬平台環境與 Kong 入口標頭，對隔離 Kong 回環服務執行四種認證、巢狀映射與拒絕案例。這項測試未驗證正式節點的環境變數注入或 TLS 信任鏈。

## D4 結構化流程

依[流程契約](../../managed/program-contract.md)在計畫頂層加入非空的 `program` 指令陣列。此時 `steps` 是最多 30 個 GET 的操作表，可為空。省略 `program` 時沿用串行呼叫。所有操作仍先驗證目的地及認證，只有選中的路徑會發出請求。請由管理端確保允許重送的 GET 才設定重試，聚合入口另須符合 D6 規則。

- 支援 `call`、`set`、布林 `if`、字串 `switch`、`fork` 的 `all` 與 `each`。區塊均須非空，分支須提供 else 或 default。最多 50 條指令、含根區塊 5 層。分支匯合後只能引用所有可能路徑都產生的值。平行分支共用唯讀輸入，禁止輸出重名。
- 值可用純量、空物件、常值陣列、物件路徑參照、陣列 count 與同型純量 eq。非空物件運算只接受 count 和 eq。fallback 是原樣 JSON。路徑禁止原型鏈鍵及陣列索引。call 的 arg 限字串路徑區段，供含 `{id}` 的操作使用。each 的 index 從 0 起算，依輸入順序收集。
- 數值 0 採預設值。每次最多 3 秒，整體 10 秒，共用 10 個平行名額及 30 次派送。僅暫時性連線錯誤、逾時、502／503／504 可固定間隔重試，預設 100 ms，含首次最多 3 次。選用操作失敗時回 fallback 或 null。節點 onError 限必要操作且只匯出同名結果。頂層 onError 以空變數範圍執行一次，須完整產生回應來源。
- 每次 each 最多 20 項。另限制每次請求動態執行 10,000 條指令、所有 each 收集值合計 4,000,000 位元組，避免巢狀迭代放大資源用量。硬上限不走備援。未支援其他平行策略、任意程式碼或動態子流程。

完整 smoke 在隔離 Kong 載入 D4 路由，另以獨立 OpenResty 程序及模擬 HTTP 回應檢查重試、錯誤分支、派送次數、並行與靜態拒絕。尚未驗證跨引擎一致性、用戶端中斷取消及正式壓測。

## D5 OAuth2 與 mTLS

1. 在設定驗證節點與執行節點保留 D3 的根網址白名單與 `BOXER_CREDENTIAL_PROFILES`。以下為設定檔陣列範例。兩種設定都只接受 HTTPS，回環位址也相同。計畫只用 `credentialRef` 指向設定檔 id，禁止加入 secretRef、header 或機密。
2. 僅在執行節點由機密管理服務注入對應的環境變數，並在 Nginx 主區段保留 `env ORDERS_OAUTH;`、`env LEDGER_TLS;`。每個變數存一份 JSON 物件，欄位均為字串，禁止重複鍵與額外欄位。請勿跨類型共用變數或將值傳入命令列、設定檔與日誌。停用 HTTP 除錯輸出，限制環境與程序檢視權限。
3. 在執行節點掛載信任的 CA 憑證包，將 `KONG_LUA_SSL_TRUSTED_CERTIFICATE` 指向該檔案，確認鏈深度足夠。僅允許連至核准的授權伺服器及資源主機。使用上述 Kong 3.10 映像內建的 resty.http 及支援 setclientcert 的 OpenResty。更新後重啟所有 worker，以隔離探測核對版本與身分。回退前先停用或換回不引用這兩種設定的計畫，再降版及撤除機密。

```json
[
  {"id":"orders","name":"訂單查詢","type":"oauth2","root":"https://orders.example.test","secretRef":"ORDERS_OAUTH"},
  {"id":"ledger","name":"帳務查詢","type":"mtls","root":"https://ledger.example.test","secretRef":"LEDGER_TLS"}
]
```

- `ORDERS_OAUTH` 需要 `tokenURL`、`clientId`、`clientSecret`，可選 `scope`（空格分隔）。tokenURL 由管理者核准，可與資源主機不同，使用 HTTPS 絕對網址及固定路徑，不接受使用者資訊、查詢、片段或百分比編碼。每次嘗試以 client_secret_basic 和 client_credentials 取得 Bearer，僅接受 HTTP 200、最多 64 KiB 的 JSON。取權杖失敗即中止，禁止重導、匿名降級及轉送入口標頭。權杖不快取，取權杖與 GET 共用一次逾時，合計預扣兩次派送。
- `LEDGER_TLS` 需要 `certPEM`（用戶端憑證在前，後接中繼鏈）及 `keyPEM`（配對且未加密的私鑰），以 JSON 的 `\n` 表示換行。連線池按根網址、設定檔及憑證摘要隔離，呼叫結束關閉連線。兩種模式皆驗證服務端憑證與主機名。

執行 `sh kong/tests/auth.sh` 在無外網的一次性容器內建立短期測試 CA，使用獨立 resty 程序、模擬 Kong 入口及真實 TLS 回環服務。涵蓋取權杖、雙向握手、同主機身分隔離與錯誤拒絕。未涵蓋正式節點的環境注入及外部身分服務。

## D6 已發布聚合 API 重用（Q19）

- 預設關閉。設定驗證與執行節點均須保留 `env BOXER_NESTING_ENABLED;` 並設為 `1`。僅執行節點保留 `env BOXER_NESTING_KEY;`，由機密管理服務注入相同的隨機金鑰，至少 32 個 ASCII 位元組。禁止寫入計畫、認證設定檔、命令列或日誌。使用 Kong 3.10 映像內建的 resty.openssl.hmac 及 OpenSSL CRYPTO_memcmp。
- 僅管理端能替已核准且符合發布路徑的 Gateway GET 加上 `step.nestedFlowId`（目標 flow UUID），一般操作省略。管理端負責核對發布狀態、操作與路徑歸屬、排除循環並禁止開發人員自行指定。外掛核對 Gateway 根網址與 UUID，限 HTTPS，僅測試可使用 HTTP 127.0.0.1。各層仍須獨立執行 API 認證與授權。
- 保留單一標頭 `X-Boxer-Budget`。格式為 `v1:<targetFlowId>:<depth>:<calls>:<deadlineUnixMs>:<mac>`，末欄是前五欄含分隔冒號的 ASCII 原文 HMAC-SHA256 小寫十六進位。僅次呼叫帶此標頭。重複、驗簽失敗、目標不符、逾期或超出額度一律拒絕。節點須同步時鐘，避免記錄此標頭。簽章沒有防重播能力。
- 根請求 30 次，送往第 2、3 層分別預扣 1+12、1+5 次，OAuth2 另扣取權杖一次。平行分支共用餘額，重試重新扣款，未使用額度不退回。禁止第 4 層。每次截止時間取父期限與該次操作期限的較早者，最長 3 秒。
- 執行 `sh kong/tests/nesting.sh` 在隔離 Kong 測試真實 HTTP 路由與標頭。完整 smoke 另涵蓋固定互通樣本、重試、平行扣款與逾時。回復時先撤回所有引用巢狀目標的計畫並排空請求，再關閉開關、撤除金鑰與降版。
