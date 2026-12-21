# 每個聚合端點使用專屬路由，由 Boxer 直接回應

> 歷史設計。現行架構見 [系統架構](../../../architecture/overview.md)。

為避免調整單一端點時連帶影響其他端點，每個聚合端點在所屬工作區內使用一條專屬 Route、一個 Boxer 外掛實例及一份聚合流程。Boxer 在 access 階段呼叫後端服務、組合結果並直接回應，省去額外部署聚合服務的成本。

## 影響

- 路由比對條件應限定於目標端點，需檢查方法、主機及路徑涵蓋範圍。
- 依 [Kong Response PDK](https://developer.konghq.com/gateway/pdk/reference/kong.response/)，直接回應會略過同階段後續外掛。驗證、授權與限流必須在 Boxer 回應前完成。
