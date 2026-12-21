# Composition 穩定化架構與流程圖

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../README.md)。

[開工入口](spec-design.md) · [能力契約](capabilities.md) · [批次計畫](implementation-plan.md)

## 1. 哪些入口共用同一個判定？

實線表示主要呼叫關係，虛線表示測試比對。R0 補強 Kong 檢查，R2 將兩個產生器的目標限制分別集中在各自的 capabilities.go。

```mermaid
flowchart TD
  CLI[CLI validate 與 generate] --> V[解析與共同語意驗證]
  API[受管預覽與匯出] --> E[授權與目錄綁定]
  E --> V
  M[Editor WASM 與 CLI Mock] --> V
  V --> X[模擬執行器]
  V --> G[Go 產生器]
  V --> K[Kong 產生器]
  D[直接呼叫 WriteProject] --> K
  D --> G
  G --> GP[重驗來源與型別資料並檢查 Go 限制]
  GP --> GO[簡易模板或內嵌 Runtime]
  K --> KP[重驗來源並檢查 Kong 限制]
  KP --> Y[Kong 設定與相依清單]
  Y --> L[Lua Schema 與圖編譯]
  L --> GW[Gateway 執行]
  X -.-> Q[同案例逐項比對]
  GO -.-> Q
  GW -.-> Q
```

每次只走選定入口及目標。Mock 不執行部署檢查。驗證命令仍可使用暫存目錄，產生 Go 程式後必須建置、啟動並發送請求才算實機證據。管理服務不參與線上請求。

## 2. 一份不適用的流程如何阻止整批輸出？

```mermaid
sequenceDiagram
  participant C as 呼叫端
  participant K as konggen
  participant V as composition
  participant W as 產物寫入
  C->>K: Write 或 WriteProject
  loop 依原始流程順序，首錯即停
    K->>V: 驗證來源與環境
    V-->>K: 語意結果
    break 來源或目標限制不符
      K-->>C: 保留首個錯誤，結束本次交付
    end
    K->>K: 累積路由、服務與相依設定
  end
  K->>W: 所有流程均可轉換才寫入
  W-->>C: 交付成功或回報 I/O 失敗
```

[CLI deliver](../../../../contracts/cmd/boxer/build.go) 將能力拒絕映射為 4。[受管 renderExport](../../../../server/composition_export.go) 保留現有 target 錯誤，檔案系統錯誤仍走伺服器錯誤。能力拒絕不觸發寫檔。直接套件呼叫遇到第二個檔案的 I/O 失敗時，現行介面沒有整批原子寫入保證。

## 3. R4 要保護哪些交易順序？

```mermaid
flowchart TD
  A[確認請求及目標] --> B[開始交易並鎖定流程版本]
  B --> C{提交且命中冪等紀錄}
  C -->|是| D[核對同一預覽並回覆既有結果或衝突]
  C -->|否| E[核對來源與環境並重新產生設定]
  E --> F{能力與既有發布檢查通過}
  F -->|否| Z[回滾交易並保留既有部署]
  F -->|是| G{預覽或提交}
  G -->|預覽| H[保存有期限的預覽並提交]
  G -->|提交| I[寫入匯出紀錄並提交]
  I --> J{受管目標}
  J -->|否| K[回傳匯出結果]
  J -->|是| L[套用至控制面並記錄結果或補償]
```

此圖略去欄位檢查，以[實際發布順序](../../../../server/composition_export.go)為準。受管目標的控制面讀取檢查在交易內，寫入在提交後。提交後若外部操作失敗，依[現有復原機制](../../../../server/composition_managed.go)追蹤，不可假設資料庫回滾能撤銷外部操作。控制面接受與資料面生效分開記錄。
