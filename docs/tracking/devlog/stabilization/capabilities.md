# 目標能力契約與案例表

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../README.md)。

[規格](spec-design.md) · [流程圖](architecture.md) · [重現](reproduction.md) · [驗收](validation.md)

## R0 與 R2 的靜態判定

下表是預期的**靜態判定**。變體均由 [C001](../../../composition/examples/composition.yaml) 單獨修改，沿用[範例環境](../../../composition/examples/environment.yaml)。通過表示可繼續後續檢查，未保證目的地可用或上游接受請求。

| 案例／變體 | 相對於 C001 的修改 | 共用語意 | Kong 目標 | 判斷依據 |
|---|---|---|---|---|
| R0-01 / handler | 新增有效的 `spec.onError.jq` | 通過 | 拒絕 | 產物沒有流程錯誤處理欄位，不能丟棄 |
| R0-01 / syntax | 同一位置改為無效 jq，例如 `[` | 拒絕 | 不進入 | 保留原始語意診斷 |
| R0-02 / extra | customer 的 `inputs` 加入 `body: request.body` | 通過 | 拒絕 | GET Call 的 path 沒有 `{body}` |
| R0-02 / renamed | 將 customer 的 `{id}` 改成 `{body}`，輸入改為唯一的 `body: request.path.id` | 通過 | 通過 | 名稱對應完整路徑區段 |
| R0-03 / baseline | 原始案例，含 response 的 `inputs.body` | 通過 | 通過 | 限制只適用 Call |
| R0-03 / mixed | 一份合法流程加一份不支援流程，名稱和路由均不同 | 通過 | 拒絕整批 | 不得留下部分可部署的檔案 |

R2-03 增補 [repeated](../../../../contracts/composition/testdata/targets/repeated.yaml) 及 [repeated-call](../../../../contracts/composition/testdata/targets/repeated-call.yaml)。同一路徑重複完整參數分段時，共同語意仍接受，Go 與 Kong 產生器各自拒絕。不同路徑各自計算，大小寫有別。

R0 的檢查透過 [konggen](../../../../contracts/composition/konggen/write.go) 共同入口呼叫。先保留既有的來源、名稱與路由檢查，再於組態建立時檢查流程欄位和各節點。流程層與節點層的 `onError` 分開判斷。辨認 `{body}` 需按 [Lua parameters](../../../../kong/plugins/boxer/graph.lua) 的完整區段語意，不能只搜尋子字串。Go 的 `call` 另允許本文輸入，不得全域禁止。

### 拒絕時的可觀察行為

- CLI 使用現有錯誤通道。兩個新反例須能辨識 `kong`、來源檔、欄位與原因。有節點時帶 ID，有來源時保留行列。不可輸出環境內容或完整 jq。建議操作分別為選用支援流程錯誤處理的目標、核對路徑參數與本文需求。
- 呼叫 `validate --target kong` 和 `generate kong` 的結束碼均為 4。CLI 的既有輸出衝突、一般語意、I/O 錯誤維持原分類。受管端保留原有錯誤封裝與授權，不新增對外欄位。
- 不寫入新產物，不主動聯絡上游或控制面，不修補原始 YAML。Go、WASM 與 CLI Mock 以修正前同一輸入的結果為對照。

## R2 如何維護規則

| 責任 | 程式位置 | 必要條件 |
|---|---|---|
| 語意與來源 | [composition](../../../../contracts/composition/validate.go) | 節點、引用、相依、授權回呼與額度。保留原始 YAML，區分省略、零值及無效值 |
| Go 轉換 | [Go 限制](../../../../contracts/composition/gogen/capabilities.go) | 保留原始與型別化來源的檢查、標頭與快取限制。簡易模板不適用時仍可走完整執行器 |
| Kong 轉換 | [Kong 限制](../../../../contracts/composition/konggen/capabilities.go) | 逐項核對 mode、method、path、節點欄位、引用、retry、狀態與標頭。檢查不改寫輸入 |
| Gateway 載入 | [schema.lua](../../../../kong/plugins/boxer/schema.lua) 與 [graph.lua](../../../../kong/plugins/boxer/graph.lua) | 直接送入的設定也需檢查結構、綁定、上限與圖相依，不信任產物來源 |

**內部介面。** 各產生器在原套件內使用私有函式，讀入既有 Document、環境及該目標已解析的資料，回傳首個錯誤或可繼續的結果。目標規則不執行網路與磁碟操作。保留原有驗證與衝突順序。禁止把平台依賴放入會被 [RuntimeSources](../../../../contracts/composition/sources.go) 複製的共用套件。無新增公開 Plan 格式、動態外掛登錄或資料表。

**案例來源。** IR 維護[測試專用清單](../../../../contracts/composition/testdata/targets/cases.yaml)，從根目錄執行 `go -C contracts test ./composition -run TargetCases` 可檢查清單與目標輸出。每筆包含 `id`、`variant`、`flow`、`environment`、選用的 `suite`、`semantic` 及 `targets`。路徑相對於清單，僅指向版控內的合成測資。Go、Kong 都必須明列預期，拒絕時附 `field` 與適用的 `node`。以下為清單節錄。

```yaml
- id: R0-02
  variant: extra
  flow: extra.yaml
  environment: ../../../../docs/composition/examples/environment.yaml
  semantic: accept
  targets:
    go: {decision: accept}
    kong: {decision: reject, node: customer, field: inputs.body}
```

共用語意拒絕時兩個目標均標 `not-run`。清單讀取失敗、重複案例、漏列目標或缺檔應使測試失敗。實際執行結果另記於驗收證據，不回填預期值。新增能力先提交最小正反例，再改實作。若 Lua 不接受已產生的設定，建立獨立缺陷卡，保留失敗證據並暫停該能力放行。
