# Boxer 架構與流程圖

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../README.md)。

本頁描述原受管架構。新版請見[雙模式架構與流程圖](../composition/architecture.md)。

[系統規格](spec-design.md) · [管理介面](control-plane-spec.md) · [執行規格](runtime-spec.md)

## 1. 部署邊界

```mermaid
flowchart TB
  subgraph Management[管理網段]
    IdP[企業 SSO] --> Manager[Kong Manager]
    IdP --> UI[Boxer Editor]
    Manager -. 入口依版本驗證 .-> UI
    UI --> Server[Boxer Server]
    Server --> DB[(Boxer PostgreSQL)]
    Server --> Compiler[驗證與編譯模組]
    Compiler --> Export[獨立 Go 或 Lua 匯出]
    Server -->|受管發布| CP[Kong Admin API]
    Manager --> CP
  end
  subgraph Traffic[請求處理網段]
    Client[呼叫端] --> Route[專屬 Route]
    Route --> Policy[驗證 授權 限流]
    Policy --> Plugin[Boxer Lua Runtime]
    Plugin -->|預設| GW[核准的 Gateway API]
    GW --> Backend[後端服務]
    Plugin -->|另行授權| Direct[直接連線的服務]
    Plugin -->|解析認證參照| Vault[秘密管理服務]
    Plugin -->|組合回應| Client
  end
  CP -->|路由與政策| Route
  CP -->|實例設定與完整計畫| Plugin
```

Traditional 可在同一 Kong 節點承擔管理、代理職責。Hybrid 由控制平面分發設定至資料平面。Boxer Server 的背景發布工作與編譯器先共用一個 Go 服務。停止管理服務不應中斷線上執行，外部認證、秘密管理與後端仍有各自的可用性需求。

## 2. 安裝與工作區入口

```mermaid
flowchart TD
  A[平台部署共用 boxer 外掛] --> B[確認各節點版本與 Schema]
  B --> C[工作區管理員設定授權與服務目錄]
  C --> D{進入方式}
  D -->|Boxer 首頁| E[建立端點草稿]
  D -->|從既有 Route 或實例進入| F[核對工作區與實例 ID]
  F --> G{已有綁定嗎}
  G -->|有| H[開啟原流程]
  G -->|無| I[確認專屬範圍與來源]
  I -->|可安全接入| E
  I -->|無原始設計或非專屬| J[唯讀檢視並交由管理員處理]
  E --> K[編輯與模擬]
  H --> K
  K --> L[由 Publisher 發布]
```

- 依[安裝指南](https://developer.konghq.com/custom-plugins/installation-and-distribution/)將同版 Lua 套件與依賴部署到 Traditional 節點或自管 Hybrid 的 CP、DP，將 boxer 加入原有 plugins 清單。確認載入後才開放實例。安裝不建立 Global 實例。
- [schema.lua](https://developer.konghq.com/custom-plugins/schema.lua/) 限制 HTTP 類型、設定格式、計畫版本與大小。拒絕非專屬綁定的能力需在管理端和目標 Kong 版本驗證。建議設定以 planVersion、flowId、revision、planHash 及完整計畫組成，計畫可先試用正規化 JSON 字串，反序列化後依結構驗證，避免每次請求重新編譯。
- [handler.lua](https://developer.konghq.com/custom-plugins/handler.lua/) 提供 VERSION、PRIORITY 及 access。依實際外掛清單選優先序，先驗證、授權、限流，再由 Boxer 直接回應。[提前結束 access](https://developer.konghq.com/gateway/pdk/reference/kong.response/) 會略過該階段剩餘外掛，須另驗回應過濾與稽核。
- 建議每個 worker 使用有上限的已驗證計畫快取，以實例 ID、計畫版本與摘要隔離。更新換鍵，解析失敗回受控錯誤並告警，禁止繼續轉送。無效版本或外掛未載入時，於流量入口隔離該節點。
- Manager 的動態連結未獲證實。若不可用，使用 Boxer 首頁依 Workspace、Route 或實例搜尋。連結只攜帶識別碼，Server 重新授權。

## 3. 從儲存到發布

```mermaid
sequenceDiagram
  actor Dev as 開發人員
  participant UI as Editor
  participant S as Boxer Server
  participant DB as PostgreSQL
  actor Pub as 發布人員
  participant CP as Kong 管理端
  participant DP as 代理節點
  Dev->>UI: 編輯與測試
  UI->>S: 儲存草稿 If-Match
  S->>DB: 比對版本後寫入
  S-->>UI: 新版 ETag 或 412
  Pub->>S: 發布指定草稿與冪等鍵
  S->>CP: 檢查路由與外掛現況
  S->>S: 重驗權限、能力、依賴並編譯
  S->>DB: 同一交易寫入版本、作業及稽核
  S-->>Pub: 202 與 deploymentId
  S->>CP: 背景工作核對指紋後套用
  CP-->>S: 讀回目標設定
  CP->>DP: 分發設定
  S->>DP: 逐節點查證實際版本
  alt 全部確認
    S->>DB: ACTIVE
  else 有新舊版本並存
    S->>DB: PARTIAL
  else 證據不足
    S->>DB: UNKNOWN
  end
  Pub->>S: 查詢部署結果
```

CP 分發和讀回可交錯。逐節點查證是待實測的介接能力，不能用一次負載平衡後的成功回應代表所有節點。回滾以舊快照建立新作業，沿用同一路徑。失敗與補償依[狀態表](control-plane-spec.md)。

## 4. 聚合執行範例

```mermaid
flowchart LR
  Start[取得客戶識別碼] --> Fork{平行派送}
  Fork --> A[客戶 必要]
  Fork --> B[保單 必要]
  Fork --> C[優惠 選用]
  A -->|成功| Join[等待並依名稱收集]
  B -->|成功| Join
  C -->|成功| Join
  C -->|失敗| F[以空陣列替代]
  F --> Join
  A -->|失敗| Err[必要呼叫失敗]
  B -->|失敗| Err
  Err --> Handler[流程錯誤處理器]
  Handler --> Error[受控錯誤回應]
  Join --> Map[欄位對應]
  Map --> OK[輸出 JSON]
```

圖中為平行版本範例，必要分支錯誤依 all 策略彙整後只處理一次，不得同時輸出成功與錯誤。各分支共用請求期限及呼叫配額。重用另一支聚合 API 需另傳可信任的剩餘預算。
