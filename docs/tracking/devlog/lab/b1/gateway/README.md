# B1-02 / B1-03 Gateway 最小實驗

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../../../README.md)。

在此目錄執行 `sh run.sh`。需本機已存在 kong/kong-gateway:3.10.0.0。每次建立一個 DB-less 單 worker 容器，停用網路、只讀掛載此目錄、不發布埠。Admin、Proxy、合成上游都走容器 loopback。結束由 Docker --rm 回收，無共用資料卷。[實測輸出](../../../../../../lab/b1/gateway/evidence.txt)含讀回內容、拒絕原因、累計次數（原上游/額外 API）、階段及 jq 比對。P0 目錄當時不存在，本次用 mock.conf 獨立計數。僅涵蓋 Enterprise 3.10.0.0 無授權模式，OSS、3.11、3.13+ 未驗證。

## P2 通過的子集

test.lua 用 POST /config 載入 Route。nodes 採 record 陣列、type 列舉與 custom_validator，call 只允許 service，jq 只允許 jq 程式，另可帶 inputs 字串對照。合法設定 201，GET /routes/probe/plugins 200，保留 customer.body，未填的選用欄位讀回為 null。未知型別、call 缺 service、jq 混入 service、缺 id 皆 400。此版本 POST /schemas/plugins/b1/validate 曾回 404，因此負例也走完整載入。未涵蓋遞迴區塊、引用解析或完整 IR。handler 依測試路徑固定動作，未執行設定中的節點圖。

| POST 路徑 | 階段與結果 | 原上游增量 | 額外 API 增量 |
|---|---|---:|---:|
| aggregate | access 呼叫 API 後直接回 200 | 0 | 1 |
| pre | access 改寫本文，上游實收 pre=true，200 | 1 | 0 |
| post | response 取得緩衝本文後再呼叫 API，200，保留 trace 空陣列 | 1 | 1 |
| text、large 各一次 | text/plain、4098 bytes JSON 各由實驗政策回 502 | 各 1 | 0 |
| fail | 上游 503 原樣回傳，重試設定 0 | 1 | 0 |
| other | 同 Service 不同 Route，無 b1 階段，200 原文 | 1 | 0 |

上游實收 HTTP/1.1。response 取得完整本文後才檢查 1024 bytes，無法限制緩衝時的記憶體。未驗證串流、HTTP/2、gRPC、壓縮及超時。初測在 response 呼叫 kong.response.set_raw_body 回 500（僅 body_filter 可用），改用 kong.response.exit 成功。cjson 解碼再編碼曾把 [] 變成 {}，目前驗證後嵌入原 JSON。正式版仍需處理格式錯誤與 API 失敗。

## P3 委派受阻，內部引擎有精度限制

- GET /schemas/plugins/jq 可讀，預設兩方向 application/json、回應 200，五個布林選項僅 compact_output 為真。b1 優先序 1100，delegate 路徑略過自身轉換。同 Route 加入 jq 後 /config 回 400，訊息為 enterprise only plugin。未送委派流量，順序與轉換次數未知。取得授權後驗上游只追加 req 一次、客戶端依序收到 req、res 各一次。boxer-jq 共存、逐位元組相容性及動態順序待驗。指定外掛缺件、重複綁定或順序不明時應阻擋發布。具名中間資料留在內部引擎。
- cases.json 每列為名稱、程式、原始 JSON、預期序列化結果陣列。ERROR 與 LIMIT 是測試標記。容器內獨立 resty 使用 LuaJIT 2.1.0-20240815 FFI 載入 libjq.so.1.0.4（檔名，未確認上游發行版），無額外編譯。九案八符，合併只留下 P001，零筆、多筆、null、空陣列可區分。9007199254740992 加一仍為原值，精度未通過。大整數識別碼應使用字串。
- 第三筆結果即停止取值並釋放狀態，只驗證輸出筆數中止。無法中斷單次 jq_next 卡住或限制 CPU、記憶體與外部存取。僅跑固定測資。FFI 依賴 jv ABI，逐次編譯，尚未進入 Kong worker。建議保留 libjq 為候選，完成版本鎖定、資源隔離與跨引擎比對前不開放任意程式。Go 未在本次隔離容器驗證，可重用 cases.json。
