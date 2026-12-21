# Boxer 地端 API 聚合系統規格

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../README.md)。

本頁保留 D0–D6 的受管版本基線。新版試用請從[快速上手](../../../guides/quickstart.md)開始，設計與驗收範圍見[雙模式系統規格](../composition/spec-design.md)。

**交付狀態**　D0 設計基線，六波實作範圍見[交付紀錄](delivery.md)。Q1–Q28 已確認。本文與配套規格描述目標行為，未聲稱已部署。具體資料表、路徑、版本編號、操作細節與 PoC 數值是工程建議，依驗證結果修訂。

開發人員在授權的 Kong Workspace 選取 API、組裝流程並測試。發布人員可將流程發布到專屬 Route，不用撰寫 Lua 或重啟 Gateway。平台只在首次安裝及升級執行引擎時部署外掛程式。

## 閱讀與交付索引

| 要解決的問題 | 依據 |
| --- | --- |
| 系統邊界、安裝及流量如何走 | [架構與流程圖](architecture.md) |
| 如何建立、編輯、測試、發布 | [編輯器規格](editor-spec.md) |
| 身分、資料、API、同步與復原 | [管理服務規格](control-plane-spec.md) |
| 節點語意、資源限制及跨引擎行為 | [執行規格](runtime-spec.md) |
| 開工順序、每批任務與交接 | [實作計畫](implementation-plan.md) |
| 如何證明每批可交付 | [驗收與維運](validation.md) |
| 名詞與舊資料格式 | [詞彙表](../components/GLOSSARY.md) · [IR v1](../../../architecture/gateway-ir.md) · [歷史設計](../initial-design.md) |

## 需求與決策追溯

| 需求 | 已確認邊界 | 決策 | 驗收 |
| --- | --- | --- | --- |
| Q1–2 | 地端 Enterprise，Traditional 與 Hybrid，獨立 Editor，整合 Manager | [0001](../decisions/0001-kong-manager-integration.md) | K01–02 |
| Q3、5 | 聚合端點、專屬 Route、實例、流程各一，直接回應 | [0002](../decisions/0002-route-bound-aggregation.md) | K03、B01 |
| Q4 | 安裝一次共用 Runtime，保留 Go/Lua 匯出 | [0003](../decisions/0003-shared-lua-runtime.md) | K01、R03 |
| Q6–7 | 首頁、建立新 Route 或接入既有 Route | [0004](../decisions/0004-boxer-entry-and-route-ownership.md) | B01–02 |
| Q8、12 | SSO、工作區隔離、可兼任的四種角色 | [0005](../decisions/0005-workspace-authorization.md) | A01 |
| Q9–11 | PostgreSQL 設計資料、完整執行計畫、版本回滾 | [0006](../decisions/0006-design-and-runtime-storage.md) | P01–03 |
| Q13–15 | 工作區目錄、額外登錄與 OpenAPI 3.x | [0007](../decisions/0007-workspace-api-catalog.md) | C01 |
| Q16–18 | Gateway 預設、明確授權 Direct 與共享、憑證參照 | [0008](../decisions/0008-call-policy-and-credentials.md) | C02–03 |
| Q19 | 聚合 API 重用與循環限制 | [0009](../decisions/0009-published-aggregation-reuse.md) | R02 |
| Q20–22、26–27 | 同步 DAG、有界逐項處理、平台上限與子流程 | [0010](../decisions/0010-synchronous-flow.md) | R01–02 |
| Q23–25、28 | Mapping、錯誤處理與相容性測試 | [0011](../decisions/0011-execution-contract.md) | R01、R03 |

## 首個可操作情境

Insurance 工作區的 Developer 建立範例端點 `GET api.example.test/customers/{id}/overview`。這裡的路徑是設計樣板，發布器須轉成目標 Kong 路由模式可用的條件，驗證完整路徑、方法、主機及參數擷取。

1. 從核准清單選擇客戶與保單兩個操作，將同一個路徑參數 id 傳給兩者。
2. 以兩份固定測試資料執行，明確對應 customer 與 policies，避免同名 id 相互覆蓋。
3. Publisher 檢視變更，驗證授權、目的地及能力後發布。只有取得生效證據才顯示已生效。
4. 修改草稿不改線上結果。發布新版後可重新發布舊版內容，保留歷程。
5. 停止 Boxer Server，再次呼叫端點。只要 Kong 與必要的依賴可用，已發布端點仍應產生同一結果。

第一個可操作批次以兩個串行必要呼叫完成閉環，之後再加入平行、選用與降級案例。測試輸入與預期結果見 [B01](validation.md)。

## 產品界線與責任

| 元件 | 擁有的資料或職責 | 不得承擔 |
| --- | --- | --- |
| Kong Manager / Admin API | 管理工作區、路由、實例與 Gateway 設定 | 不保存畫布、草稿、測試機密 |
| Boxer Editor | 首頁、畫布、模擬、差異及版本操作 | 不持有 Admin 憑證，不自行決定發布權 |
| Boxer Server / PostgreSQL | 身分映射、授權、目錄、草稿、版本、部署與稽核 | 不直接存取 Kong 內部資料表 |
| 編譯與驗證模組 | 正規化 IR、展開固定版子流程、檢查目標能力、產生計畫與摘要 | 不把畫布座標、任意 Lua 或機密放進計畫 |
| Kong Boxer 外掛 | 依路由上的計畫執行、限制資源、產生最終回應 | 不在請求中向 Boxer 讀取流程 |
| 既有 Codegen | 保留獨立 Go / Lua 匯出，按目標能力驗證 | 下載或產生 decK 範例不等於受管發布 |

首版排除 Konnect SaaS、DB-less 管理、修改 Kong Manager 原始碼、任意程式碼節點、排程與持久化長流程。環境間升版與正式簽核另案評估。

## 資料生命週期

- **編輯**　流程識別碼跨儲存與匯出保持穩定。草稿可早於 Route 存在。既有 Route 重新接入時先比對工作區、實例、路由條件與目前流量，不接受隱性接管。
- **驗證**　遷移舊 IR 後保留原始內容，列出需人工對應的目的地、未支援語法與無法解析的參照。任何未解項均阻止受管發布。
- **發布**　凍結內容與依賴，重驗目前的授權及版本。區分 flowId、內容版本 revision、操作 deploymentId 和執行計畫摘要 planHash。相同內容可因重新發布而有不同操作紀錄。
- **運行**　只有已驗證的操作與憑證參照可被執行。限額、錯誤及資料輸出皆由目標能力檢查與共用測試約束。
- **停用與移除（建議）**　先封鎖該端點並確認各節點不再接流量，再卸除綁定。禁止僅關閉外掛而意外轉送後端。平台既有 Route 由原管理者決定後續用途，Boxer 不自動刪除。保留版本、稽核與依賴資訊。

## 從現有程式開始

| 現有入口 | 開工時需要處理的缺口 |
| --- | --- |
| [FlowEditor.vue](../../../../frontend/src/components/FlowEditor.vue) | 匯出時產生臨時 ID、固定示範路徑，改由流程與觸發設定提供 |
| [ConfigPanel.vue](../../../../frontend/src/components/ConfigPanel.vue) | 以核准操作取代受管模式的任意 URL；保留舊檔遷移 |
| [useIRExecutor.ts](../../../../frontend/src/composables/useIRExecutor.ts) | 測試隔離、錯誤語意與輸出對齊 |
| [Go 型別](../../../../codegen/ir/types.go) · [前端 Schema](../../../../frontend/src/ir/schema.ts) | 共同案例驗證新版合約及 v1 匯入 |
| [Codegen Server](../../../../codegen/server/server.go) | 保留生成介面，管理 API 獨立授權 |
| [Lua 生成器](../../../../codegen/targets/kong/generator.go) · [decK 生成器](../../../../codegen/targets/kong/deck.go) | 現有模組與範例設定不能替代共用外掛、安裝包及部署驗證 |

如規格有衝突，以已確認 ADR 為產品邊界，領域規格定義可測行為。舊 IR 只說明 v1 檔案，歷史文件保留原始脈絡。正式變更決策時同步修訂相關測試和追溯表。
