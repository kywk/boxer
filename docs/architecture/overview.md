# 獨立發行架構與流程

[English](overview.en.md)

[規格](../requirements/scope.md) · [安裝契約](../guides/installation.md) · [管理契約](management-api.md) · [驗收](../requirements/validation.md)

圖中包含選配平台介面。環境驗證範圍見[交接清單](../tracking/handoff/README.md)。實線代表該路徑的呼叫或產物傳遞，虛線代表可選整合。每個目標只能選一個設定寫入端。

## 1. 設計、部署與線上請求

```mermaid
flowchart TB
  subgraph author["設計端"]
    M["Manager 轉接程式"] -.-> E["獨立 Editor 與 WASM"]
    E --> Y["Composition、Environment、TestSuite"]
    Y --> CLI["CLI 驗證與產生"]
    CLI --> Go["Go 專案"]
  end
  subgraph control["管理與部署"]
    E -.-> API["Management API"]
    API --> Store["草稿、修訂、作業、稽核"]
    API --> Job["授權、差異確認、條件寫入"]
    CLI --> Git["GitOps 管線"]
    Job --> Target["Kong 管理端或控制平面"]
    Git --> Target
    Git --> DB["DB-less 完整站台設定"]
  end
  subgraph data["每個 Gateway 節點"]
    Target --> Config["已生效的執行設定"]
    DB --> Config
    Config --> P["Boxer 外掛"]
    Client["用戶端"] --> Route["Kong Route"] --> P
    P -->|本機管線| W["隔離 jq worker"]
    W -->|受限結果| P
    P -->|核准的呼叫| S["上游服務"]
    P -->|aggregate| Response["直接回應"]
    P -->|proxy| Proxy["交由 Kong 代理一次"]
  end
```

- **部署邊界**　安裝程式負責各節點的檔案、權限、啟用清單及程序重載。流程發布只改受管的執行設定，不會安裝外掛。兩者以相容矩陣和設定指紋銜接。
- **失效邊界**　管理服務停機時，停止新發布，已生效的請求繼續使用節點設定。worker 失敗依既有錯誤契約結束該次運算，禁止改走未授權路徑或額外代理。重啟節點仍須能取得該拓撲要求的設定。
- **信任邊界**　作者只指定服務參照。平台解析環境、限制出口並設定執行預算。瀏覽器不持有 Admin API 憑證。測試資料、草稿和畫布資訊不進入 Gateway。

## 2. 同一來源如何進入不同部署環境

```mermaid
flowchart TD
  Source["固定乾淨提交與工具鏈"] --> Lua["同一份 Lua 清單產出 tar 與 rock"]
  Source --> Native["分架構建置與測試 worker"]
  Lua --> Bundle["鎖定版本、平台與相依摘要"]
  Native --> Bundle
  Bundle --> Mode{"部署環境"}
  Mode -->|允許掛載或安裝| Existing["沿用既有 Kong"]
  Mode -->|新環境| Image["預建映像"]
  Mode -->|企業基底| Build["自建衍生映像"]
  Existing --> Check{"逐節點預檢通過？"}
  Image --> Check
  Build --> Check
  Check -->|否| Stop["停止啟用並列出缺件"]
  Check -->|是| Canary["隔離節點試跑舊設定與候選設定"]
  Canary --> Pass{"流量與呼叫紀錄符合？"}
  Pass -->|是| Roll["逐批換版並核對全體節點"]
  Roll --> Sync{"所有必要節點一致？"}
  Sync -->|是| Apply["允許發布新能力並持續探測"]
  Sync -->|否| Hold["停止擴大並核對變更歸屬"]
  Pass -->|否| Hold
  Hold -->|指紋符合| Recover["先還原相容設定再回切舊工件與驗證"]
  Hold -->|發現外部變更| Manual["保持隔離並人工核對"]
```

共用資料庫的節點可能同時看見設定變更。試跑新語意須使用獨立站台或隔離的控制平面。正式叢集在混版期間只發布能力交集。安裝前的候選清單與正式簽章清單分開保存，證據必須能追到相同工件摘要。

## 3. 從指定實例編輯到流量確認

```mermaid
sequenceDiagram
  actor User as 操作者
  participant UI as Editor
  participant API as 管理服務
  participant Job as 持久化作業
  participant CP as Kong 管理端
  participant DP as 目標節點
  User->>UI: 選擇實例或從 Manager 開啟
  UI->>API: 查詢工作區、目標與實例
  API->>CP: 讀取設定與綁定
  API-->>UI: 可見快照、基準與能力
  alt 無安全寫入能力
    UI-->>User: 說明限制並提供授權範圍內匯出
  else 允許受管編輯
    UI->>API: 條件儲存草稿並驗證指定版本
    API-->>UI: 差異、測試結果與 previewId
    User->>UI: 確認差異與原因
    UI->>API: 提交 previewId 與冪等鍵
    API->>Job: 保存不可變版本與作業
    API-->>UI: 202 與 deploymentId
    Job->>Job: 重驗權限、基準與鎖
    alt 已失效
      Job-->>API: 拒絕寫入並記錄原因
    else 仍有效
      Job->>CP: 受保護更新
      alt 回應明確接受
        CP-->>Job: CP_ACCEPTED
        Job->>DP: 逐節點查證設定與流量
        Job-->>API: 回報一致、部分或無法確認
      else 寫入結果不明
        Job-->>API: UNKNOWN 並凍結後續寫入
        UI->>API: 申請 reconcile
        API->>Job: 僅讀回與探測
      end
    end
    UI->>API: 查詢部署狀態
    API-->>UI: 逐節點證據與可行操作
  end
```

只有 ACTIVE 可以顯示「已生效」。確認逾時保留作業識別與基準，重新登入或切換入口後仍可查詢。回復前版也要重新驗證並建立新作業。離線開啟 YAML 時完全略過此流程。
