# Composition 流程契約

[English](composition.en.md)

## 三份來源

以 [composition.yaml](../composition/examples/composition.yaml) 定義 `apiVersion: boxer/v1`、`kind: Composition`、`metadata.name` 與 `spec`。`spec.endpoint` 指定方法及路徑，`spec.mode` 指定執行模式，`spec.nodes` 列出節點。`editor.positions` 只決定畫布座標。

[environment.yaml](../composition/examples/environment.yaml) 將服務名稱對應到位址。[tests.yaml](../composition/examples/tests.yaml) 提供輸入、Mock 與斷言。切換環境時重新驗證目標和允許的服務，保留三份原始檔供後續編輯。

## 資料如何流動

`GET /customers/{id}/overview` 透過 `request.path.id` 把同一個 id 交給 customer 與 policies。compose 節點的 `inputs` 將 `customer.body` 和 `policies.body` 分別命名為 customer、policies。jq 可用 `.policies.items[] | select(.active == true)` 選取有效保單。result 節點以 `inputs.body: compose` 取回結果並設定 HTTP 狀態碼。

節點以 ID 引用資料。執行順序由相依關係決定。只有條件選到的來源才因該條件而執行，其他節點若直接引用未選中的來源，仍會觸發它。

| 節點 | 設定與結果 |
|---|---|
| call | 使用邏輯服務、方法、路徑與具名輸入，後續可引用 status 或 body |
| jq | 對具名輸入求值。single 要求恰一筆，first 取第一筆，array 收集多筆 |
| branch | jq 必須產生布林值，選擇 then 或 else 的引用 |
| switch | jq 產生單一字串、數值或布林值，轉成字串比對 cases，找不到鍵時使用 else |
| merge | named 以 inputs 命名，object、array、byKey 取 branches，byKey 另指定 key |
| service_request | proxy 模式可在轉送前準備請求本文，回應階段可讀取 `service_response.body` |
| response | 指定回應狀態、標頭及本文來源 |

數值精度或表示法可能影響跨引擎比對。識別碼及高精度數字請使用字串。完整組合見[條件分支與合併範例](../../contracts/composition/testdata/targets/flow-control.yaml)。請分別驗證 [Go 與 Kong 能力](../requirements/capabilities.md)，再依[快速入門](../guides/quickstart.md)產生目標檔案。

## Kong 執行預算

每張圖上限 50 個節點。maxCalls 預設及上限為 30，包含代理及每次重試。maxConcurrent 預設 2、上限 10。timeoutMs 預設 3000，整體最多 10000 毫秒，單次 GET 最多 3000 毫秒。請求、每次上游回應與 jq 輸入輸出各限 256 KiB。

代理開始後，流程期限無法中斷 Kong 已送出的請求。請另設 Service 連線及讀寫逾時與入口本文上限。詳見[圖設定](../../kong/plugins/boxer/README.md)和 [Go 執行器](../../contracts/composition/README.md)。
