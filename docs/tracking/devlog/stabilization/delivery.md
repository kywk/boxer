# 穩定化交付紀錄

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../README.md)。

[規格](spec-design.md) · [批次](implementation-plan.md) · [工作卡](tasks.md) · [驗收](validation.md) · [B7 原始紀錄](../composition/delivery.md)

## 2026-12-20　分批整合

程式版本 `11f4f07`，比較基線 `a44b396`。五批共 13 張卡，含 R2 發現後獨立處理的重複路徑參數。下列版本可用於逐批比對或重建。需要回復時先隔離受影響流程，不得重發已知會漏掉欄位的舊產物。

| 批次 | 比較點 → 整合版本 | 交付結果與證據 |
|---|---|---|
| R0-01～03 | `a44b396` → `546ebee` | [兩反例](reproduction.md)從誤接受改為退出碼 4。保留合法路徑參數，驗證多流程拒絕及受管預覽零寫入 |
| R1-01～03 | `546ebee` → `0c7d568` | 拆分流程、節點與圖驗證，分開 Go 專案規劃與寫檔。CLI 五種退出碼與標準輸出、標準錯誤對照一致。產碼器單卡的簡易及完整 Runtime 產物比對一致 |
| R2-01～03 | `0c7d568` → `970d17a` → `9aff5f6` | [能力清單](../../../../contracts/composition/testdata/targets/cases.yaml)最終 29 筆。重複參數在純重構後獨立修正。C001 通過[四目標對照](../lab/b2/check/README.md) |
| R3-01～02 | `9aff5f6` → `d8ad908` | 拆分輸入解析、呼叫復原及 jq。Vue 檔案、選取與示範追蹤各自管理狀態。Go 競態檢查通過，[Chrome 七案](../lab/b1/browser/README.md)零錯誤 |
| R4-01～02 | `d8ad908` → `3219db4` → `11f4f07` | 先整合特徵測試，再拆分 Lua 圖編譯、發布交易與路由套用。核對 9 處 SQL 及參數順序。詳細環境見下節 |

### 安全網與維護成本

- R4-01 的隔離 Gateway 基線涵蓋未使用節點循環、代理階段相依及 GET 重試，安全網由 2 調為 4。R4-02 用獨立 PostgreSQL 連線核對鎖定與已提交狀態，模擬控制面部分寫入與補償失敗，由 2 調為 3。兩項都達到 3/5 門檻。真實控制面與資料面仍須另外驗證。
- 單一流程的產碼判定已集中到 [TestTargetCases](../../../../contracts/composition/targets_test.go)，移除 Kong 測試中重複的單筆判定。保留來源定位、錯誤遮罩、專案整批拒絕，以及 CLI 和受管入口的特有斷言。
- 以下按原始碼實體行數比較，包含宣告及結尾。程式拆出後仍有實作成本，例如 `validateNode` 仍集中多種節點的欄位規則。這些數字不能代表效能提升或整個模組縮小。

| 入口 | 基線 | 整合後 |
|---|---:|---:|
| plan.validate | 408 | 14 |
| gogen.WriteProject | 113 | 7 |
| CLI run | 115 | 24 |
| execution.eval | 123 | 53 |
| Editor.vue 整份檔案 | 341 | 217 |
| Lua compile | 97 | 18 |
| compositionPublish | 164 | 64 |
| Graph.Apply | 122 | 77 |

## 最終整合驗收

2026-12-20，台灣時間。以下在同一版 `11f4f07` 的獨立工作樹執行，主機 darwin/arm64。重跑命令見[驗收矩陣](validation.md)。

| 範圍 | 結果 |
|---|---|
| Go 1.23.12 | contracts 全套與 vet 通過。敘述覆蓋率 composition 85.3%、gogen 78.0%、konggen 85.6%、CLI 64.9%。R0 兩個正例可產碼，兩個反例在 validate 與 generate 都回 4，無產物 |
| 四目標 C001 | [實測報告](../../../../lab/b2/check/stabilization.json)含版本、時間、輸入與產物摘要。Editor WASM、CLI Mock、實機 Gateway、獨立 Go 的 verified 欄位與 `9aff5f6` 各自一致。HTTP 200，Alice，僅 P001。模擬端以 TestSuite 斷言核對，兩個實機目標各向客戶和保單服務發出一次請求，原上游零次 |
| Editor 與 Manager | Node 22.23.1、Vite 8.4.4、Playwright Core 1.58.2、Chrome 159。編輯器 15/15 無跳過，Manager 交握與草稿檢查通過。瀏覽器 7/7，包含新檔優先、錯誤草稿重開、儲存失敗後重試及離開警告 |
| Gateway | Kong Enterprise 3.10.0.0 隔離容器，B3 共 32 筆 PASS，含錯綁拒絕、代理、重試、期限與額度 |
| 受管發布 | Go 1.27.5、PostgreSQL 16.11 Alpine、Kong Admin 替身。初次沿用舊版 GOROOT 未能編譯，移除該程序的覆寫後重跑。26 個主測試、31 個子測試通過，無跳過，含 6 個資料庫測試。server vet 通過 |
| [B7 本機基準](../lab/b7/README.md) | `b7-iwl0wupm` 共 108 筆請求、216 筆實收，10/10 階段符合預期，回切前後執行檔摘要相同。`b7-ft3da_5p` 快取命中、斷線與復原 3/3，呼叫額度測試通過 |

**適用界線。** 四目標證據限 C001，其他能力清單是靜態判定。管理服務與瀏覽器分別使用控制面替身和合成 API。快取故障使用 RESP2 替身。尚未驗證正式多節點容量、真實 Manager 條件寫入、有授權 Enterprise、OSS 或 Hybrid。此輪不發布套件。

## 開工前重現

在 darwin/arm64、Go 1.23.12 執行[重現腳本](reproduction.md)，使用版控內的 C001，未啟動 Gateway。以下是本機觀察，供開發定位。正式交付須另附[逐案證據](validation.md)。

| 輸入 | Kong validate / generate | 核對結果 |
|---|---|---|
| 原始 C001 | 0 / 0 | 成功產碼 |
| path-key | 0 / 0 | 合法的 `{body}` 參數成功產碼 |
| recovery | 0 / 0 | 與原始產物逐檔相同，遺失錯誤處理 |
| body | 0 / 0 | customer 設定含額外的 `body: request.body`。與 Lua 源碼檢查不符，Gateway 未實測 |

兩反例的 Go 靜態驗證均成功。腳本依修正後條件判斷，故本次結束碼為 1。R0 修正後須以新目錄重跑，保留本段基線。
