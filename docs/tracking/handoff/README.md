# 目前交接與待辦

Boxer 可在內部建置 tar、LuaRock、Linux worker、CLI、Editor 和整合映像。尚未公開上架。已驗證的範圍限指定工件，變更來源或相依後請重新驗收受影響項目。

| 範圍 | 已知結果與限制 |
|---|---|
| Linux arm64、DB-less | OSS 3.9.1 與 Enterprise 3.10.0.0 各通過 101/101 項。企業版的 rock 另用 OSS 安裝。詳見[工件與測試紀錄](../devlog/lab/distribution/BASELINE.md) |
| Linux amd64 | 已有模擬建置，仍需原生節點實測 |
| 受管編輯 | 限已登錄 aggregate 的基本欄位，回寫需平台原子操作與逐節點證據 |
| 叢集部署 | Helm 提供預建及初始化掛載路徑，多節點實機與授權 Hybrid 尚待驗證 |

## 發行前工作

1. 平台維運依[驗收矩陣](../../requirements/validation.md)補原生架構、叢集故障、升降版、流量與容量證據。
2. 管理端在指定 GUI build 串接真實 OIDC 與平台查證介面，驗證跨實例隔離、衝突、重啟與回復。
3. 發行人員核對[授權與相依](../../research/dependencies.md)，完成簽章、信任根與離線復原演練。僅將通過的組合列入發行清單。
