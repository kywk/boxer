# Boxer 執行計畫契約

## D1 固定回應

在本目錄執行 `go test ./...`，或用 `go run ./cmd/boxer-plan < fixtures/valid.json` 檢查單一 Kong 外掛設定。輸入只含 `name`（固定為 `boxer`）與 `config`，讀回 Kong 資料時先取出這兩個欄位。

`config.plan` 是 JSON 字串。寫入端序列化一次，對字串內容的 UTF-8 位元組計算 SHA-256，把 64 位小寫十六進位摘要寫入 `config.plan_hash`。讀取端解開外層 JSON 後直接驗證，保留空白、換行和欄位順序。摘要可檢查內容是否一致，無法驗證來源。

| fixtures/ 案例 | 指令結果 |
| --- | --- |
| valid.json | stdout 回傳 `{"status":200,"body":{"ok":true}}` |
| unknown-version.json | 版本 2 的摘要正確，stderr 回傳 `{"code":"UNSUPPORTED_PLAN_VERSION"}` |
| tampered.json | 本文改成 false 並沿用原摘要，stderr 回傳 `{"code":"PLAN_HASH_MISMATCH"}` |

驗證失敗時指令結束碼為 1。外層格式或名稱錯誤回傳 `INVALID_PLUGIN`，計畫格式錯誤回傳 `INVALID_PLAN`，超出 D1 能力回傳 `UNSUPPORTED_CAPABILITY`。這些是部署前診斷。

Go 呼叫端依序使用 `ParsePlugin` 和 `Plan.ValidateFixedResponse`。單獨的 `ParsePlan` 只解析計畫，略過外層與摘要。v1 要求非空白 flowId、正整數 revision、steps 陣列、200–599 整數 status 和 JSON body。契約欄位區分大小寫，拒絕未知欄位與重複鍵。body 內可自由定義鍵名。

D1 僅接受空 steps。暫以英文字母或底線開頭的識別字辨識整個字串值中的引用（如 `$customer`、`$policies.items`），巢狀值也會檢查。CLI 保持 D1 行為。

## D2 B01

[範例](fixtures/b01.json) 是編譯後的計畫。管理端先解析核准操作，再設定與 Kong 相同的 `BOXER_GATEWAY_URL=http://gateway`。僅接受 HTTP(S) 主機根網址，可帶連接埠和結尾斜線，計畫內不重複斜線。沒有預設目的地。修改根網址後須重新編譯、雜湊與建立 Handler。

```go
p, err := contracts.ParsePlugin(payload) // 已有原始計畫時可用 ParsePlan
if err != nil { return err }
handler, err := contracts.NewHandler(p)
if err != nil { return err }
mux.Handle("GET api.example.test/customers/{id}/overview", handler)
```

部署前可獨立呼叫 `p.ValidateExecutable()`。Handler 建立時會再次驗證並保留獨立副本。入口主機、身分驗證與授權由掛載端負責。兩步必須依序為 customer 和 policies，以同一個入口 id 呼叫範例中的 GET 路徑。id 解碼後限 1–256 位元組，禁止控制字元、斜線、反斜線、百分號及單獨的點或雙點。只送新請求，不傳入站標頭、查詢或本文，不跟隨重新導向。

- 計畫上限 65,536 位元組、64 層。回應標頭僅開放 `X-Boxer-Test`，值限 1–128 個英數字、底線、點或連字號。
- B01 回應為 1–16 欄的平面物件，值限 `$customer`、`$policies`、`$policies.items`。禁止無本文狀態 204、205、304。上游 204 轉為 null，欄位不存在則映射失敗。
- 整體 10 秒，每次 3 秒，無重試。每筆上游 JSON 上限 2,000,000 位元組，映射值合計上限 4,000,000 位元組。錯誤只回 code、requestId，輸入錯誤 400、上游失敗 502、逾時 504、映射失敗 500。
