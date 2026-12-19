# boxer-jq 0.1.0

獨立 HTTP 本文外掛。將本目錄唯讀掛載到 `/opt/kong/plugins/boxer-jq`，設定
`KONG_LUA_PACKAGE_PATH='/opt/?.lua;;'` 與 `KONG_PLUGINS=bundled,boxer-jq`，
重啟 Kong。無須 Boxer、企業 jq 或外部服務。移除前先刪除實例，再還原環境變數及掛載。

實測映像為 Linux `kong/kong-gateway:3.10.0.0` 無授權模式。需 ngx.pipe、
/usr/bin/prlimit、/usr/local/bin/luajit、libseccomp.so.2 與符合 worker.lua
宣告的 /usr/local/kong/lib/libjq.so.1。其他映像須自行供應並核對 jv ABI，
缺少原生執行環境時符合條件的轉換會失敗。未驗 OSS 映像或企業 jq 行為相容性。

在 Route 的 plugins 陣列加入以下項目即可測試。欄位及預設值依 B1 讀回的 schema。

```yaml
- name: boxer-jq
  config:
    request_jq_program: '.trace += ["req"]'
    request_if_media_type: [application/json]
    request_jq_program_options: {compact_output: true}
    response_jq_program: '.trace += ["res"]'
    response_if_media_type: [application/json]
    response_if_status_code: [200]
    response_jq_program_options: {sort_keys: true}
```

- 兩方向可單獨設定。省略程式、空本文、媒體類型不符或回應狀態不符時保留原文。媒體類型預設 application/json，設定請用小寫，忽略本文標頭的參數。回應預設只處理 200，略過 HEAD、204、304 與非上游回應。
- 五個布林選項只有 compact_output 預設開啟。關閉時縮排兩格。ascii_output 跳脫非 ASCII，sort_keys 排序物件鍵。每筆結尾加 LF，raw_output 直接輸出字串，join_output 同時啟用 raw 並取消 LF。零筆為空本文。保留媒體類型，多筆或原始字串可能不再是單一 JSON。
- 優先序 1000，access 改請求、response 改回應。使用 Kong 完整緩衝，包含只設定請求的路由。256 KiB 輸入檢查發生在取得本文後，無法限制先前的緩衝。只驗 HTTP/1.1 Route。未驗串流、HTTP/2、其他綁定、外掛共存或排序。符合條件的壓縮本文拒絕處理。
- 程式最多 4096 bytes。schema 保守拒絕變數、反斜線、註解、模組、環境、額外輸入與部分迴圈等，字串或鍵名也可能被拒。完整語法在處理本文時才編譯。JSON 解析依 libjq，未保證嚴格 RFC 驗證。
- 每次轉換啟動獨立 LuaJIT，僅傳 LANG=C，程式和本文經 stdin 傳入。讀完後先套用 seccomp 系統呼叫允許清單再初始化 libjq，禁止開檔、讀取及建立連線。安裝失敗即停止。每 worker 最多同時四次，子程序位址空間 128 MiB、CPU 與 alarm 各一秒，最多 64 筆及 256 KiB 輸出。每次重新編譯，有程序啟動成本，未做壓測或完整安全稽核。
- 請求 JSON 解析錯誤回 400，讀取失敗或過大 413，編碼不支援 415，併發超限 503，其他執行錯誤 500，皆不轉送。回應轉換失敗回 502。

## R1 驗證

在儲存庫根目錄執行 `sh kong/tests/boxer-jq/run.sh`。本機無網路、無發布埠、DB-less 單 worker 測試通過。
上游回送本文並計數，雙向 trace 依序只追加 req、res 各一次。
涵蓋 charset、媒體不符、200/201/204/404、五種選項、空本文、零筆、多筆、null、Unicode、
無效 JSON、語法錯誤、受限程式與超限。耗時請求被中止前並行請求已回 200。
大整數 9007199254740993 原樣輸出保留，但 9007199254740992 加一仍為原值，識別碼建議使用字串。
