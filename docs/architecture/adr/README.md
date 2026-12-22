# 架構決策索引

決策紀錄保留當時的設計方向，部分能力仍待實作或驗收。變更實作前，先核對[系統架構](../overview.md)與[支援範圍](../../requirements/capabilities.md)。

- [兩種執行模式共用一份可攜的 API 組合定義](0012-portable-composition.md)
- [直接聚合、請求加工與回應加工](0014-composition-lifecycle.md)
- [社群 jq 外掛沿用 Kong Enterprise jq 設定契約](0015-jq-compatibility.md)
- [全專案開源，兩個外掛獨立發行](0016-open-monorepo.md)
- [由 Boxer 設定指定 Kong jq 外掛](0017-jq-plugin-selection.md)
- [以版本化 YAML 定義組合流程，Kong 使用執行所需的欄位](0018-composition-source.md)
- [依資料相依性排程，以明確的控制規則處理分支及副作用](0019-dependency-execution.md)
- [共用 jq 轉換語意，限制節點執行範圍](0020-node-execution-boundary.md)
- [四個執行目標共用行為驗收，通過後才可發布](0021-execution-parity.md)
- [0022　以目標產生器判定可轉換能力，以共同案例核對執行結果](0022-target-capabilities.md)
- [0023　獨立交付 Boxer 外掛，提供可選的整合映像與管理入口](0023-independent-kong-distribution.md)
