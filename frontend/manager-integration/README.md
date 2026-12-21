# F5-01　選配 Manager 受管全頁入口

先停用同目標的實驗寫入入口。準備原始 GUI、含 ManagedEditor 的 F4 Editor 靜態建置，以及同源的登入服務和 `/api/v2/workspaces`。請在本目錄執行，輸出目錄必須尚未存在。

```sh
sh install.sh "${GUI:?}" "${NEW_GUI:?}" "${EDITOR_DIST:?}" --managed default w1 t1
```

最後三項依序為 Manager workspace（OSS 固定為 `default`）、受管 workspaceId、targetId，請替換成同一環境的核准對應。每份 GUI 限一組，識別碼限英數、底線和連字號。沿用 install.sh 的 OSS 3.9.1、Enterprise 3.10.0.0 build.sha1 與入口配對檢查，未知版本拒絕產生新 GUI。停用時換回原始 GUI，保留獨立 Editor。

部署新 GUI 後，從 Plugins 或 Route 進入 Boxer 詳情或編輯頁，按「全頁開啟 Boxer 受管編輯器」。Manager 透過既有 K_CONFIG 讀取已儲存的 Route 綁定，忽略未送出的表單。Editor 以 `?mode=managed&from=manager&workspaceId=…&targetId=…&instanceId=…&routeId=…` 重新驗證身分、實例與能力。受管入口不接收 iframe 訊息，v2 拒絕時不回退到 demo PATCH。Editor 在新分頁開啟。確認作業已達 ACTIVE 後，按「關閉並返回原實例」。Manager 原頁重新取得焦點時會重讀綁定。

以 Node 22.18 以上執行 `node managed-check.mjs` 驗證延遲回應、新分頁返回與 v2 草稿隔離。各 GUI build 仍須依 [V10](../../docs/composition/distribution/validation.md) 實機驗收。

## B4 U1　舊版實驗宿主（未指定 --managed）

本機 Kong OSS 3.9.1 請依[驗收環境說明](../../lab/oss/README.md)安裝。此版本使用無 workspace 前綴的 API 和 /edit 頁面。只有支援條件寫入、通過驗證且額外宣告 `Boxer-Flow: v1` 的 aggregate 實例可以編輯分支、合併及對應。其餘宿主沿用下方的欄位限制。

適用於 Kong Enterprise 3.10.0.0 GUI，安裝程式會檢查 build.sha1 與入口。從本目錄使用[離線部署流程](../../docs/composition/deployment.md)已校驗的 UI 套件。將 `prefix` 設為實際安裝父目錄，宿主腳本與 UI 須來自同一版原始碼，輸出路徑須尚未存在。

```sh
web="${prefix:?請先設定安裝父目錄}/boxer-manager-ui-rc1/web"
test -s "$web/engine/boxer.wasm" && test -s "$web/engine/worker.js" &&
  sh install.sh /usr/local/kong/gui /tmp/new-gui "$web"
```

若從原始碼建置，請在具備 Go、npm 快取的隔離副本執行以下指令。保留 `contracts`、`frontend/b1` 與 `frontend/manager-integration` 的相對位置。Vite 只複製既有的引擎檔案，須先建置 WASM 與配套的 worker。

```sh
(
  set -eu
  cd ../b1
  export GOWORK=off GOTOOLCHAIN=local GOPROXY=off GONOPROXY=none GOSUMDB=off CGO_ENABLED=0
  export npm_config_offline=true
  npm ci --offline --no-audit --no-fund --engine-strict
  GOFLAGS='-mod=readonly -buildvcs=false' sh engine/build.sh
  npm run build -- --base=./
  test -s dist/engine/boxer.wasm
  test -s dist/engine/worker.js
) && sh install.sh /usr/local/kong/gui /tmp/new-gui ../b1/dist
```

將輸出目錄放入新映像的 `/usr/local/kong/gui`，保留原映像供回退。省略第三參數會安裝唯讀預覽器。僅安裝已審查的同源程式。

## 操作與限制

從 `/[workspace/]plugins/boxer/<UUID>` 詳情或其 `/update` 頁右下角開啟。以已儲存的實例與 Route 為準，未送出的 Manager 表單不會帶入。儲存後請重新載入原表單，避免送出過期資料。

- 入口與開啟時各讀一次。舊 plan 驗證 SHA-256 與 planVersion 1，保持唯讀。Route 綁定的 aggregate 與 proxy 依 [Kong 圖契約](../../kong/plugins/boxer/graph.lua) 和 [路徑產生規則](../../contracts/composition/konggen/write.go) 核對。支援 call、jq、service_request、response、after 與執行上限。保留節點順序與省略欄位，以原服務表核對 Composition YAML 往返。服務網址不寫入 Composition，部署時需另備 Environment。
- 無法無損還原的圖僅顯示與匯出原設定 JSON。綁定不符或無權讀取時停止。Service 層級的外掛不在此入口範圍內。proxy 的上游 Service 不在現有條件寫入契約內，只提供草稿、預覽與匯出，不保證線上 Service 與設定相符。
- 草稿保存在頁面記憶體，同頁同版本重開可接續。匯出保留當前草稿文字，包括未通過驗證的修改。選「預覽差異」後，未宣告 Boxer-Flow 的 aggregate 僅允許修改既有 jq 節點的 jq 與 response 節點的 status。宿主會再次比對並要求確認。其他圖或綁定變更只能匯出，版面與註解不回寫。jq 語法與執行政策仍須由伺服器驗證。
- DB-less 或缺少安全寫入能力時僅匯出。禁止以 /config 取代整份設定。

## Manager API 契約

使用 HTTPS 或 localhost 與 K_CONFIG 指定的 API，沿用已授權工作階段，拒絕重新導向。瀏覽器不取得管理權杖。需允許 GET 工作區下的 plugins/:id 與 routes/:id。iframe URL 只有 instanceId，雙向訊息核對同源、視窗、boxer.manager.v1 和實例。ready → init 後，draft 與 save 必須符合版本，宿主處理確認、儲存與返回。

寫入需 RBAC 為 on，且受信任的授權 API 對 plugin GET 回傳強 ETag 與 `Boxer-Write: conditional-patch`。這是整合契約，未假設 Kong 原生提供。跨來源需允許指定 Manager 來源、工作階段、PATCH 和 If-Match，並公開這兩個回應標頭。API 必須驗證權限、防範 CSRF、原子核對涵蓋實例和 Route 的 If-Match，衝突回 409 或 412。無此保證時不得宣告能力。

宿主比對完整 plugin、Route 與 ETag，僅對同一實例 PATCH config，成功後重新 GET 核對設定、其他欄位及 Route。拒絕或結果不明時停止送出，請匯出後返回重讀。

`cd ../b1 && node --experimental-strip-types manager/check.mjs` 以 B2、B3 產物與模擬 API 測動態圖、proxy 往返、A 儲存重讀、B 隔離、越權攔截與衝突。尚未在真實授權環境驗收寫入。

## 前一階段唯讀驗證紀錄

| 指令 | 本次結果 |
|---|---|
| `sh smoke.sh` | 本機 3.10.0.0，Docker --network none、DB-less、RBAC off。只在新容器 POST /config 201，兩個不同 Route 的 Boxer GET 200，逐一核對 UUID、plan 與 hash。Manager 詳情頁、兩個宿主 JS、iframe HTML 與 JS 均 200。結束自動回收 |
| `node check.mjs` | Node 22 通過路由、錯誤來源／視窗／UUID／協定、錯綁、雜湊差異、唯讀及模擬 401、403 |
| `node browser.mjs` | 獨立暫存設定檔的無頭 Chrome，合成 Manager 與 API。三次 GET，版本衝突攔截、重新確認、iframe 握手、顯示 hello、返回及焦點恢復通過。可用 CHROME 指定執行檔 |

尚未在啟用 RBAC 的真實 Manager 進行瀏覽器端到端驗收。容器測試驗證 HTTP 與檔案服務，瀏覽器測試使用合成頁。勿將 probe.lua 指向既有環境。
