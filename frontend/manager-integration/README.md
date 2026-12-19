# B4 U1　Manager 與共用 Editor

適用於 Kong Enterprise 3.10.0.0 GUI，安裝程式會檢查 build.sha1 與入口。從本目錄建置並指定共用 Editor，輸出路徑須尚未存在。

```sh
(cd ../b1 && npm ci && npm run build)
sh install.sh /usr/local/kong/gui /tmp/new-gui ../b1/dist
```

將輸出目錄放入新映像的 `/usr/local/kong/gui`，保留原映像供回退。省略第三參數會安裝唯讀預覽器。僅安裝已審查的同源程式。

## 操作與限制

從 `/[workspace/]plugins/boxer/<UUID>` 詳情或其 `/update` 頁右下角開啟。以已儲存的實例與 Route 為準，未送出的 Manager 表單不會帶入。儲存後請重新載入原表單，避免送出過期資料。

- 入口與開啟時各讀一次。舊 plan 驗證 SHA-256 與 planVersion 1，保持唯讀。aggregate 依 [B2](../../lab/b2/gateway/kong.yaml) 核對 Route、服務與四節點，還原 Composition 並核對 YAML 往返。無法完整對應時只顯示與匯出 JSON。
- 編輯器中的儲存只更新頁面記憶體。返回後在同頁、同版本重開可接續，重新整理或離開頁面前請匯出。選「預覽差異」再按儲存並確認才送出。只有 compose.jq 和 result.status 可送審，其餘變更請匯出。服務、路由、版面與註解不隨編輯更新。
- **目前 B2 Lua 僅接受固定圖**，即使有條件寫入介面，改圖也可能被 Schema 拒絕。一般 DB-less 或缺少安全回寫能力的環境走匯出流程。禁止以 /config 取代整份設定。

## Manager API 契約

使用 HTTPS 或 localhost 與 K_CONFIG 指定的 API，沿用已授權工作階段，拒絕重新導向。瀏覽器不取得管理權杖。需允許 GET 工作區下的 plugins/:id 與 routes/:id。iframe URL 只有 instanceId，雙向訊息核對同源、視窗、boxer.manager.v1 和實例。ready → init 後，draft 與 save 必須符合版本，宿主處理確認、儲存與返回。

寫入需 RBAC 為 on，且受信任的授權 API 對 plugin GET 回傳強 ETag 與 `Boxer-Write: conditional-patch`。這是整合契約，未假設 Kong 原生提供。跨來源需允許指定 Manager 來源、工作階段、PATCH 和 If-Match，並公開這兩個回應標頭。API 必須驗證權限、防範 CSRF、原子核對涵蓋實例和 Route 的 If-Match，衝突回 409 或 412。無此保證時不得宣告能力。

宿主比對完整 plugin、Route 與 ETag，僅對同一實例 PATCH config，成功後重新 GET 核對設定、其他欄位及 Route。拒絕或結果不明時停止送出，請匯出後返回重讀。

`cd ../b1 && node --experimental-strip-types manager/check.mjs` 以實際 B2 設定及模擬 API 測 A 儲存重讀、B 取消、衝突與匯出。尚未在真實授權環境驗收寫入。

## 前一階段唯讀驗證紀錄

| 指令 | 本次結果 |
|---|---|
| `sh smoke.sh` | 本機 3.10.0.0，Docker --network none、DB-less、RBAC off。只在新容器 POST /config 201，兩個不同 Route 的 Boxer GET 200，逐一核對 UUID、plan 與 hash。Manager 詳情頁、兩個宿主 JS、iframe HTML 與 JS 均 200。結束自動回收 |
| `node check.mjs` | Node 22 通過路由、錯誤來源／視窗／UUID／協定、錯綁、雜湊差異、唯讀及模擬 401、403 |
| `node browser.mjs` | 獨立暫存設定檔的無頭 Chrome，合成 Manager 與 API。三次 GET，版本衝突攔截、重新確認、iframe 握手、顯示 hello、返回及焦點恢復通過。可用 CHROME 指定執行檔 |

尚未在啟用 RBAC 的真實 Manager 進行瀏覽器端到端驗收。容器測試驗證 HTTP 與檔案服務，瀏覽器測試使用合成頁。勿將 probe.lua 指向既有環境。
