# 獨立 Go 產物與 Boxer CLI

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../README.md)。

[系統規格](spec-design.md) · [流程契約及範例](program-contract.md) · [驗收矩陣](validation.md)

**B0 設計提案，尚無新版可執行指令。** 已確認每個流程對應一項操作、可讀的 Go 程式碼、可引用套件、多端點服務、反向代理與無介面操作。以下目錄、Go 介面、旗標、退出碼與封裝流程是工程提案，待 B2 實測。舊版操作見 [Codegen README](../../../../codegen/README.md)。

## 分批範圍

| 批次 | 交付 | 可展示的結果 |
|---|---|---|
| B2 | 一份流程、環境及測試案例。支援範例所需的 GET、具名輸入、平行查詢、jq 單值與直接回應 | 產生可建置的最小 Go 模組及同源 Kong 設定。實際請求 C001，兩個服務各收到一次，原上游零次。未支援的操作明確拒絕 |
| B3–B4 配合 | 依共用節點契約補齊目標能力與測試，將診斷及唯讀產物交給編輯器 | 可逐節點定位差異。目標能力未完成前不得標為通過 |
| B5 | 完整 CLI、獨立模組、可匯入套件、多流程路由、反向代理、相依封裝與遷移回歸 | 乾淨目錄重建，停用管理服務且不安裝 Kong，仍可啟動及呼叫。另一個 Go 專案可單獨匯入處理器 |

## Go 模組邊界

建議以使用者指定的模組路徑建立專案，根目錄提供可重用的 `api` 套件。執行檔只處理環境載入、啟停與監聽。共用程式庫隨專案交付，實際 jq 引擎依 B1 一致性與資源限制結果選定。

```text
customer-api/
├── go.mod
├── go.sum
├── cmd/server/main.go
├── routes.go
├── customer_overview.go
├── customer_overview_test.go
├── internal/runtime/
├── config.example.yaml
├── manifest.json
└── README.md
```

- `api.NewRouter(cfg Config) (http.Handler, error)` 建立全部路由。`api.NewCustomerOverview(cfg Config) (http.Handler, error)` 可嵌入現有服務。公開簽名只引用公開型別。設定可注入 HTTP 傳輸、服務位置及認證解析器，測試不必修改產出的程式。
- 每個流程產生一個處理器檔。以具名函式或程式區塊保留節點對應。識別字、字串與樣板須正確轉義，使用者內容不得作為 Go 原始碼拼接。路由、檔名與 Go 識別字正規化後分別檢查衝突，報出兩份來源。
- 依[執行規格](../managed/composition-runtime.md)共用請求期限及呼叫額度。代理模式按順序執行請求加工、原上游呼叫及回應加工。完成全部處理才寫入狀態與本文，本文變更後重算或移除長度標頭。直接聚合不呼叫原上游。跨請求不得共用可變的流程資料。
- `manifest.json` 記錄來源摘要、綁定版本、編譯器、Go 工具鏈、執行庫、jq 引擎版本及產物清單。清單不對自身計算摘要。鎖定相依，列出原生建置需求及授權聲明。離線建置包另含可再散布的相依原始碼及雜湊，驗收前不宣稱支援離線建置。
- 範例設定只列服務與外部機密參照。一般測試使用隔離服務。測試資料、畫布、Pin Data 及原始機密不進入正式執行檔。不得依賴產碼主機的絕對路徑、工作區或未發布的本機替換模組。

## CLI 行為

單檔由 `--env` 指定綁定，測試另傳 `--suite`。專案模式建議以 `boxer.yaml` 明列模組路徑、流程、子流程、環境與測試檔位置。相對路徑由專案根目錄解析，不能誤收 dist 內的舊輸出。

| 指令 | 行為及邊界 |
|---|---|
| `boxer validate` | 讀取、解析、建圖，按指定目標比對能力。區分靜態通過與未經實機查證的相依 |
| `boxer simulate` | 選定一案，輸出遮罩後的節點軌跡與預算。預設只用 Mock，不足即報錯 |
| `boxer test` | 執行案例斷言，列出預期與實際、節點及嘗試序號。只有顯式授權才允許真實呼叫 |
| `boxer generate go` | 產生格式化 Go 專案。只產碼時明列尚未建置 |
| `boxer generate kong` | 產生宣告式設定及相依清單，不呼叫 Admin API 變更線上資源 |
| `boxer build` | 收集專案流程，驗證、產碼、測試並建置指定平台，報告執行檔位置及摘要 |
| `boxer serve` | 建置並啟動指定專案，預設監聽本機。綁定無效或機密缺失時啟動失敗，結束時停止服務 |
| `boxer editor` | 啟動本機編輯器，限制於指定專案，無須受管登入或 Kong |

B2 預期操作如下。測試案例使用 [tests.yaml](../../../composition/examples/tests.yaml)，環境的保留網域只供模擬。實機驗收另以測試環境綁定指向隔離上游。

```sh
cd docs/composition/examples
boxer validate composition.yaml --env environment.yaml --target go
boxer simulate composition.yaml --env environment.yaml --suite tests.yaml --case active-only
boxer test composition.yaml --env environment.yaml --suite tests.yaml
boxer generate go composition.yaml --env environment.yaml --module example.org/customer-api --out dist/customer-api
boxer generate kong composition.yaml --env environment.yaml --out dist/kong
cd dist/customer-api
GOWORK=off go test ./...
GOWORK=off go build -o customer-server ./cmd/server
```

輸出先寫入同檔案系統的暫存目錄，成功才移至新位置。拒絕覆蓋既有目錄、符號連結繞出與來源重疊。失敗不破壞前次可用產物。建議 `--json` 將結果輸出至標準輸出，進度送標準錯誤。退出碼 0 成功、1 工具或環境故障、2 參數或契約錯誤、3 測試斷言失敗、4 目標能力不足。診斷含檔案位置、流程、節點、欄位、目標、代碼及修正方向，排除機密。

## B5 驗收與舊版遷移

1. 同一輸入連續產至兩個新目錄，比對原始碼、設定與相依摘要。原始碼須通過 gofmt、go test、go vet。支援的平台另跑競態檢測。由獨立小型模組匯入公開套件，以 httptest 核對相同結果。
2. 建置後搬至隔離環境啟動。逐一測直接聚合、代理前加工、代理後追加呼叫，核對送達原上游的次數、方法、路徑、本文及客戶端回應。比照共同驗收矩陣另測預算、重試及失敗情境。
3. 負例覆蓋路由重疊、同名產物、缺失服務、無效 jq、不可用目標、只讀輸出與已存在的目錄。驗證退出碼、診斷、沒有部分交付及舊檔未變。
4. 保留舊 IR、受管草稿與舊模板作為回歸來源。舊 migrate 只產生受管草稿。另建新版 YAML，逐筆核對 API 操作與服務名稱，手動轉寫 JSONata 為 jq，補齊環境及測試資料。無法判定的支線與重試策略列入差異清單，重新驗收前不切換。保留前版執行檔、設定與建置紀錄，出現差異可切回前版。
