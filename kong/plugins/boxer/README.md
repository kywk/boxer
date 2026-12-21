# Boxer 安裝與圖設定

將整個 boxer 目錄唯讀掛載到 /opt/kong/plugins/boxer，設定
`KONG_LUA_PACKAGE_PATH='/opt/?.lua;;'`、`KONG_PLUGINS=bundled,boxer`。
保留 worker.lua 與 jq_single.lua 同層。無須安裝 boxer-jq。

未設定 `BOXER_JQ_WORKER` 時才使用舊模式。僅限相容矩陣核准的
Linux Kong Gateway 3.10.0.0 映像，需 ngx.pipe、/usr/bin/prlimit、
/usr/local/bin/luajit、libseccomp.so.2 與符合 worker.lua ABI 的
/usr/local/kong/lib/libjq.so.1。部署前核對映像與 ABI。

協定 1 使用靜態連結的 Linux worker。將驗過摘要的版本目錄唯讀掛載，
以 Gateway 身分執行套件預檢。執行檔與上層目錄不可寫入，不接受符號連結。
例如設定以下環境變數，並在既有 Nginx 主程序環境清單保留其他項目。

```sh
export BOXER_JQ_WORKER=/opt/boxer/workers/0.1.0-dev/boxer-jq-worker
export KONG_NGINX_MAIN_ENV='BOXER_AGGREGATE_SERVICES; env BOXER_JQ_WORKER'
```

設定空值或啟動失敗均拒絕執行。切換前確認 Nginx 實際保留兩個變數，
否則外掛無法區分遺漏與未設定。舊模式設定 `KONG_NGINX_MAIN_ENV=BOXER_AGGREGATE_SERVICES`，將
`BOXER_AGGREGATE_SERVICES` 設為邏輯服務名到完整 origin 的 JSON 物件。
每份圖的 services 須與它完全一致。只接受 HTTPS 或 127.0.0.1 HTTP，
拒絕重複鍵、帳密、路徑與查詢參數。維運端仍須限制 DNS、網路出口及 Admin API。
Route 可綁定舊 plan、aggregate 或 proxy。Service 僅能綁定 proxy，不能同時指定
Route。舊 plan 與 plan_hash 不得混用圖設定。

參考 lab/b2/gateway/kong.yaml 與 lab/b3/gateway/kong.yaml。Endpoint 攤平為
method 與 path。aggregate 限 GET。proxy 支援 GET、POST、PUT、PATCH、DELETE。
Service 範圍的方法或路徑未命中時直接放行，未讀取或修改本文。Route 範圍未命中回 400。
命中後比對 Kong Service 名稱與 upstream、協定、主機及連接埠與核准 origin。
Service 不加路徑前綴，Route 設 strip_path=false、preserve_host=false。
Route 層若指定 methods，須只列該方法。請避免其他外掛改寫代理目標或方法。

access 以 kong.service.request 寫入 service_request 本文，省略時保留原本文。
Kong 原生代理保留 query，移除 Authorization、Cookie、X-API-Key、Accept-Encoding，
其他標頭依 Kong 設定轉送。response 僅處理本次命中的 Service 回應，檢查緩衝後的
JSON，再執行追加 GET 與隔離 jq。只有圖中的 call 使用 resty.http。
請設定 Service retries=0 及適當的連線、讀寫逾時。流程期限跨階段計算，
無法中斷 Kong 進行中的代理。256 KiB 檢查發生在緩衝後，須另限制上游回應量。

- 以 inputs 和 after 建圖，檢查全圖循環、保留名稱、重複 ID、欄位及引用。只執行 service_request、response 及其依賴，每節點每次請求最多排程一次。先完成前處理，再代理，最後執行回應所需的節點。未依賴前處理的 GET 在代理後才啟動。
- 可引用 request.path.參數、request.body、service_response.body、jq 節點 ID、GET 節點的 body 或 status 及其兩欄物件。路徑參數須獨占一段，值限 1–256 個英數、底線、波浪號或連字號。response 僅允許 application/json，代理省略 status 或設 0 沿用上游狀態。
- 最多 50 節點，maxCalls 預設及上限 30，含代理。maxConcurrent 預設 2、上限 10，按批次並行 GET。timeoutMs 預設 3000，流程最高 10000，單一 GET 最高 3000。請求、各次上游和 jq 各自限制 256 KiB。請另設入口緩衝與本文上限。
- GET call 可設 `retry: {maxAttempts: 3, backoffMs: 20, exponential: true, jitter: true}`。預設一次，含首次最多三次。408、429、5xx、傳輸失敗與單次逾時可重試。固定退避可設 0–10000 ms，指數退避逐次加倍，抖動在當次退避範圍內隨機取值。Retry-After 秒數或 HTTP 日期指定最短等待，等待達剩餘流程期限就保留原失敗。每次嘗試都計入 maxCalls，超額回 500 BOXER_LIMIT_EXCEEDED。safe 不會開放其他方法或重送原生代理。
- jq 支援 single、first、array。沿用 boxer-jq 的詞彙限制、獨立程序、清空環境僅留 LANG=C、seccomp、128 MiB、CPU 與 alarm 各一秒、64 筆上限，每個 Kong worker 同時最多四個子程序。副本另支援 first 提早停止，更新隔離程式時須同步檢查兩處。語法於執行時才編譯，失敗不回退至行程內 jq。
- 不支援其他節點、動態標頭、非 JSON 串流、任意 URL 或完整 Go 執行語意。JSON 經 Lua CJSON 轉碼，長整數請用字串。未驗外部 HTTPS、其他映像或壓力負載。

## 條件與合併

- branch 以 jq 對 inputs 求出單一布林值，再選 then 或 else 引用。switch 以單一字串、數值或布林值對應 cases（1–50 組），未命中走 else。數值以 Lua tostring 比對，涉及高精度或科學記號時請使用字串。
- 所有分支都會驗證並計入靜態呼叫上限。分支目標只有選中才求值，若同時列入 inputs、after 或其他必要相依，仍會執行。
- merge 的 named 模式依 inputs 建立物件。object、array、byKey 依 branches 的 1–50 個引用依序合併物件、串接陣列或依 key 合併資料列。同鍵後值覆蓋前值，byKey 依首次出現排序並區分型別。每個 merge 的輸入累計與輸出各限 256 KiB，重複引用重複計算。
