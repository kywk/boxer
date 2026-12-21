# Boxer 雙模式系統規格

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../README.md)。

本規格涵蓋訪談 Q1–124。下列交付物與業務路徑是第一階段的驗收目標。整合基線可供試用，各目標支援範圍仍有差異。請分別核對[共同驗收](validation.md)與[交付追蹤](delivery.md)。[舊版交付紀錄](../managed/delivery.md)僅適用於 D0–D6。

後續工程依[穩定化規格](../stabilization/spec-design.md)與[R0–R4 驗收](../stabilization/validation.md)追蹤。原 B 批驗收編號維持不變。

## 整合基線可試用的功能

先依[快速上手](../../../guides/quickstart.md)重現客戶概覽，再依用途核對實作邊界。

| 入口 | 可操作範圍 | 限制 |
|---|---|---|
| [獨立 CLI](../../../../contracts/cmd/boxer) | 驗證、Mock 模擬與測試、產生 Go 專案或 Kong 設定、建置及啟動 Go 服務 | [共用執行器](../components/contracts/composition/README.md)可模擬的節點較多。兩個產生器各自檢查能力，靜態驗證不查外部服務 |
| [共用 Editor](../../../../frontend/b1) | 獨立畫布、YAML、離線 WASM 測試及 [Manager 宿主](../components/frontend/manager-integration/README.md) | 本機草稿與實例回寫分開。Manager 僅開放特定圖與欄位，Live／Hybrid 測試未開放 |
| [boxer](../../../../kong/plugins/boxer/README.md) | Route 聚合、Route 或 Service 代理加工 | 需核准服務來源與原生執行環境，Kong 產生器僅輸出支援的圖設定 |
| [boxer-jq](../../../../kong/plugins/boxer-jq/README.md) | 可獨立轉換 HTTP 請求或回應本文 | [本文委派](../../../guides/jq-delegation.md)另行驗證，不接手圖內 jq 節點 |

## 規格與工作入口

| 要完成的工作 | 先讀 | 交付依據 |
|---|---|---|
| 排定工作與派工 | [批次計畫](implementation-plan.md) | [任務與交接](tasks.md) |
| 確認元件邊界和資料流 | [架構與流程圖](architecture.md) | [管理、部署與安全](control-plane-spec.md) |
| 定義 DSL 及編譯器 | [契約](program-contract.md) | [客戶與保單範例](../../../composition/examples/composition.yaml)、[環境](../../../composition/examples/environment.yaml)、[案例](../../../composition/examples/tests.yaml) |
| 實作外掛與執行器 | [節點規格](../managed/node-spec.md) | [執行規格](../managed/composition-runtime.md)、[jq 驗收](../managed/jq-compatibility.md) |
| 設計畫面 | [編輯器規格](editor-spec.md) | [高擬真原型任務](tasks.md) |
| 產生獨立服務 | [Go 與 CLI](codegen-spec.md) | [共同驗收](validation.md) |
| 核對名詞與範圍 | [詞彙表](../components/GLOSSARY.md) | [決策索引](../managed/composition.md)、[交付追蹤](delivery.md) |

## 1. 使用者與交付單位

後端開發與系統整合人員在同一個編輯器組裝 API。平台管理員安裝外掛、設定環境與政策。採用受管模式的團隊另由發布人員確認差異與目標。產品以 Datakit 的操作體驗及核心能力為參考，不承諾讀取原生 Datakit YAML。只處理一次同步 HTTP 請求，排除排程、持久化等待與任意程式碼。

| 交付物 | 可獨立完成的工作 | 必要相依 |
|---|---|---|
| boxer | 在 Kong 直接聚合、加工請求、取得原上游回應後追加呼叫與加工 | 支援版本的 Gateway、Lua 套件與經驗證的 jq 引擎。只在指定委派時依賴另一外掛 |
| boxer-jq | 個別轉換請求與回應本文 | Kong 與 jq 原生相依，無須 Boxer 主外掛 |
| Editor 與 Manager 整合元件 | 共用畫布、YAML、測試與除錯。從 Manager 實例進入時帶回正確資源 | 對應宿主。獨立編輯不需 Kong |
| CLI 與 Go 產物 | 無 UI 驗證、模擬、匯出設定、建立多端點服務及可引用套件 | 建置時需 Go 工具鏈，執行時不需 Kong 或 Boxer 管理服務 |
| 選配管理服務 | 協作草稿、目錄、角色、發布紀錄、查證與回滾 | 受管部署才需 PostgreSQL、身分及管理端介接 |

全專案採 monorepo，目標授權 Apache-2.0。先核對既有來源、原生相依、UI 元件與重新散布條件，再加入正式授權與必要聲明。此階段不對外發布。

## 2. 三條必要業務路徑

1. **直接聚合**。客戶概覽 API 依同一客戶 ID 平行查詢客戶與保單，以 jq 合併有效保單並直接回應。只綁專屬 Route，原上游收到零次請求。
2. **請求加工**。移除不應轉送的欄位，可先查詢服務補足資料，再將修改後的請求交給原上游。代理流程可綁 Route 或 Service，明確比對適用範圍，未命中時保持原流量。
3. **回應加工**。訂單服務回傳客戶 ID 後呼叫客戶服務，以 jq 合併交付。原上游預設只收一次，保留其狀態碼，除非流程明確修改。Kong 與產生的 Go 反向代理都要驗證。

每份 Composition 對應一個 API 操作。Service 綁定只作為部署範圍，不能把單一操作的直接回應套到其他路徑。首版 HTTP/HTTPS、JSON、查詢參數、標頭、路徑與 HTTP Call 表單編碼。原上游先驗收 HTTP/1.1，串流、WebSocket、gRPC、multipart、XML 與 SOAP 不在首版。

## 3. 不可破壞的契約

- 使用者只維護一份版本化 Boxer YAML。環境、測試與流程分離。編輯器、CLI 及管理服務使用同一版本的校驗規則。編譯器固定子流程版本、解析環境、核對目標能力並移除畫布及 Mock。部署產物不得回寫取代完整設計稿。
- 執行採有向無環圖。資料引用決定先後，互斥分支只執行選中路徑，副作用要明訂。每次請求只交付一個最終回應。額度與期限橫跨平行、重試、備援、取權杖與巢狀呼叫。
- Kong 讀取可讀的執行欄位。選定 boxer-jq 或 jq 的資訊只存在 Boxer 環境設定。若委派無法保證執行順序、內容及次數，拒絕發布該組合。內部節點和 Go 端自行處理中間值。
- 核心能力須在四個目標通過共同測試。環境不支援的能力在驗證時列出目標、節點、欄位及修正建議。允許保留草稿，禁止靜默降級或匯出錯誤程式。
- 可破壞舊格式。保留舊範例與回歸資料，不自動覆蓋線上實例，不把舊 JSONata 當成 jq。舊版安裝與新版隔離驗證。

## 4. 需求追溯

| 問題 | 主要決策 | 批次與證據 |
|---|---|---|
| Q1–9 | 定位、Manager 入口、獨立外掛、三種生命週期 | B1 實驗、B4 Manager、B7 實機 |
| Q10–19 | 雙模式、DSL、Go、編輯體驗、選配管理及遷移 | B2 範例、B4 編輯、B5 建置、B6 治理 |
| Q20–27 | jq 相容、語言與原生相依 | B1 引擎、B3 相容報告 |
| Q28–37 | 代理、綁定、部署、環境與前端整合 | B1、B4–B6 版本矩陣 |
| Q38–44 | 授權、外掛名稱、YAML 與設定分離 | B2 契約、B7 發行清單 |
| Q45–54 | 資料相依、控制流、子流程及 CLI | B2–B3、B5 |
| Q55–74 | 外掛委派、節點與執行範圍 | B1、B3 節點案例 |
| Q75–97 | 錯誤、資源、快取及共同驗收 | B3、B7 |
| Q98–124 | 設計系統、畫布、測試、除錯與草稿 | B1 原型、B4 編輯器、B6 草稿衝突 |

## 5. 如何處理未定細節

Q1–124 與新版 ADR 是產品決策。B0 新增的檔名、介面欄位、版本策略及工具鏈為可開工的工程提案。B1 用實測記錄調整介面。只有涉及縮減已承諾能力、改變相容性或增加必要部署依賴時才重新做產品決策。舊受管規格仍可供重用，衝突處以本版決策為準。
