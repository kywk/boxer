# Boxer 雙模式 API 組合設計

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../README.md)。

第一次使用請從[快速上手](../../../guides/quickstart.md)開始。可依需求跳到[獨立 CLI](../../../guides/quickstart.md#獨立-cli)、[共用 Editor 與 WASM](../../../guides/quickstart.md#共用-editor)或[Kong 雙外掛](../../../guides/quickstart.md#kong-雙外掛)。

本頁整理產品決策與驗收目標。查閱[系統規格](../composition/spec-design.md)、[批次計畫](../composition/implementation-plan.md)、[共同驗收](../composition/validation.md)及[交付追蹤](../composition/delivery.md)可確認各階段範圍。[舊版交付紀錄](delivery.md)僅涵蓋 D0–D6。

獨立發行工程請從[F0–F8 規格與開工入口](../../../requirements/scope.md)開始。參見[架構流程圖](../../../architecture/overview.md)、[實作計畫](../distribution/implementation-plan.md)、[任務分工](../distribution/tasks.md)與[驗收矩陣](../../../requirements/validation.md)。

B7 後續的[穩定化規格](../stabilization/spec-design.md)、[目標能力決策](../../../architecture/adr/0022-target-capabilities.md)與[R0–R4 進度](../stabilization/delivery.md)保留為既有基準。

主要使用者為後端開發與系統整合人員，平台人員負責安裝與治理。以 Datakit 操作方式及核心功能為參考，採用 Boxer 自有格式，首版不要求讀取 Datakit YAML。範圍限定為一次同步 HTTP 請求，不含排程與持久化工作流。

- [共用定義與 Go 交付](../../../architecture/adr/0012-portable-composition.md)
- [Manager 入口與選用管理服務](../decisions/0013-manager-and-optional-server.md)
- [首版執行範圍](../../../architecture/adr/0014-composition-lifecycle.md)
- [jq 相容性決策](../../../architecture/adr/0015-jq-compatibility.md)及[驗收清單](jq-compatibility.md)
- [全專案開源與獨立發行](../../../architecture/adr/0016-open-monorepo.md)
- [指定社群或企業版 jq 外掛](../../../architecture/adr/0017-jq-plugin-selection.md)
- [流程來源、Kong 設定與 CLI](../../../architecture/adr/0018-composition-source.md)
- [資料相依與控制規則](../../../architecture/adr/0019-dependency-execution.md)
- [節點執行範圍](../../../architecture/adr/0020-node-execution-boundary.md)及[第一階段節點規格](node-spec.md)
- [錯誤處理、資源預算與快取](composition-runtime.md)及[跨目標發布條件](../../../architecture/adr/0021-execution-parity.md)

## 第一階段執行範圍

同一張畫布涵蓋請求、原上游及回應。直接聚合只綁 Route，略過原上游。代理流程可在轉送前加工請求、收到回應後再呼叫 API 並加工回應。產生的 Go 服務也須具備反向代理能力。流程只參照服務名稱，環境綁定另存，機密使用外部參照。

| 能力 | 首版範圍 |
|---|---|
| 綁定 | 請求加工、回應加工及獨立 jq 支援 Route 與 Service |
| 傳輸 | HTTP／HTTPS、JSON、路徑、查詢參數及標頭，HTTP Call 另支援表單編碼本文，原上游先支援 HTTP/1.1 |
| 排除 | 串流、WebSocket、SSE、gRPC、Multipart 檔案轉換、XML／SOAP |
| 部署 | Traditional、Hybrid、DB-less，依各版本及授權可用組合驗證 |
| 版本 | 優先評估 3.10、3.11、3.13 或更新可用版本，依實測決定最低版本 |

## 獨立編輯與 Manager 整合

依 [ADR 0023](../../../architecture/adr/0023-independent-kong-distribution.md)，外掛與 Editor 均可獨立交付。選配的 Manager 整合沿用同一編輯器，須驗證指定實例的開啟、授權、儲存能力與返回行為。OSS 與 Enterprise 按 GUI 建置分別驗證。

## 編輯體驗

兩種模式共用畫布、節點、連線、側欄、範例、測試、除錯及 YAML 雙向編輯。流程與必要的畫布配置須能還原。以下細節供原型驗證。

| 參考 | 用 Boxer 驗證的操作 |
|---|---|
| [Datakit](https://developer.konghq.com/gateway/datakit-flow-editor/) | 從設定預覽進入全螢幕，展開具名輸入輸出，切換 YAML 後仍能找到原節點 |
| [n8n](https://docs.n8n.io/data/data-mapping/data-mapping-ui/) | 從範例輸入拖出欄位建立對應，並排查看 jq 篩選前後的 JSON |
| [Node-RED](https://nodered.org/docs/user-guide/editor/sidebar/) | 設定與除錯面板並排，從失敗紀錄定位節點，保留畫布縮放及位置 |

原型先試淺灰藍畫布、白色節點、深色文字、藍色選取框與青綠色資料連線。階段用分區標題呈現，狀態加上圖示及文字。以密集連線、鍵盤焦點、錯誤定位及嵌入 Manager 後的可讀性檢驗配色與元件。

## 待驗證的技術邊界

- [Datakit jq 節點](https://developer.konghq.com/plugins/datakit/#jq-node) 接收完整值或具名輸入。以客戶及保單兩個來源驗證合併、篩選與型別錯誤。另測零筆、多筆、單一 null 與空陣列，避免不同引擎誤判。
- [獨立 jq 外掛](https://developer.konghq.com/plugins/jq/) 按請求與回應分別設定本文轉換。測試 Boxer 與社群 jq 個別安裝及同一路由共存，檢查重複轉換。
- [Kong 外掛階段](https://developer.konghq.com/custom-plugins/handler.lua/) 的 response 會啟用緩衝。須驗證原上游只收到一次請求、回應後能否再呼叫第二支 API、直接回應是否略過原上游，以及超大本文與非 JSON 的行為。
- 在指定 OSS 與 Enterprise 版本分別驗證 Manager 入口。從兩個實例進入，確認不會載入或覆寫另一份設定。外掛能出現在清單中只代表可被辨識。
- 以同一份 YAML 和固定上游資料比較編輯器、實際 Kong 及產生的 Go 專案。檢查上游收到的請求、呼叫次數、狀態碼、標頭、本文與錯誤。Go 驗收須建置並啟動產物。
