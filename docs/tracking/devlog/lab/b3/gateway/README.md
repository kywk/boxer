# B3 代理與追加 API

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../../../README.md)。

在根目錄執行 `sh lab/b3/gateway/run.sh`。需 yq 4、Docker 與本機 kong/kong-gateway:3.10.0.0。容器斷網、不發布埠，只掛載 boxer 外掛與測試資料。見 [安裝說明](../../../../../../kong/plugins/boxer/README.md)。

POST /orders/TW 先由 jq 移除 extra，再透過 service_request 送出。上游回 201，從回應取出 SKU 查價，依地區查稅，合併成收據。測試亦移除前處理，比對原始本文，驗證 status 省略、0 與覆寫，以及 GET 併發上限 1、2。設定負例、執行結果與 mock 計數見 [證據](../../../../../../lab/b3/gateway/evidence.txt)。

## 原生代理驗證

本次以 Kong Enterprise 3.10.0.0 DB-less 執行。mock 要求原上游收到
`?native=1` 與 X-Forwarded-For，並拒收 Authorization、Cookie、X-API-Key。
兩筆 wrong binding 依序將 orders 改綁 catalog 的埠、將 Route 改成 GET 與 POST，
皆要求 500 BOXER_INVALID_CONFIG。再將外掛移至 Service，確認 POST /other 與
GET /orders/TW 原樣通過、POST /orders/TW 仍可合併，最後確認直接聚合設定回 400。

此映像的 response 階段可用 ngx.pipe。取 SKU 和合併收據均使用 jq_single 與
worker.lua。若其他映像無法啟動隔離程序，會回 502 BOXER_MAPPING，應阻止該映像
上線，改用已通過本測試的映像。原上游此時可能已寫入，請勿自動重送 POST。

## B3-06 GET 重試

在此 worktree 根目錄執行 `go -C contracts test -mod=readonly ./composition/konggen -run TestWrite -count=1`。TestWriteGatewayRetry 讀取 project 的流程與環境，用 konggen.Write 產生設定，逐位元組比對實機測試使用的 kong.yaml。

run.sh 透過 Admin API 改變查價路徑和預算，每案核對 mock 計數差。每次 POST 與查稅各一次。查價先回 503 再回 200 時，maxCalls=4 可完成收據並回 202，maxCalls=3 則阻止第二次查價並回 500 BOXER_LIMIT_EXCEEDED。Retry-After 為 11 秒（流程期限 3 秒）、400 或省略 retry 時均只查價一次。持續 503 時最多查價三次。詳見 [實測輸出](../../../../../../lab/b3/gateway/evidence.txt)。
