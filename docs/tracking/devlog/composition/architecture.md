# Boxer 架構與流程圖

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../README.md)。

[系統規格](spec-design.md) · [編譯契約](program-contract.md) · [執行規格](../managed/composition-runtime.md) · [派工](tasks.md)

這組圖描述第一階段目標。實線代表主要資料或操作路徑，虛線表示選配關係或回傳。各圖從不同角度回答一個問題。

## 1. 使用者在哪裡編輯，線上流量依賴什麼？

```mermaid
flowchart LR
  M[Kong Manager 實例] --> E[共用編輯器]
  L[本機專案] --> E
  E --> S[Boxer YAML]
  S --> C[驗證與編譯]
  E -.-> A[選配管理服務]
  A -.-> DB[(草稿與發布紀錄)]
  A -.-> C
  C --> K[Kong 外掛設定]
  C --> G[Go 原始碼與建置]
  K --> GW[Gateway 與 Boxer]
  G --> GO[獨立 HTTP 服務]
  U[呼叫端] --> GW
  U --> GO
```

兩個線上入口是可獨立部署的目標。管理服務不在請求路徑。完整來源保存於本機專案或受管草稿。僅有 Gateway 執行設定時不能假設註解、座標、子流程來源仍在。

## 2. 一份設計如何交付兩個目標？

```mermaid
flowchart TD
  S[Composition 與固定版本子流程] --> V[版本與欄位驗證]
  V --> D[建圖與展開相依]
  E[環境與目標能力] --> P[解析服務與套用政策]
  D --> P
  P --> Q{目標可執行嗎}
  Q -->|否| X[回報節點與欄位並保留草稿]
  Q -->|是| I[正規化執行模型]
  I --> K[輸出外掛與綁定設定]
  I --> G[產生 Go 處理器與服務]
  T[TestSuite] --> H[比對模擬與實際輸出]
  K --> H
  G --> H
```

先做不需環境的語法與相依檢查，再逐目標套用能力與資源限制。測試資料只流向驗收工具。正式輸出不攜帶畫布、Pin Data、Mock 或機密值。

## 3. 如何決定是否轉送原上游？

```mermaid
flowchart TD
  R[收到請求] --> A[核對綁定與前置政策]
  A --> B[建立期限與呼叫預算]
  B --> C[執行請求階段節點]
  C --> F{已產生最終回應嗎}
  F -->|是| Z[送出唯一回應]
  F -->|否且為代理| U[組裝 Service Request]
  U --> O[送往原上游]
  O --> S[取得 Service Response]
  S --> W[執行回應階段節點與額外呼叫]
  W --> Z
  C -.-> H[節點備援或流程錯誤處理]
  W -.-> H
  H --> Z
```

直接聚合缺少回應路徑時在編譯期拒絕。硬限制耗盡直接停止。代理流程必須在送出本文前完成加工。B1 實測 Kong 的可用階段、緩衝與額外呼叫，禁止用第二次呼叫原上游模擬回應加工。

## 4. 如何保證 jq 只做一次？

```mermaid
flowchart TD
  N[一個 jq 轉換] --> D{目標與處理位置}
  D -->|Go| G[Go 端 jq 引擎]
  D -->|Kong 中間值或內建處理| L[Boxer 內部 jq 引擎]
  D -->|要求委派 HTTP 本文| V{已確認外掛與順序嗎}
  V -->|否| X[拒絕部署並回報差異]
  V -->|是| P{環境指定外掛}
  P -->|社群版| C[boxer-jq]
  P -->|企業版| K[jq]
```

圖中是編譯與部署選擇。委派由 Gateway 依其階段執行，不依賴直接呼叫另一外掛的私有函式。編譯輸出應標記每段轉換的負責方。用追加陣列元素等重複執行會改變結果的案例驗證。

## 5. 管理端如何判定生效？

```mermaid
sequenceDiagram
  participant E as 編輯器
  participant M as 管理服務
  participant C as Kong 管理端
  participant D as 資料平面
  E->>M: 儲存草稿與基準版本
  E->>M: 驗證目標並預覽差異
  M->>C: 讀取綁定及外掛能力
  C-->>M: 實例與現況
  M-->>E: 候選摘要及變更清單
  E->>M: 確認發布與冪等鍵
  M->>M: 重驗權限與摘要並保存快照
  M->>C: 套用已確認的變更
  C-->>M: 回報管理端結果
  M->>D: 逐節點查證版本與行為
  alt 全數符合
    M-->>E: 已生效
  else 不一致或缺少證據
    M-->>E: 部分生效或待查證
  end
```

僅適用受管寫入。DB-less 依環境交付宣告式設定，再以相同原則核對生效。回滾從舊快照建立新發布。變更遇到外部修改時停止並重做差異比較。

## 6. 客戶概覽的可重現流程

```mermaid
sequenceDiagram
  participant U as 呼叫端
  participant B as Boxer 或 Go
  participant C as 客戶服務
  participant P as 保單服務
  U->>B: GET /customers/C001/overview
  par 客戶
    B->>C: GET /customers/C001
    C-->>B: Alice
  and 保單
    B->>P: GET /customers/C001/policies
    P-->>B: P001 有效與 P002 無效
  end
  B->>B: 依具名輸入合併並篩選有效保單
  B-->>U: 200 Alice 與 P001
```

[測試資料](../../../composition/examples/tests.yaml)刻意安排保單先完成。驗收核對兩次外部呼叫、零次原上游轉送，以及回應沒有 P002。圖中平行區塊的書寫順序不限制完成順序。
