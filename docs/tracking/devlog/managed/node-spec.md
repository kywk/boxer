# Boxer 第一階段節點規格

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../README.md)。

本頁記錄新版訪談 Q55–74 的決策。表格列出要交付的行為，DSL 欄位拼法另訂。[雙模式執行規格](composition-runtime.md)定義錯誤策略與初期上限。現行受管版本的能力見[計畫契約](program-contract.md)。

## HTTP 與服務整合

| 範圍 | 已確認行為 |
|---|---|
| 系統節點 | Request、Service Request、Service Response、Response。直接聚合略過原上游 |
| HTTP Call | GET、POST、PUT、PATCH、DELETE、HEAD、OPTIONS。支援路徑、查詢參數、標頭、JSON 與表單編碼本文，暫不支援 multipart 或二進位串流 |
| 服務來源 | 流程引用邏輯名稱。環境可解析為 Kong Service、Kong Upstream、固定 URL、Kubernetes Service 或環境別名。明確區分經 Gateway 與直接連線 |
| 動態 URL | 預設使用固定服務。動態 URL 受目的地允許清單與網路政策限制 |
| 編輯 | 可手動設定或選取 OpenAPI 操作，自動建立欄位、型別提示及測試資料 |
| 輸出 | 統一提供 status、headers、body、durationMs 及標準化錯誤資訊 |
| 子流程 | 編譯時固定版本並展開，禁止遞迴 |

## 資料與控制

| 節點 | 行為 |
|---|---|
| Mapping、jq | 編輯器提供兩個入口，共用 jq 執行語意。能轉換成 Mapping 的規則才允許回到簡易模式。外掛委派見 [ADR 0017](../../../architecture/adr/0017-jq-plugin-selection.md) |
| Merge | 支援物件合併、陣列串接、具名物件、依鍵合併，可編譯為等價 jq。重複鍵與缺值策略待定 |
| Static、Set | 提供常值與不可變的具名輸出，平行分支不能覆寫共用變數 |
| Validation | 可用 JSON Schema 驗證請求、回應及中間資料，指出錯誤欄位，可重用 OpenAPI Schema |
| Branch、Switch | Branch 的 jq 運算必須回傳布林值。Switch 以單值比對分支，提供預設分支 |
| Parallel | 保留依相依性自動平行執行。顯式區塊支援 all 與 allSettled，暫緩 race 與 any |
| ForEach | 設定並行度、最大筆數與單筆錯誤策略。結果依輸入順序排列，所有項目共用流程預算 |
| Early Return | 互斥路徑可提前回應。同一請求只能產生一份最終回應 |

## 快取、記錄與測試

- Cache Get、Set、Delete 支援動態鍵。寫入可設定有效期限。支援本機記憶體與 Redis，各節點可指定失敗行為。
- Log 產生結構化紀錄，附請求識別碼並遮罩敏感欄位，不記錄完整機密。
- Mock 僅供測試與模擬替代 HTTP Call，不可部署到正式環境。
- 保留節點註冊表與能力宣告。首版只載入內建且經驗證的節點，不接受任意 Lua、JavaScript、Go 或 Python 程式碼。

## 跨目標驗收案例

| 案例 | 驗收重點 |
|---|---|
| 客戶與保單反序回傳 | 具名輸入不混淆，Mapping 與等價 jq 結果相同 |
| 查詢快取命中 | 提前回應一次，不呼叫原上游。未命中時驗證寫入與到期 |
| 請求驗證失敗 | 回報欄位位置，未選中的分支不觸發寫入 |
| 逐項查詢反序完成 | 輸入索引與輸出對齊，並行數與呼叫次數受共同上限約束 |
| 動態目的地不符政策 | 在派送前拒絕，目標服務收到零次呼叫 |
| 正式部署 | 不含 Mock。要求委派而指定 jq 外掛缺少時阻止發布 |
