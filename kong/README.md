# Boxer 共用外掛 0.3.0（D3）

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
- 本版自訂上限為 65,536 位元組、JSON 深度 64。只接受 v1、非空白 flowId、正整數 revision、D1 空 steps 固定回應或 B01、D3 動態計畫。status 限 200–599，204、205、304 的 body 只能省略或填 null，其餘須提供 JSON 值。本文經 cjson 重新編碼，需精確保留的大整數請用字串。禁止動態 Lua。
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
