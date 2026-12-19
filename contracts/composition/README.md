# B1 P5 與 P3 的 Go 驗證

在 contracts 目錄重跑 `CGO_ENABLED=0 go test -count=1 -timeout 15s -v ./composition`。Go 1.23.12 darwin/arm64、yaml.v3 v3.0.1、gojq v0.12.17 通過。整個模組的 `go test ./...` 也通過，既有 httptest 需允許本機監聽。

## P5

以 `Parse[Flow]`、`Parse[Environment]`、`Parse[Suite]` 讀取[三份範例](../../docs/composition/examples/)。Source 留存 YAML 節點、順序、註解與位置。變更 editor.positions 不影響 Spec。把原始解析結果交給 `Validate(flow, env, allow)` 和 `ValidateSuite(suite, flow, env)`。allow 必須明確核准每個引用的服務與 URL，未提供時拒絕。套件不連線。

| 單處變更 | Go 診斷位置 | 原因 |
|---|---|---|
| customer.body 改成 unknown.body | composition.yaml 28:19，compose inputs.customer | 來源不存在 |
| customer 的 id 改讀 compose | composition.yaml 28:19，compose inputs.customer | 回到 customer 形成循環 |
| 移除 policy-api 綁定 | composition.yaml 20:16，policies service | 缺少環境綁定 |
| policy-api 換成未授權網域 | environment.yaml 12:12，policies services.policy-api.url | 目的地被拒 |

僅涵蓋 boxer/v1 aggregate 的 call、jq、response 與 after。TestSuite 檢查目標名稱、案例名稱與方法、呼叫引用及空 mock 序列。案例用合成資料比對路徑、宣告次數及回應，未執行 HTTP 或並行排程。proxy、SubFlow、未使用節點警告與部署能力檢查留待後續。引用欄位、診斷格式、服務授權介面尚未定版。

## P3

建議保留純 Go 引擎作為流程內 jq 候選。active-only 合併與篩選得到 HTTP 200、application/json、`{"id":"C001","name":"Alice","activePolicies":["P001"]}`。另驗證追加一次、型別錯誤、超過 2⁵³ 的整數加法、null 和空陣列。

- single 僅接受一筆。array 零筆回空陣列，超出指定筆數即拒絕整批。first 取首筆，暫定零筆報錯。
- RunJQ 使用 context。預先取消、50 ms 期限中止無輸出無限迴圈、無限輸出超過兩筆上限皆通過。期限不涵蓋強制打斷編譯或單次昂貴運算，筆數限制也無法限制單筆大小及記憶體。
- 未驗證 Lua、Kong、企業版委派、HTTP 本文外掛順序及共存時的實際轉換次數。
