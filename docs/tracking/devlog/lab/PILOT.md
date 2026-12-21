# D6 單一工作區受管端點演練

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../README.md)。

在專案根目錄執行 `python3 -B lab/pilot.py`。需要本機 Docker、已快取的
`kong/kong-gateway:3.10.0.0`、`postgres:16-alpine`、Go 模組與
`~/.local/share/mise/installs/go/1.27/bin/go`。腳本移除 GOROOT 後編譯本工作樹的 server。

沿用 managed.run 和 smoke.environment。每次建立獨立網路、兩個 Traditional 節點、
mock 與分開的 Kong、Boxer 資料庫。只使用開發工作區 demo（對應隔離 Kong 的預設工作區）和
隨機 loopback 連接埠。結束時停止管理服務並移除本次容器、磁碟區、網路及暫存執行檔。
以最後的 `D6 Traditional pilot passed` 和結束碼 0 判定成功。

## 驗收與判讀

1. 發布客戶總覽。從工作區的 `GET /deployments/{deploymentId}` 核對操作、版本、
   計畫雜湊與觀測時間。節點 1、2 分別對應 a、b，兩者都要回報 MATCH、200 與相同雜湊。
2. 對流程 `POST /disable`，帶入目前的 expectedActiveRevision 和新的 Idempotency-Key。
   要求 DISABLED、兩筆 ISOLATED、404 且無計畫雜湊。另直接請求兩個代理，
   確認是 Kong 未匹配 Route 的 404，沒有上游或快取標頭，每次 mock 增量都是 0。
   這項檢查涵蓋停用確認後的請求，不保證傳播期間已無在途流量。
3. 從 `GET /flows/{flowId}` 確認 activeRevision 為 null、disabledRevision 為原版本。
   用原版本作為 sourceRevision 呼叫流程的 `/validate`，再以新 planHash、
   `expectedActiveRevision: null` 和新鍵送到 `/deployments`。要求新版本 ACTIVE、
   兩節點 MATCH、回應內容正確且各呼叫 mock 兩次。
4. 只在本次 Kong 將受管 Route 的 regex_priority 改成 1。查詢流程應得到
   `bindingStatus=UNKNOWN`、`controlPlaneDrift=DRIFTED`。再次發布雖回 202，
   作業必須停在 UNKNOWN 且沒有節點觀測。比對 Route 和外掛保留原狀，
   後續停用須回 409。停止管理服務後仍須能從兩節點取得原回應。

正常同步若出現 PARTIAL 或 UNKNOWN 且已有節點證據，只對原作業呼叫
`/reconcile`，最多兩次。漂移時停止寫入，保留作業 ID、最後確認版本與外部修改紀錄，
由負責人核對差異再決定是否還原並對原作業重新同步。演練直接銷毀隔離環境，
不對外部資源做回復。本項未涵蓋 Hybrid、正式認證、正式工作區或 O02 負載門檻。

## 2026-12-13 實測（台灣時間）

首次基準發布遇到 b 回 503，停在 PARTIAL，清理後補上有限次重新同步。
完整演練 `boxer-60eb08be8a08` 於 02:54:07 清理完畢，結束碼 0。

| 操作與作業 ID | 首次觀測 a / b | 同一作業重新同步後 |
| --- | --- | --- |
| 停用 v1 `f6a48b67-5d0d-476c-9caa-c3cf6c8a3ceb` | ISOLATED 404 / STALE 200 | 雙節點 ISOLATED 404，直接請求各增加 0 次 mock 呼叫 |
| 恢復 v2 `36bc8819-838e-4114-8ec4-8601e016c56c` | MATCH 200 / UNKNOWN 404 | 雙節點 MATCH 200，雜湊前綴均為 `63eec0cb3b08` |
| 漂移後嘗試 v3 `8e9ded41-1801-4d65-94dc-c0cac484bebb` | UNKNOWN，無節點觀測 | 未重試，Route 與外掛未變，停用回 409 |

停止 Boxer 後兩節點仍回傳 v2。停用初期 b 仍回 200，維運時必須等到兩節點都確認隔離。
