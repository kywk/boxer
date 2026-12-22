# 流程目標能力

[English](capabilities.en.md)

使用 `boxer validate` 分別指定 `--target go` 與 `--target kong`。Mock 通過後仍需檢查目標是否能保留所有欄位。

| 功能 | Go 服務 | Kong boxer |
|---|---|---|
| 客戶概覽、jq、branch、switch、merge、response | 可產生服務 | 可產生聚合圖 |
| 呼叫輸入 | 可使用本文 | call 限 GET，輸入對應完整路徑參數，不接受自訂請求標頭 |
| 同一路徑重複參數 | 拒絕 | 拒絕 |
| 部署輸出 | Go 套件與 cmd/server | kong.yaml 與 dependencies.yaml |

Kong aggregate 綁定 GET Route。proxy 使用 service_request，支援 GET、POST、PUT、PATCH、DELETE。圖內 call 與代理方法的限制不同。詳見[目標檢查](../../contracts/composition/konggen/capabilities.go)與[外掛設定](../../kong/plugins/boxer/README.md)。

Kong 產生器另檢查 jq 程式長度（最多 4096 位元組）。response 若指定標頭，只接受 `Content-Type: application/json`。

## 靜態判定案例

下表是預期的**靜態判定**。變體均由 [C001](../composition/examples/composition.yaml) 單獨修改，沿用[範例環境](../composition/examples/environment.yaml)。通過表示可繼續後續檢查，未保證目的地可用或上游接受請求。

| 案例／變體 | 相對於 C001 的修改 | 共用語意 | Kong 目標 | 判斷依據 |
|---|---|---|---|---|
| handler | 新增有效的 `spec.onError.jq` | 通過 | 拒絕 | 產物沒有流程錯誤處理欄位，不能丟棄 |
| syntax | 同一位置改為無效 jq，例如 `[` | 拒絕 | 不進入 | 保留原始語意診斷 |
| extra | customer 的 `inputs` 加入 `body: request.body` | 通過 | 拒絕 | GET Call 的 path 沒有 `{body}` |
| renamed | 將 customer 的 `{id}` 改成 `{body}`，輸入改為唯一的 `body: request.path.id` | 通過 | 通過 | 名稱對應完整路徑區段 |
| baseline | 原始案例，含 response 的 `inputs.body` | 通過 | 通過 | 限制只適用 Call |
| mixed | 一份合法流程加一份不支援流程，名稱和路由均不同 | 通過 | 拒絕整批 | 不得留下部分可部署的檔案 |

[repeated](../../contracts/composition/testdata/targets/repeated.yaml) 及 [repeated-call](../../contracts/composition/testdata/targets/repeated-call.yaml)。同一路徑重複完整參數分段時，共同語意仍接受，Go 與 Kong 產生器各自拒絕。不同路徑各自計算，大小寫有別。

檢查透過 [konggen](../../contracts/composition/konggen/write.go) 共同入口呼叫。先保留既有的來源、名稱與路由檢查，再於組態建立時檢查流程欄位和各節點。流程層與節點層的 `onError` 分開判斷。辨認 `{body}` 需按 [Lua parameters](../../kong/plugins/boxer/graph.lua) 的完整區段語意，不能只搜尋子字串。Go 的 `call` 另允許本文輸入，不得全域禁止。

拒絕時 CLI 回報來源與原因。請修正原始 YAML，再依[快速入門](../guides/quickstart.md)重新產生整批檔案。
