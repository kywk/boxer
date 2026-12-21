# D5 本機復原演練

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../README.md)。

從專案根目錄擇一執行。沿用 [managed 實驗](README.md) 的 Python 3、本機 Docker Unix socket、已快取 Go 相依套件、Kong Gateway 3.10.0.0 與 PostgreSQL 16 Alpine 映像。Hybrid 另需 OpenSSL。使用可信任的本機 Docker context，取消 DOCKER_HOST，勿帶入正式憑證。管理介面只綁本機隨機埠。

```sh
env -u GOROOT PATH="$HOME/.local/share/mise/installs/go/1.27/bin:$PATH" python3 -B lab/recovery.py
env -u GOROOT PATH="$HOME/.local/share/mise/installs/go/1.27/bin:$PATH" python3 -B lab/recovery.py --hybrid
```

只接受預設 Traditional 或完整的 `--hybrid`。沒有指定既有容器、連線字串、外部備份或自動修復的選項。每次建立獨立網路與容器，結束時依本批 ID 清理。只用 demo 的單一受管流程與 mock，預期 Kong default 工作區只有兩條 Route 和一個外掛實例。

## 還原與核對

1. 發布 v1、v2，再用 v1 建立 v3。停止 Boxer，連帶停掉發布 worker。Hybrid 同時停止 CP，確認兩個 DP 仍能服務。
2. 對本批 store 的 boxer 設計庫執行 `pg_dump -Fc`，備份只留在記憶體。以 template0 建立同一叢集的空白 recovered 庫，使用 `pg_restore --single-transaction` 還原。保留原庫與 Kong 資料庫。比對草稿與綁定、版本、發布、稽核、角色和目錄相依資料，確認三筆發布都有 ACTIVE 事件。
3. Hybrid 先啟動 CP。按還原資料唯讀核對 Route 名稱、ID、觸發條件、外掛 ID、作用範圍、啟用狀態、計畫原文及 SHA-256。限定 planVersion 1。重啟 B 後，直接探測 A、B 的摘要、回應與 mock 呼叫次數，再查一次綁定。
4. 唯一的故障注入是在核對通過後，將本批外掛設定改成 v2。預期能拒絕 v3 比對、讀回 v2，還原庫維持原樣。worker 全程保持停止。看到 PASS、cleaned 且退出碼為 0 才算通過。意外差異或缺少證據即中止，禁止直接重送。

## 外掛升降版操作手冊

- **準備**　凍結發布，保存備份、前版套件與校驗值，列出每個工作區的 Route、外掛、計畫摘要、有效授權與節點版本。先在隔離環境驗證兩版 schema、所有使用中的計畫功能及輸出。缺套件、缺相容證據或能力不支援就停止，禁止捨棄欄位或放行到原後端。
- **升版**　混版期間僅允許兩版都能執行的設定。Hybrid 先確認新 CP 可與舊 DP 同步，再換 CP，逐台移出流量並更換 DP。Traditional 共用資料庫，逐台移出、換版、重啟。每台查驗載入版本、同步狀態、正負案例、認證、摘要和後端計次，再接回流量。全數確認後才開放新能力。
- **降版**　先重新驗證發布權與相依授權，在新版引擎上以相容歷史內容建立新 revision，保留原稽核。逐節點確認已生效才逐台換回舊套件，Hybrid 最後回退 CP。若沒有相容版本或 CP/DP 無法共存，維持隔離並停止輪替。
- **告警與解封**　部分同步記 PARTIAL，缺證據記 UNKNOWN。漂移、停滯、撤權未完成或還原差異均通知平台與工作區負責人，記錄時間、節點、最後確認版本與差異，遮罩機密。隔離異常流量，勿單獨刪除外掛。逐筆核對歸屬與未完成工作，經授權後才可沿用原 deploymentId 續查。所有差異解決且逐節點驗證通過，才恢復 worker 與發布。

## 2026-12-13 台灣時間實測

Hybrid 批次 `boxer-0f9e2af1798a`，從首個容器啟動至清理約 34 秒。還原 27,141 bytes，3 筆發布、9 筆稽核，Route `df27b730-99f6-4a96-9efc-e3092ffd722e`、外掛 `3ce7a45d-10ca-4fa9-9ac7-71951ab15326`。重啟 CP 與 B 後，A、B 的 v3 摘要均為 `b07344c0da7a4681cd8da84b9194af0476b5c159ed6194e91dbc5752cc98678e`。注入 v2 後讀回漂移，未覆寫，清理完成，退出碼 0。

本次僅驗證同版重啟與離線核對。Traditional 路徑、全新節點重建、跨版輪替、切換管理服務到還原庫及執行中 worker 的漂移防護尚未實測。此結果僅涵蓋 O01 部分條件。
