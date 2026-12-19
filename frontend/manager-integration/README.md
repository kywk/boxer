# B4 U1　Manager 唯讀入口

僅支援實測的 Kong Enterprise 3.10.0.0 GUI（build.sha1 為 `22ddfed3bd5a52dd5f3b65d7dc888e95158685e0`）。在映像建置階段執行下列命令，輸出必須是尚不存在、位於兩個來源目錄以外的目錄。

```sh
sh install.sh /usr/local/kong/gui /tmp/new-gui
```

將輸出整個目錄作為新映像的 `/usr/local/kong/gui`，保留原映像供回退。腳本不操作容器，不修改輸入。使用 Manager 原有的 `/__km_base__/` 替換與靜態服務。第三參數可傳入遵守下列契約、使用相對資源路徑的受信任 Editor dist。同源程式有 Manager 頁面的權限，只能安裝已審查的建置。未提供時使用內附唯讀執行計畫檢視器。B1 原型沒有握手介面，不能直接當成 dist。

## 操作與契約

從 `/[workspace/]plugins/boxer/<UUID>` 詳情或其 `/update` 頁右下角開啟。顯示 Admin API 已儲存版本，未送出的表單不會帶入。需要 HTTPS 或 localhost、現代瀏覽器，以及 Manager 的 K_CONFIG 所指定 API 允許帶工作階段的 GET。權限由 API 判斷，RBAC 關閉時無法證明使用者身分。沒有另外讀取或保存憑證，拒絕重新導向。核對工作區路徑、實例、Route、planVersion 1、SHA-256 與 updated_at。開啟前重讀，差異會阻止本次開啟，顯示新摘要供重新確認。開啟後是靜態快照。

- iframe 只有 `?instanceId=<UUID>`。雙方以 `location.origin` 為 targetOrigin，核對 event.origin、event.source、channel 和 instanceId。
- 每則訊息帶 `{channel:"boxer.manager.v1",instanceId,type}`。子頁送 `ready`，父頁單次回 `init`，同層附 `workspace,routeId,version,config:{plan,plan_hash},source:null,writable:false`。version 格式為 `updated_at/plan_hash`。
- 子頁送 `close` 或按宿主返回鍵，移除對話框並恢復焦點。切換網址會撤銷舊入口。無 YAML 來源，不推測原稿、不建立草稿、不處理寫入訊息。新版 aggregate、實際編輯與寫回另行整合。

## 驗證紀錄

| 指令 | 本次結果 |
|---|---|
| `sh smoke.sh` | 本機 3.10.0.0，Docker --network none、DB-less、RBAC off。只在新容器 POST /config 201，兩個不同 Route 的 Boxer GET 200，逐一核對 UUID、plan 與 hash。Manager 詳情頁、兩個宿主 JS、iframe HTML 與 JS 均 200。結束自動回收 |
| `node check.mjs` | Node 22 通過路由、錯誤來源／視窗／UUID／協定、錯綁、雜湊差異、唯讀及模擬 401、403 |
| `node browser.mjs` | 獨立暫存設定檔的無頭 Chrome，合成 Manager 與 API。三次 GET，版本衝突攔截、重新確認、iframe 握手、顯示 hello、返回及焦點恢復通過。可用 CHROME 指定執行檔 |

尚未在啟用 RBAC 的真實 Manager 進行瀏覽器端到端驗收。容器測試驗證 HTTP 與檔案服務，瀏覽器測試使用合成頁。勿將 probe.lua 指向既有環境。
