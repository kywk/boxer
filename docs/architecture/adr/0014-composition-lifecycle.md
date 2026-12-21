# 直接聚合、請求加工與回應加工

aggregate 在 access 階段直接回應，略過原上游。proxy 在轉送前可以修改請求，取得上游回應後還可加工本文。兩種模式的綁定與限制詳見[流程目標能力](../../requirements/capabilities.md)。

相關決策見 [ADR 0015](0015-jq-compatibility.md) 與 [ADR 0016](0016-open-monorepo.md)。
