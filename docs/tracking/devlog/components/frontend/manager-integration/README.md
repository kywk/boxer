# 前一階段唯讀驗證紀錄

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../../../README.md)。

| 指令 | 本次結果 |
|---|---|
| `sh smoke.sh` | 本機 3.10.0.0，Docker --network none、DB-less、RBAC off。只在新容器 POST /config 201，兩個不同 Route 的 Boxer GET 200，逐一核對 UUID、plan 與 hash。Manager 詳情頁、兩個宿主 JS、iframe HTML 與 JS 均 200。結束自動回收 |
| `node check.mjs` | Node 22 通過路由、錯誤來源／視窗／UUID／協定、錯綁、雜湊差異、唯讀及模擬 401、403 |
| `node browser.mjs` | 獨立暫存設定檔的無頭 Chrome，合成 Manager 與 API。三次 GET，版本衝突攔截、重新確認、iframe 握手、顯示 hello、返回及焦點恢復通過。可用 CHROME 指定執行檔 |

尚未在啟用 RBAC 的真實 Manager 進行瀏覽器端到端驗收。容器測試驗證 HTTP 與檔案服務，瀏覽器測試使用合成頁。勿將 probe.lua 指向既有環境。
