# Boxer 安裝與圖設定

將整個 boxer 目錄唯讀掛載到 /opt/kong/plugins/boxer，設定
`KONG_LUA_PACKAGE_PATH='/opt/?.lua;;'`、`KONG_PLUGINS=bundled,boxer`。
保留 worker.lua 與 jq_single.lua 同層。無須安裝 boxer-jq。
Linux Kong Gateway 3.10.0.0 需 ngx.pipe、/usr/bin/prlimit、
/usr/local/bin/luajit、libseccomp.so.2 與符合 worker.lua ABI 的
/usr/local/kong/lib/libjq.so.1。部署前核對映像與 ABI。

維運端設定 `KONG_NGINX_MAIN_ENV=BOXER_AGGREGATE_SERVICES`，將
`BOXER_AGGREGATE_SERVICES` 設為邏輯服務名到完整 origin 的 JSON 物件。
每份圖的 services 須與它完全一致。只接受 HTTPS 或 127.0.0.1 HTTP，
拒絕重複鍵、帳密、路徑與查詢參數。維運端仍須限制 DNS、網路出口及 Admin API。
僅支援 Route 綁定。舊 plan 與 plan_hash 不得混用圖設定。

參考 lab/b2/gateway/kong.yaml 與 lab/b3/gateway/kong.yaml。Endpoint 攤平為
method 與 path。aggregate 限 GET。proxy 要求 method 及 upstream 邏輯名，
以 resty.http 直接呼叫核准的 origin，保留原始路徑及方法，省略 service_request
時傳送原始 JSON 本文。未轉送 query、客戶端標頭或上游標頭，未經 Kong 原生
Service 負載平衡、重試及其他代理階段。代理支援 GET、POST、PUT、PATCH、DELETE。

- 以 inputs 和 after 建圖，檢查全圖循環、保留名稱、重複 ID、欄位及引用。只執行 service_request、response 及其依賴，每節點每次請求最多一次。先完成前處理，再代理，最後執行回應所需的節點。未依賴前處理的 GET 在代理後才啟動。
- 可引用 request.path.參數、request.body、service_response.body、jq 節點 ID、GET 節點的 body 或 status 及其兩欄物件。路徑參數須獨占一段，值限 1–256 個英數、底線、波浪號或連字號。response 僅允許 application/json，代理省略 status 或設 0 沿用上游狀態。
- 最多 50 節點，maxCalls 預設及上限 30，含代理。maxConcurrent 預設 2、上限 10，按批次並行 GET。timeoutMs 預設 3000，流程最高 10000，單一 GET 最高 3000。請求、各次上游和 jq 各自限制 256 KiB。請另設入口緩衝與本文上限。
- jq 支援 single、first、array。沿用 boxer-jq 的詞彙限制、獨立程序、清空環境僅留 LANG=C、seccomp、128 MiB、CPU 與 alarm 各一秒、64 筆上限，每個 Kong worker 同時最多四個子程序。副本另支援 first 提早停止，更新隔離程式時須同步檢查兩處。語法於執行時才編譯，失敗不回退至行程內 jq。
- 不支援其他節點、重試、動態標頭、非 JSON 串流、任意 URL 或完整 Go 執行語意。JSON 經 Lua CJSON 轉碼，長整數請用字串。未驗外部 HTTPS、其他映像或壓力負載。
