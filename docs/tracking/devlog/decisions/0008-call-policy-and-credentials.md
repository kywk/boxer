# 預設經 Gateway 呼叫，直接連線與跨工作區使用須明確授權

> 歷史設計。現行架構見 [系統架構](../../../architecture/overview.md)。

為沿用目標路由的 API 政策，預設經 Gateway 呼叫，僅管理員明確授權的服務可直接連線。跨工作區由提供方將指定 API 操作開放給使用方工作區，經核准入口呼叫，不授予管理對方 Kong 資源的權限。管理員維護認證設定檔，流程只保存參照，機密由 Kong Vault 或企業秘密管理服務保存，開發人員可使用獲授權的設定檔但無法讀取機密明文。

## 影響

- 依 [Kong 工作區模型](https://developer.konghq.com/gateway/entities/workspace/)，Boxer 管理操作的共享授權，不跨工作區共用 Kong Service 實體。
- 直接連線不會自動套用目標 Route 的外掛。認證方式涵蓋無認證、使用者授權轉送、API Key、Basic、OAuth 2.0 Client Credentials 及 mTLS。
- 共享授權撤銷後如何處理既有發布版本，以及如何確認資料平面已套用變更，需另行決定。
