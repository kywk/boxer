# Boxer D1 固定回應契約

在本目錄執行 `go test ./...`，或用 `go run ./cmd/boxer-plan < fixtures/valid.json` 檢查單一 Kong 外掛設定。輸入只含 `name`（固定為 `boxer`）與 `config`，讀回 Kong 資料時先取出這兩個欄位。

`config.plan` 是 JSON 字串。寫入端序列化一次，對字串內容的 UTF-8 位元組計算 SHA-256，把 64 位小寫十六進位摘要寫入 `config.plan_hash`。讀取端解開外層 JSON 後直接驗證，保留空白、換行和欄位順序。摘要可檢查內容是否一致，無法驗證來源。

| fixtures/ 案例 | 指令結果 |
| --- | --- |
| valid.json | stdout 回傳 `{"status":200,"body":{"ok":true}}` |
| unknown-version.json | 版本 2 的摘要正確，stderr 回傳 `{"code":"UNSUPPORTED_PLAN_VERSION"}` |
| tampered.json | 本文改成 false 並沿用原摘要，stderr 回傳 `{"code":"PLAN_HASH_MISMATCH"}` |

驗證失敗時指令結束碼為 1。外層格式或名稱錯誤回傳 `INVALID_PLUGIN`，計畫格式錯誤回傳 `INVALID_PLAN`，超出 D1 能力回傳 `UNSUPPORTED_CAPABILITY`。這些是部署前診斷。

Go 呼叫端依序使用 `ParsePlugin` 和 `Plan.ValidateFixedResponse`。單獨的 `ParsePlan` 只解析計畫，略過外層與摘要。v1 要求非空白 flowId、正整數 revision、steps 陣列、200–599 整數 status 和 JSON body。契約欄位區分大小寫，拒絕未知欄位與重複鍵。body 內可自由定義鍵名。

D1 僅接受空 steps。暫以英文字母或底線開頭的識別字辨識整個字串值中的引用（如 `$customer`、`$policies.items`），巢狀值也會檢查。B01 步驟只保留 id、method、url 欄位，不發送請求或求值。
