# Boxer 執行計畫契約

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../../README.md)。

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

[範例](../../../../../contracts/fixtures/b01.json) 是編譯後的計畫。管理端先解析核准操作，再設定與 Kong 相同的 `BOXER_GATEWAY_URL=http://gateway`。僅接受 HTTP(S) 主機根網址，可帶連接埠和結尾斜線，計畫內不重複斜線。沒有預設目的地。修改根網址後須重新編譯、雜湊與建立 Handler。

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

## D3 動態計畫

沿用 v1 原文雜湊。空步驟保留 D1 固定回應。動態計畫依陣列順序執行 1–30 個 GET。每步 id 唯一且符合 `[A-Za-z_][A-Za-z0-9_]{0,63}`。管理端負責把已授權的 operationRef 編譯成下列步驟，並檢查操作、工作區與設定檔使用權。

```json
{"planVersion":1,"flowId":"orders","revision":1,
 "steps":[{"id":"order","method":"GET","url":"https://orders.example/v1/orders/{id}","credentialRef":"orders-read"}],
 "response":{"status":200,"body":{"total":"$order.data.total"}}}
```

- 目的地須完全符合 `BOXER_GATEWAY_URL` 或逗號分隔的 `BOXER_DIRECT_ROOTS` 其中一個 HTTP(S) 根網址。根網址沿用 B01 主機與可選連接埠格式。至少一段路徑，每段限 `[A-Za-z0-9_-]+`，可用一段完整的 `{id}`。禁止查詢、片段與轉址。Go 使用 ServeMux 的 `{id}`，直接呼叫 Handler 時仍識別 B01 路徑。靜態路徑不需 id。
- body 可直接填 `"$order"`、`"$order.data.total"` 或包含 1–30 個引用的平面物件。最多向下取得 63 層物件欄位，欄位使用與靜態路徑段相同的字元集。保留 null 與 false，缺欄位時回映射錯誤。沿用 B01 逾時、回應大小與標頭限制。
- 平台設定 `BOXER_CREDENTIAL_PROFILES` 為 JSON 陣列，例如 `[{"id":"orders-read","name":"訂單讀取","type":"api-key","root":"https://orders.example","secretRef":"ORDERS_READ_KEY","header":"X-API-Key"}]`。id 限 1–128 個英數字、點、底線或連字號，不可重複。root 必須與操作根網址相同，設定檔本身不會擴充目的地清單。
- 省略 credentialRef 或使用 none 時不傳憑證。pass-through 僅轉送單一 Authorization。api-key 讀取 secretRef 指定的環境變數，預設送 X-API-Key，可指定 apikey、api-key 或 X- 開頭的英數及連字號標頭，排除 X-Forwarded 和 X-Kong- 前綴。basic 讀取同樣來源的 `使用者:密碼` 再編碼。機密只在執行端解析，以上標頭來源值限 1–8192 個可列印 ASCII 字元。傳送認證要求 HTTPS，隔離測試允許 HTTP 的 127.0.0.1。
- 驗證階段核對綁定與類型，每次執行前重新檢查所有步驟及機密。機密缺失、設定檔撤銷或目標變更會中止，回 500 BOXER_INVALID_CONFIG。環境變數由程序啟動時繼承，外部輪替須更新並重啟相關程序。

## D5 Go 執行端認證

計畫只記錄 credentialRef。oauth2 與 mtls 的設定檔不可指定 header，secretRef 指向執行端的 JSON 環境變數。兩者一律要求 HTTPS，包含本機測試。使用系統信任根驗證伺服器，不跟隨重導。

- oauth2 讀取 tokenURL、clientId、clientSecret 與選填的 scope。每次嘗試以 client_secret_basic 向權杖端點送出 client_credentials 表單，只接受 Bearer 權杖。換發與目標請求共用步驟逾時，派送前合計預扣兩次呼叫額度。
- mtls 讀取 certPEM 與 keyPEM，解析配對後為每次執行的每個綁定建立獨立連線池。設定檔與計畫均不存放憑證內容。
