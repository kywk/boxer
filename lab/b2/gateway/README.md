# B2-03 Kong 直接聚合

在專案根目錄執行 `sh lab/b2/gateway/run.sh`，也可在後面指定新產生的 sandbox `kong.yaml`。需要 yq 4、Docker 及本機既有的 kong/kong-gateway:3.10.0.0。只使用已審查的測試檔案。容器斷網、唯讀掛載、不發布連接埠，結束自動移除。

本目錄的 kong.yaml、dependencies.yaml 來自 CLI 版本 a40f264 的 konggen.Write 及 docs/composition/examples 內的 composition.yaml、environment.yaml。原始 Route 的 `~^/customers/[^/]+/overview$` 在 Kong 3.10 POST /config 得到 400，要求正規表示式以 `~/` 開頭。實驗副本已移除該 `^`，外掛仍比對完整原始路徑。請在 CLI 整合後用新產物重跑。

[test.lua](test.lua) 先確認未授權的 sandbox URL 會被拒絕，再將兩個 URL 換成容器內 loopback，驗證無 Service 的 Route 可以載入。接著加掛計數用原上游並跑負例與一次 C001。模擬服務驗證 GET、實際路徑及未轉送 Authorization、Cookie、X-API-Key。客戶延遲 40 ms、保單延遲 10 ms。[實測紀錄](evidence.txt) 由斷言核對並行、完成順序、呼叫次數、狀態碼、Content-Type 及回應欄位。

## 信任邊界

- 僅支援範例的四個節點、順序、引用、jq 原文（含換行）、200 JSON 回應與 GET。id 限 1–256 個英數字、底線、波浪號或連字號。上游必須回傳對應的字串 id、字串 name、items 陣列及各項字串 id 與布林 active。
- 維運端獨立設定 `BOXER_AGGREGATE_SERVICES` 為兩個服務名稱到完整 origin 的 JSON 物件，並以 `KONG_NGINX_MAIN_ENV=BOXER_AGGREGATE_SERVICES` 傳給 worker。見 run.sh。只接受 HTTPS 或 127.0.0.1 HTTP。缺少白名單、夾帶帳密、路徑或查詢參數皆拒絕。部署端仍須限制 DNS、對外連線與 Admin API 存取，禁止將機密寫進宣告檔。
- 兩次呼叫共用 3 秒期限，沿用 plan 的讀取上限與 TLS 驗證。libjq FFI 僅在此映像實測，無 CPU 隔離，只編譯內建固定程式。未驗證其他 ABI 或實際外部 HTTPS 服務。
