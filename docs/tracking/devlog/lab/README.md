# Boxer D1 隔離實驗

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../README.md)。

在專案根目錄使用 Python 3 與本機 Docker。只使用已下載的
`kong/kong-gateway:3.10.0.0` 與 `postgres:16-alpine`，不拉取映像。
每次建立獨立網路、空白資料庫、一次性 migration、兩個 Traditional
節點與使用同一 Kong 映像內 OpenResty 的計次後端。PostgreSQL 不發布連接埠。

```sh
python3 lab/smoke.py --env-only   # 只測環境，使用 request-termination
python3 lab/smoke.py              # 需要 kong/plugins/boxer 與有效 Enterprise 授權才能完整通過
python3 lab/smoke.py --hold       # 完成探測後保留環境，按 Enter 清理
```

可組合 `--env-only --hold`。若環境已有 `KONG_LICENSE_DATA` 便傳入 Kong，
勿將授權寫進檔案或日誌。Admin API 未開啟驗證，限可信任的本機使用。
輸出的連接埠對照表左側為容器埠，右側為 127.0.0.1 隨機埠。
8000 為代理、8001 為管理 API、8002 為 Manager、8080 為 mock。
B 重啟後以最新一列為準。保留期間可查看 `/hello`、`/control` 與 mock 的 `/count`。
正常結束、失敗、Ctrl+C 或 SIGTERM 會依本次 ID 移除容器、匿名卷與網路。
若強制終止，先以輸出的完整批次名稱核對，再逐一清理，勿清除共用資源。

```sh
# run 設為本次輸出的 boxer-xxxxxxxxxxxx
docker network inspect "${run:?}"
docker rm -fv "$run-b" "$run-a" "$run-migration" "$run-mock" "$run-db"
docker network rm "$run"
```

## 驗收範圍

- 建立 lab-a、lab-b，各有名為 hello 的 Route，以不同路徑避開代理衝突。
  兩邊用對方的 Route ID 讀取均應為 404。只在 lab-a 的無 Service 專屬
  `/hello` 綁定外掛，lab-b 的 `/control` 一律走計次後端。
  若建立第一個工作區因授權收到 403，改在 default 測兩條不同名稱路由，
  輸出 SKIP。此時完整模式在探測後以非零結束，環境模式可單獨通過。
- 完整模式唯讀掛載外掛，兩節點檢查 schema，記錄欄位型別和 referenceable。
  `config.plan` 使用 smoke.py 的 PLAN 原字串，UTF-8 共 103 bytes，
  `config.plan_hash` 為 `0358f6cd96e5bb81b91b5e7149102cd951634d119e7db1b8da909264f178bec3`。
  讀回實例核對路由、啟用狀態、原文與摘要。第二版在回應加入 revision 以辨識舊值。
- 每次直接探測各節點，固定回應不增加計數，對照路由每次增加一次。
  日誌使用執行端 UTC 時間。停掉 B 後更新 A，再啟動 B。這只測 Traditional
  重啟收斂，未模擬 Hybrid DP 斷線仍持續服務。回應一致仍缺受保護的
  執行版本與摘要證據，發布狀態維持 UNKNOWN。

## 2026-12-13 台灣時間實測

批次 `boxer-ec98c8ce8a0d`，環境模式，18:22:12–18:22:41 UTC（12 月 12 日）。
Kong 3.10.0.0，traditional_compatible，初始啟用實例清單為空，
僅測試單一 Route 的 request-termination，未驗證與認證、限流外掛的順序。

| 項目 | 實測結果 |
| --- | --- |
| 授權與隔離 | 無授權輸入，GET /licenses 為空，GET /workspaces 只有 default。POST /workspaces 回 403 Enterprise license missing or expired。跨工作區未驗證 |
| 節點 | A 4eae8265-54c7-4b71-a759-ad48545ad8a6，B 2d5ee26d-c3ee-403a-8804-c7c98f4ab929，重啟後 B 變為 46d4cd0a-33cc-4077-8eb0-962730f5d31f |
| 設定與代理 | 實例 644444be-b058-4b86-86f4-36a595959065 讀回一致。兩節點皆回 200 與 {"ok":true}，B 停機時 A 回第二版，B 重啟後兩邊皆為第二版。固定路由零轉送，對照增量依序 2、1、2。已清理 |
| Manager 與權限 | Manager 根頁 200，admin_gui_auth 未設，enforce_rbac 為 off。可列出 admin、read-only、super-admin。未證實 GUI 串接、深層連結、SSO 或權限強制執行 |
| 外掛與能力限制 | GET /schemas/plugins/boxer 回 404，GET /vaults 200 且清單為空。僅離線核對計畫摘要。boxer 讀回、設定大小上限、Vault 解析與 Lua 表達式均未驗證，不開放動態 Lua |

### 有授權及 Boxer UI 後的 K02 查核

1. 將 IdP 群組對應到工作區與 Boxer 角色，未映射者拒絕。讀取身分只允許指定
   工作區的 Route 與外掛查詢，發布身分另限受管實例寫入。以跨區讀取及唯讀身分寫入驗證拒絕。
2. 從 Manager 傳入工作區、Route、實例 ID，由 Server 重新授權。
   若無深層連結，從 Boxer 首頁選工作區，搜尋 hello，核對 Route 與實例 ID 和本批輸出一致。
3. 切到另一工作區再開舊連結及搜尋原 ID，均不得取得原流程。上述 UI 流程尚未實測。

## 受管端點整合測試

以 Go 1.27、Python 3 與上述本機 Docker 映像在儲存庫根目錄執行以下指令。

```sh
python3 -B lab/managed.py
```

測試自行建置管理服務、啟動兩個 Traditional 節點及分離的 PostgreSQL 資料庫。使用 loopback 隨機埠和合成資料，測試草稿衝突、冪等發布、兩個 Gateway 呼叫、節點生效、回滾及管理服務停止後的結果。可加 `--hold` 使用本機 8081 埠並在回滾後暫停，供前端連入，按 Enter 後繼續測試與清理。

本案例使用顯式開發模式、預設 Kong 工作區與模擬後端，無法證明企業工作區隔離、正式身分授權及 Hybrid 行為。只在隔離開發機執行。

瀏覽器驗收可在上述 `--hold` 暫停期間，於 frontend 啟動 `npm run dev -- --host 127.0.0.1 --port 5173 --strictPort`。在可解析 Playwright 且已安裝 Chromium、WebKit 的環境執行 `node lab/editor.cjs`。測試會檢查原生表單高度、開啟 Overview、模擬與預覽，不會按下確認發布。

若 8081 已使用，請在啟動實驗與 Vite 的兩個終端同時指定相同的 BOXER_LAB_PORT，例如 19471。遇到節點尚未同步時，測試最多對原作業發出兩次 reconcile 查證，仍未生效則驗收失敗。

## Hybrid 雙節點演練

執行 `python3 -B lab/hybrid.py`，需本機有 OpenSSL。測試建立只用一天的暫時共用叢集憑證，透過唯讀掛載連接一個控制平面與兩個資料平面。兩個 DP 都取得第一版後，停止 B 並修改設定，驗證 A 的新結果與 B 重啟後的同步。最後關閉 CP，檢查兩個 DP 仍可回應。此案例使用固定回應，不涵蓋工作區授權或受管發布。部署參數依 [Kong Hybrid 設定](https://developer.konghq.com/gateway/configuration/)。

## 整合測試入口

- `python3 -B lab/server-tests.py` 使用拋棄式 PostgreSQL 執行管理服務測試，包含模擬的 OIDC 與 Kong 管理介面。
- `python3 -B lab/managed.py --programs` 在 B01／P01 基礎上發布串行、平行、條件與逐項處理四組草稿，將控制平面的實際計畫送入 Go Handler，並以相同輸入比對前端模擬及兩個 Kong 節點。需先在 frontend 安裝鎖定依賴。僅 Go 測試程序會把入口替換成同一組測試服務的本機對映埠。

使用 `python3 -B lab/managed.py --hybrid` 將管理 API 發往 CP，發布、重發與回滾均核對兩個 DP。最後同時停止管理服務與 CP，從兩個 DP 再呼叫已發布端點。可搭配 `--programs`。

## 小規模效能基線

`python3 -B lab/managed.py --benchmark` 只向這次建立的隔離環境發送測試請求。依序量測一般 Route、單次呼叫、兩次串行、十次平行與額外延遲 75 ms 的後端。每組 60 次、並行 4，驗證 HTTP 回應與後端呼叫數，輸出吞吐量、p50／p95／p99 及結束時節點資源快照。此樣本供開發版回歸比較，無法推估正式環境容量或資源峰值。
