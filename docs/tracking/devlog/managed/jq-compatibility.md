# 獨立 jq 外掛相容性驗收

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../README.md)。

目標是讓同一份明確指定的 config 在兩種外掛間移轉。下表取自 [Kong jq 設定參考](https://developer.konghq.com/plugins/jq/reference/)及[官方範例](https://developer.konghq.com/plugins/jq/examples/jq-request-program/)，尚未在指定 Gateway 版本執行比對。

| 官方欄位 | 型別 | 首批驗收 |
|---|---|---|
| `request_jq_program` | 字串 | 只轉換請求，確認上游實收本文 |
| `response_jq_program` | 字串 | 只轉換回應，確認客戶端收到的本文 |
| `request_if_media_type` | 字串陣列 | 預設 application/json，另測不符合及含 charset |
| `response_if_media_type` | 字串陣列 | 與請求分開判斷 |
| `response_if_status_code` | 整數陣列 | 預設 200，另測 201、204、錯誤回應 |
| `request_jq_program_options` | 物件 | 驗證請求序列化選項 |
| `response_jq_program_options` | 物件 | 驗證回應序列化選項 |

兩個 options 物件各自支援的目標為 `ascii_output`、`compact_output`、`join_output`、`raw_output`、`sort_keys`。官方參考中只有 compact_output 預設開啟。

## Boxer 如何選擇外掛

依 [ADR 0017](../../../architecture/adr/0017-jq-plugin-selection.md)，Boxer 使用明確設定選擇 `boxer-jq` 或 `jq`。分別驗證只有指定外掛、兩者都安裝、指定外掛缺少，以及既有實例已處理相同本文的情況。應檢查送至 Kong 的外掛名稱、設定與實際轉換次數。

[Kong jq](https://developer.konghq.com/plugins/jq/) 公開介面描述 HTTP 請求與回應本文轉換。[外掛排序](https://developer.konghq.com/gateway/plugins/plugin-ordering/) 的動態規則只影響 access 階段。驗證時應分開測試整份 HTTP 本文及流程內兩個具名輸入的合併，不能由前者推論後者可行。

## 驗收方法

1. 固定企業版版本，取得其 jq schema，保存經整理的欄位、型別、預設值、限制及錯誤案例。比對社群版的 schema，標記支援範圍。
2. 在相同路由條件下分別啟用一種實作，原樣重用 config。區分外掛名稱、實例識別碼與 config。不要同時對同一本文套用兩次 jq。
3. 測試空輸入、無效 JSON、零筆、多筆、null、Unicode、大整數及語法錯誤。比較請求與回應本文位元組、標頭、狀態碼、是否轉送及失敗行為。不可直接套用 Boxer 節點輸出規則。
4. 另驗證外掛優先序、綁定範圍、協定、緩衝及資源限制。只通過子集時公布逐項結果與限制，未取得企業版對照結果時標為未驗證。

## Boxer 流程內的 jq

視覺化對應可轉成 jq，不能還原的進階篩選保留原文。以完整 jq 語言為目標，限制外部存取與運算資源。單值模式要求恰好一筆，陣列模式收集全部，首筆模式取第一筆。首筆模式無結果的語意待定。針對相同輸入比較編輯器、Lua 與 Go，不預設不同引擎等價。
