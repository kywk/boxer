# 沿用企業身分與 Kong 工作區授權，分離編輯及發布權

> 歷史設計。現行架構見 [系統架構](../../../architecture/overview.md)。

Boxer 與 Kong Manager 共用企業 SSO，Boxer 後端驗證身分，以 Kong Workspace 權限為界，再套用流程角色。角色可兼任以支援開發環境自助發布，首版不要求獨立簽核。

## 權限

| 角色 | 可執行的操作 |
| --- | --- |
| Viewer | 檢視流程 |
| Developer | 檢視、編輯草稿及測試 |
| Publisher | Developer 的操作，加上發布與回滾 |
| Admin | Publisher 的操作，加上管理 Boxer 設定 |

瀏覽器不持有高權限 Admin API 憑證。身分與 Kong 權限的映射，以及如何限制經其他管理管道直接修改線上實例，仍須驗證。
