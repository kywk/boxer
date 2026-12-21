# Boxer YAML 與執行契約

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../README.md)。

[系統規格](spec-design.md) · [節點](../managed/node-spec.md) · [執行與資源限制](../managed/composition-runtime.md) · [jq 相容性](../managed/jq-compatibility.md)

## 使用者維護的檔案

依 [ADR 0018](../../../architecture/adr/0018-composition-source.md) 與 [ADR 0019](../../../architecture/adr/0019-dependency-execution.md)，每個組合流程以一份版本化 YAML 定義一項操作。資料引用建立相依性，控制規則另行宣告。編輯器、CLI 與產碼工具共用同一來源，禁止要求使用者再同步修改內部執行計畫。

**以下是可驗證的候選格式。** 具體欄位拼法、內部結構、錯誤代碼及 Kong Schema 尚待原型驗證。現有 [planVersion 1](../managed/program-contract.md) 無法直接載入這些檔案。舊 IR 的版本號也不能當成 Boxer YAML 的版本。

| 檔案 | 責任 | 部署時的處理 |
|---|---|---|
| [composition.yaml](../../../composition/examples/composition.yaml) | 定義 GET /customers/{id}/overview，並行查詢客戶與保單後以 jq 合成回應 | 入口用於路由，執行內容交給目標轉接器，移除 editor |
| [environment.yaml](../../../composition/examples/environment.yaml) | 用邏輯服務名稱對應目的地，指定 Kong 外掛 | 只取所需綁定。範例使用保留的無效網域，實機測試換成隔離測試服務 |
| [tests.yaml](../../../composition/examples/tests.yaml) | 以流程與環境名稱選取測試目標，提供合成輸入、逐次回應及斷言 | 不隨流程部署。實機目標由測試伺服器重現 mocks，禁止將 mock 寫入外掛或產生的服務 |

獨立測試案例 active-only 使用 C001。保單先完成，仍須等客戶資料齊備才計算 compose。兩支服務各收到一次 GET，客戶端收到 HTTP 200 與 `application/json`，本文為 `{"id":"C001","name":"Alice","activePolicies":["P001"]}`。兩個模擬延遲只用來控制先後，不以毫秒精確相等當成驗收條件。

## 候選欄位與解析規則

- 每份文件包含 `apiVersion: boxer/v1`、`kind`、`metadata.name` 與 `spec`。同一專案內用 kind 與 name 配對識別資源。只接受 JSON 可表示的值與字串鍵，拒絕重複鍵、未支援的版本及未知執行欄位。可保留無效草稿供修復，不能部署。
- Composition 的 endpoint 指定 method 與 path。aggregate 直接回應。proxy 另以 upstream 指定原上游的邏輯名稱，用 Service Request 與 Service Response 標示唯一轉送點。原上游的身分與綁定必須符合現有 Route 或 Service。服務層套用時，若其他操作也會被攔截且無法限定範圍，阻止發布。
- 節點必填 id、type。建議 id 使用英文字母起首，後接英數與底線，區塊內唯一。保留 request、service_request、service_response、response 四個系統名稱。範例的 result 是產生最終回應的節點，對應畫布 Response。
- inputs 的鍵為節點內的名稱，值為來源引用。request.path.id 指入口參數，customer.body 指呼叫回傳本文，compose 指整個 jq 結果。引用只解讀名稱與欄位，複雜取值交給 jq。缺少欄位與明確的 JSON null 有別。前者在無明確備援時報錯。
- HTTP Call 的 service 指向環境名稱。path 的每個佔位符必須有同名輸入，按單一路徑區段編碼，查詢參數另行編碼。端點或服務路徑缺值時不得派送。明文憑證不得進入文件、輸出或診斷。
- jq 的具名輸入組成物件。single 要求一筆，零筆或多筆為節點錯誤。array 收集全部，零筆得空陣列。first 取首筆，零筆建議報錯。這些模式不屬於獨立 jq 外掛設定。
- 建議以 after 宣告額外順序相依、以 requiredEffect 標記結果未被引用仍須執行的副作用。只啟用選中路徑。平行分支不能跨區塊偷讀中間值，分支合併後只能引用所有可達路徑都有定義的輸出。
- SubFlow 以 name、不可變 revision 與具名輸入引用，宣告公開的輸入及輸出。展開時給內部節點加上呼叫位置前綴，保留原檔及節點位置，拒絕直接或間接遞迴。測試案例以展開後的完整位置區別多次引用。
- TestSuite 的 mocks 按呼叫嘗試順序取樣，預設耗盡即回報測試資料錯誤。expect.calls 比對各節點的呼叫次數、方法、路徑，不要求互不相依的呼叫按固定順序完成。回應標頭名稱忽略大小寫，JSON 物件忽略鍵順序，陣列保留順序。

## 編譯與產物

| 步驟 | 輸出與必要檢查 |
|---|---|
| 讀取 | 保留註解、欄位順序與行列對照，另建型別化模型。畫布位置與測試資料不影響執行 |
| 解析 | 驗證入口衝突、操作授權、環境別名、目的地與認證參照。固定子流程版本再展開 |
| 建圖 | 合併資料與控制相依，檢查環路、分支可見性、階段逆流、重複回應及遺失輸出。找出回應與必要副作用依賴的節點，未使用節點提示警告 |
| 正規化 | 產生入口、階段、節點、輸入引用、前置條件、錯誤路徑、有效限制與所需能力。拒絕靜態即可判定超限的流程，保留執行期動態檢查 |
| 目標檢查 | 依執行目標版本、外掛、引擎與環境能力逐項檢查。只封鎖不相容目標，禁止靜默省略節點或替換外掛 |
| 輸出 | 固定同批無相依節點的序列化順序，保留具語意的分支順序。分別記錄流程摘要、環境綁定版本、編譯器版本及目標產物摘要，發布前核對預覽結果 |

範例內部相依表如下。表中同列代表可同時啟動，實際並行度受資源上限控制。

| 階段 | 節點 | 等待來源 |
|---|---|---|
| 收件 | request | 無 |
| 查詢 | customer、policies | request.path.id |
| 轉換 | compose | customer.body、policies.body |
| 回應 | result | compose |

**Kong** 將入口映射至專屬 Route，將可讀的執行子集映射至 boxer 設定。以 schema.lua 及 Lua 端驗證直接撰寫的 config。驗證多型節點、巢狀區塊與 Admin API 往返，若失敗須記錄不相容欄位並調整映射。範例的 compose 是中間轉換，由內部引擎執行。環境的 plugins.jq 僅選擇明確委派時的外掛，不能讓範例再轉換一次。缺少指定的必要外掛或執行順序不符時阻止發布。

**Go** 依同一相依表產生可讀的處理器、服務介面及路由。proxy 模式生成反向代理，aggregate 模式直接回應。多流程合併時先檢查方法與路徑衝突。產物不得依賴 Kong 或管理服務。以建置後的程式對隔離上游執行相同斷言。

## 最小驗證

由儲存庫根目錄使用 Ruby、jq 執行下列命令。這只檢查範例解析、關聯、路徑、具名輸入及 jq 結果，完整編譯器與四目標驗收另見[驗收計畫](validation.md)。

```sh
ruby -ryaml -rjson -ropen3 <<'RUBY'
flow, env, suite = %w[composition environment tests].map do |file|
  YAML.safe_load(File.read("docs/composition/examples/#{file}.yaml"))
end
test = suite.fetch("spec")
raise unless test["composition"] == flow.dig("metadata", "name")
raise unless test["environment"] == env.dig("metadata", "name")
nodes = flow.dig("spec", "nodes").to_h { |n| [n.fetch("id"), n] }
test.fetch("cases").each do |c|
  endpoint = flow.dig("spec", "endpoint")
  raise unless c["request"] == {"method"=>endpoint["method"], "path"=>endpoint["path"].sub("{id}", "C001")}
  jq = nodes.fetch("compose")
  input = jq.fetch("inputs").transform_values do |ref|
    id, field = ref.split(".")
    call = nodes.fetch(id)
    env.fetch("spec").fetch("services").fetch(call.fetch("service"))
    raise unless call.dig("inputs", "id") == "request.path.id"
    expected = c.fetch("expect").fetch("calls").fetch(id)
    raise unless expected == {"count"=>1, "method"=>call["method"], "path"=>call["path"].sub("{id}", "C001")}
    c.fetch("mocks").fetch(id).first.fetch(field)
  end
  output, result = Open3.capture2("jq", "-c", jq.fetch("jq"), stdin_data: JSON.generate(input))
  raise unless result.success? && output.lines.size == 1
  response = nodes.fetch("result")
  raise unless response.dig("inputs", "body") == "compose"
  actual = response.slice("status", "headers").merge("body"=>JSON.parse(output))
  raise unless actual == c.fetch("expect").fetch("response")
  puts "#{c.fetch('name')} OK"
end
RUBY
```

反例測試應各自修改一處，檢查診斷包含原檔、節點、欄位、原因與目標。將 compose 的來源改成不存在的節點、將 customer 的輸入指回 compose、刪除 policy-api 綁定，均應阻止產出。只改 editor.positions 則應保持相同執行內容。
