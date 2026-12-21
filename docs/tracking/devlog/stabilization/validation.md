# R0–R4 穩定化驗收矩陣

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../README.md)。

[開工規格](spec-design.md) · [工作卡](tasks.md) · [交付紀錄](delivery.md) · [既有共同驗收](../composition/validation.md)

R 編號只追蹤這輪變更。每個案例依變體、目標、版本分列「通過／未通過／未驗證」。預期拒絕也須驗證拒絕原因及零副作用。跳過、缺環境或只有程式碼推論皆列未驗證。R0 以修正後的預期為準，純重構則在同一工具鏈與測資下對照前一個通過版本。

先從專案根目錄執行 [R0 反例與正例腳本](reproduction.md)，再補查各入口。

## 案例與通過條件

| 編號 | 操作 | 通過條件 |
|---|---|---|
| R0-01 | recovery 加入流程層級 `spec.onError.jq` | Kong 兩入口皆回 4，定位流程的 onError，未輸出設定。另以 Go 模擬上游失敗，仍執行處理器，回 502 與失敗節點 |
| R0-02 | body 在 customer 的 GET 增加非路徑輸入 `body` | Kong 兩入口皆回 4，指出 customer 與 inputs.body，未輸出設定。另把 customer 的 path 改為 `/customers/{body}`，inputs 僅留 `body: request.path.id`，應可產碼 |
| R0-03 | 原始 C001、合法代理圖及兩反例分別經 CLI、konggen.Write／WriteProject、server 的 `renderExport`。多流程將錯誤放在最後 | 正例輸出與基線相同。反例無部分產物或可供發布的內容，server 維持既有 target 錯誤。草稿可保留，Go 驗證不受影響 |
| R1-01 | 同時注入錯誤欄位、遺漏綁定、循環引用，另測警告、顯式零值與省略 | 第一個錯誤、欄位、行列、警告順序與基線一致 |
| R1-02 | 簡易與完整 Runtime 產碼、多端點、路由與名稱衝突 | 比對產物樹及內容。只允許 [RuntimeSources](../../../../contracts/composition/sources.go) 帶入本批異動的原始碼及相應二進位摘要變動，逐項記錄。成功案例可建置啟動，失敗保留既有產物 |
| R1-03 | 用專案及單檔入口重播 CLI 成功、檔案不存在、參數錯誤、Mock 斷言錯誤與不支援目標 | 退出碼依序為 0、1、2、3、4，固定路徑下 stdout、stderr 及參數解析與基線一致 |
| R2-01 | 每條能力規則核對目標、模式、限制邊界、正反例與未列入能力 | 驗證與產碼判定一致，未知能力不得靜默略過。無適用證據不得列為支援 |
| R2-02 | C001 用同版來源分跑 Editor WASM、CLI Mock、實機 Kong、產碼 Go | 各自符合 [TestSuite](../../../composition/examples/tests.yaml) 再互比。200、Alice、僅 P001，客戶及保單各一次，原上游零次。模擬與實收分列 |
| R2-03 | 先重現 Kong 產碼接受、Lua 拒絕的差異。更新 `contracts/composition/testdata/targets/cases.yaml` 的 `repeated`（`/test/{id}/{id}`），另以 C001 僅將 `customer.path` 改為 `/customers/{id}/{id}`，保留原 inputs | 兩例共用語意驗證仍通過，Kong 產碼分別拒絕 `endpoint.path` 與節點 `customer` 的 `path`。Go 目標仍拒絕兩例。原 C001 跨路徑共用 `{id}` 仍通過，片段內嵌的 `{id}` 不計入重複次數 |
| R3-01 | eval 重播取消、重試耗盡、分支備援、jq 超限及額度停止 | 回應、遮罩錯誤、已派送次數、相依順序一致，停止後無新增派送 |
| R3-02 | 瀏覽器重播慢速匯入被新檔取代、錯誤 YAML、儲存失敗、重開及切換 Manager 實例 | 新檔優先，錯誤原文及最後有效畫布可復原，離開警告、歷史、選取與追蹤狀態符合基線，實例不互寫 |
| R4-01 | 直接送合法與非法設定給 Kong，含循環、錯綁、超額。重跑代理及 GET 重試 | 非法設定在對應階段被拒，不派送錯誤流量。合法代理原上游一次，重試次數符合 [B3](../lab/b3/gateway/README.md) |
| R4-02 | 隔離 PostgreSQL 配控制面替身，測撤權、過期、同鍵重送、漂移、部分失敗與補償失敗 | 核對資料列、狀態、稽核及外部呼叫順序。拒絕不寫控制面，同鍵不重複套用。CP_ACCEPTED 僅代表控制面接受 |

## 重跑入口與證據

- 核心與 CLI 執行 `go -C contracts test -count=1 -cover ./...` 與 `go -C contracts vet ./...`。R3-01 加跑 `go -C contracts test -race -count=1 ./composition`。需允許本機測試監聽。
- 編輯器用 Node 22，在乾淨副本執行 `(cd frontend/b1 && npm ci && sh engine/build.sh && node --experimental-strip-types --test check.mjs && npm run build)`。不得跳過 WASM。另跑 `node --test frontend/manager-integration/check.mjs` 與 [B4 瀏覽器案例](../lab/b4/README.md)。
- 四目標比對依 [R2-02 操作說明](../lab/b2/check/README.md)執行，保留 c001.json；已涵蓋 B2 雙目標時無須重跑雙目標腳本。Gateway 使用隔離 Docker、已下載的 3.10.0.0 映像、Ruby 及 yq 4。單獨驗證雙目標可執行 `python3 lab/b2/check/run.py /absolute/path/to/boxer`（換成候選 CLI）。代理回歸另跑 `sh lab/b3/gateway/run.sh`。受管測試使用 Go 1.27 與 `BOXER_LAB_PG=postgres:16.11-alpine python3 lab/server-tests.py`，禁止接正式資料庫。若 shell 預設 Go 1.23，切換至 Go 1.27 後先確認 `go env GOROOT` 對應正確工具鏈，必要時在測試子程序中使用 `env -u GOROOT`。
- 上述既有入口提供基線，新增變體由各卡補測。逐案複製[共同驗收的 YAML 證據模板](../composition/validation.md)，填入 R 編號、變體、runId、時間與時區、提交、版本、輸入摘要、命令、預期、實際、附件、差異、結果、阻礙與重測條件。交付紀錄連回附件，禁止保存權杖或真實客戶資料。
