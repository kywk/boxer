# Kong OSS 與 Boxer Editor 本機驗收

使用 Kong 3.9.1、PostgreSQL 16、Node 22。管理入口為 [Kong Manager](http://127.0.0.1:39102/plugins)，帳號 `boxer`，在驗收目錄執行 `sed -n 's/^EDITOR_PASSWORD=//p' .env` 取得密碼。請使用 127.0.0.1，服務會比對 Host 和 Origin。

從 Plugins 開啟綁定 customer-overview 的 boxer 實例，點右下角「全螢幕開啟 Editor」。切到 Split，將 result 的 status 從 200 改成 201，按「預覽差異」→「儲存至此實例…」並確認。到[驗收頁](http://127.0.0.1:39100/demo)查詢 C001，應收到 201，測完可改回 200。請勿使用 Manager 原生 Save。返回後重新整理以取得最新資料。

此環境允許 aggregate 新增、修改及移除 branch、switch、merge，並修改既有 jq 與 response 的輸入、jq 程式及回應狀態碼。HTTP 呼叫設定與服務綁定固定。proxy 僅預覽和匯出。一般 Manager 寫入均關閉。編輯器內測試使用 Mock，儲存後才會改變實際代理行為。模擬訂單不入庫。

## 驗收條件分流

開啟 [offer-selection](http://127.0.0.1:39102/plugins/boxer/892c86f5-fef1-45fe-acf4-5ffb1db7f0d5/edit)，按「全螢幕開啟 Editor」。選擇節點可編輯，從「＋ 流程控制」可新增。畫布由左至右顯示資料相依，虛線代表條件選取的來源。

1. `isVip` 用 If / Else 比對等級。True 選取 `vip.body`，False 才執行 `byTier`。簡易條件可加 AND 或 OR，產生後按「套用 jq」。
2. `byTier` 用 Switch 比對 business、member，Default 取 `standard.body`。在「執行測試」選 vip、business、member、guest 或清空案例一次驗證四種等級。
3. `combine` 用 Merge 將等級與選中的優惠組成物件。若把所有 API 都接到 Merge 或判斷式的輸入，就會要求每個 API 都執行。僅需單一路徑時請接條件節點的輸出。
4. 在驗收頁切換四個等級，預設折扣百分比分別是 25、15、10、0。儲存會先核對變更與版本，既有草稿請在重新整理前匯出。

## 從隔離副本啟動

在新的 ~/workspace/tests/boxer/ 子目錄準備 ui/，內含相同版本的 contracts、frontend/b1、frontend/manager-integration、kong 與 lab/oss。依 [Editor 建置說明](../../frontend/manager-integration/README.md) 在副本建置 WASM 與相對路徑的 dist。建置與測試的快取、TMPDIR 也放在該驗收目錄內。從驗收目錄執行以下指令。初次匯入僅適用空白專用資料庫。

```sh
docker build -t boxer-local/kong-oss:3.9.1-0.6.0 -f ui/kong/Dockerfile.oss ui/kong/plugins
id=$(docker create boxer-local/kong-oss:3.9.1-0.6.0)
docker cp "$id:/usr/local/kong/gui" original
docker rm "$id"
sh ui/lab/oss/stage.sh
docker compose run --rm init
docker compose up -d --wait
node --env-file=.env ui/lab/oss/manager-read.mjs
node --env-file=.env --experimental-strip-types ui/lab/oss/verify-flow.mjs
node --env-file=.env --experimental-strip-types ui/lab/oss/verify.mjs
```

`manager-read.mjs` 檢查從 Plugins 與 Route 進入時的設定是否一致，並確認錯誤綁定和經 Route 修改均遭拒。`verify-flow.mjs` 比對四次請求前後的上游計數，需避免並行流量。加上 `--write` 會暫改條件、插入節點並還原。`verify.mjs` 會暫改客戶概覽 jq 與狀態碼並還原。寫入測試僅在無人使用的初始環境執行。後續啟停使用 `docker compose down` 和 `docker compose up -d --wait`，保留 docker/postgres 與 .env。請勿重新匯入範例覆蓋編輯成果。

## 寫入邊界

僅限本機單人驗收。Manager 與 Admin API 都監聽容器內 loopback，只有一個具 Basic 驗證的 Node 服務接受實例修改。它鎖定寫入、比對 Plugin 與 Route 快照的 ETag，限制欄位，另用隔離的 LuaJIT worker 編譯 jq。編譯通過不保證執行結果正確。上游寫入結果不明時暫停回寫，先重讀設定並確認沒有未完成的寫入，再執行 `docker compose restart manager`。

此併發保護要求所有寫入經過同一處理程序，不涵蓋直接操作資料庫、容器內 Admin API 或多副本。未提供多人 RBAC、TLS 或正式環境稽核。
