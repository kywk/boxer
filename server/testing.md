# 流程測試與固定版本子流程

以下路徑皆以 `/api/v1/workspaces/{workspaceId}/flows/{flowId}` 為前綴，需要 Developer 以上權限。只使用去識別化的合成資料。案例存在 PostgreSQL，與草稿及發布版本分開。案例內容可由同工作區有權限的成員讀取，請勿放入認證資料。

- `GET /test-cases` 列出 caseId 和名稱。以 `POST /test-cases` 建立案例，回傳完整案例與 caseId。
- `GET /test-cases/{caseId}` 讀取案例。以 `PUT` 傳入與建立相同的完整內容取代案例，省略 caseId。以 `DELETE` 刪除。
- `POST /tests` 傳入 `{"draftVersion":2,"caseId":"回傳的 UUID","mode":"mock"}`。mode 可省略，拒絕其他模式。草稿版本不符回 409。請求上限 128 KiB。

建立案例的範例如下。

```json
{
  "name": "B01",
  "input": {"id":"C01"},
  "mocks": {
    "customer": [{"status":200,"body":{"id":"C01"},"delayMs":10}],
    "policies": [{"status":200,"body":{"items":["P01"]}}]
  },
  "expected": {"status":200,"body":{"customer":{"id":"C01"},"policies":["P01"]}}
}
```

每個 step ID 對應依嘗試順序消耗的回應陣列。缺資料回 422，問題路徑為 `mocks.<step ID>`，即使選用操作也不會改連真實服務。入口 id 僅作合法性檢查，不參與回應選取。expected 供客戶端比對。成功完成模擬時 HTTP 200，結果的 status 為模擬狀態，另含 calls、elapsedMs 和逐次呼叫的 trace。成功的流程也回傳 headers 和 body。

模擬前先套用與發布相同的目錄授權和契約檢查。模擬支援串行、call（不含 arg）、set（常值、參照、count）、單層 fork/all、選用與備援、節點及全域 onError。依分支順序模擬，使用各分支最長的虛擬耗時，並未測量實際並行效能。逾時或 502、503、504 才重試。超過 30 次呼叫或耗盡 10 秒預算直接停止。其他模擬語法回 422。

## 編譯時展開

在草稿 program 最外層放入 `{"op":"include","flowId":"同工作區的 UUID","revision":1}`。只讀不可變版本，重新驗證來源授權、計畫與雜湊。最多展開五層，禁止循環。子流程沿用入口 id，限串行呼叫及參照投影，不支援子流程全域處理器。子回應 body 各欄位名稱成為父流程變數，重名會被拒絕。子流程的標頭不會帶入父回應。

內部操作以 `_sub<指令索引>_` 開頭，索引從 0 起算。例如第一個指令引用的子流程在案例使用 `_sub0_customer`。父流程不可直接讀取這些內部變數。送往 Runtime 的計畫只包含展開結果。需要支援 program 的契約版本，舊契約會拒絕新增欄位。尚未支援跨 HTTP 聚合的可信預算傳遞，編譯時拒絕可辨識的受管入口，無法判斷外部別名或代理改寫。
