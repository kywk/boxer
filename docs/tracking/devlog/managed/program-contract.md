# 受管執行計畫的結構化控制流程

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../README.md)。

本文件是 [執行規格](runtime-spec.md) 的分批實作介面。以能力表及測試決定實際可用的功能。保留 planVersion 1 的 steps 順序執行相容路徑。需要分支時，編譯器使用明確的巢狀區塊，避免把任意程式碼帶進 Kong。

## 執行計畫與草稿的共同欄位

- `steps` 為操作表，草稿使用 operationRef，執行計畫固定為 method、url 及選填的 credentialRef。每個操作可選填 `optional` 布林、`fallback` JSON 預設值、`maxAttempts`（含首次，1–3）、`timeoutMs`（1–3000）、`delayMs`（0–1000）。預設一次嘗試、3000 ms、固定等待 100 ms。無 fallback 的選用操作輸出 null。必要操作禁止以 fallback 隱藏失敗。
- `program` 可省略。存在時為非空指令陣列，依序執行，steps 僅為呼叫定義。不得隱式執行未命中的分支。單一區塊內每個輸出名稱唯一，使用與 step.id 相同的識別規則。最多 50 個指令，巢狀區塊深度上限 5，含所有分支。
- `response.body` 為欄位到參照的對應。以 `$name` 或 `$name.field` 取值。路徑僅支援逐層物件鍵，不接受原型鏈鍵、索引或任意運算。未定義的必要來源視為求值錯誤。
- 值運算僅允許純 JSON 常值、上述參照、`{"count":"$items"}`、`{"eq":["$a",true]}`。count 只接受陣列，eq 僅比較同型別純量。視覺化對應與已支援的 JSONata 子集都須先編譯成這些受限運算。未知語法直接拒絕。
- `onError` 可選，用於流程或 call，值為指令陣列。節點錯誤分支必須產生同名輸出，不能與 optional 或 fallback 同用。全域處理器最多執行一次，若未產生完整回應來源或再次失敗即回受控錯誤。超出資源硬上限時直接停止。

## 指令

| op | 欄位及語意 |
| --- | --- |
| call | `step` 引用操作 ID，將結果寫至該 ID，可選 `arg` 運算提供路徑 id，否則沿用入口 id |
| set | `id` 指定輸出，`value` 為受限值運算 |
| if | `test` 須得布林值，執行 `then` 或 `else` 指令陣列，所選路徑輸出可見於後續 |
| switch | `value` 取字串，`cases` 為字串到指令陣列的對應，未命中執行 `default` 指令陣列 |
| fork | `branches` 為 2–10 個指令陣列，各用輸入快照。`strategy` 首先支援 all。依分支順序合併新增的具名輸出，禁止重名，任一未處理錯誤使整體失敗 |
| each | `id` 指定輸出，`items` 引用陣列，對每項執行 `do` 指令陣列。區域變數為 `$item` 與 `$index`，`yield` 運算結果按輸入順序收集，`concurrency` 限 1–10，預設 1 |

所有呼叫和重試共用 30 次配額、10 個平行名額與 10 秒總期限。單一集合超過 20 項應在派送前失敗。缺少支援的策略必須阻止發布。固定版本子流程在編譯時展開，不增加動態指令。獨立 HTTP 聚合重用必須另驗傳遞預算。

## 範例

下列為 B01 的 program 欄位，沿用 customer、policies 兩個操作。可用 `$total` 作為新增回應欄位來源。

```json
[
  {"op":"fork","strategy":"all","branches":[
    [{"op":"call","step":"customer"}],
    [{"op":"call","step":"policies"}]
  ]},
  {"op":"set","id":"total","value":{"count":"$policies.items"}}
]
```
