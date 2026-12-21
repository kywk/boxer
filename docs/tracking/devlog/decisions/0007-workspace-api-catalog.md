# 以工作區服務目錄選取 API 操作

> 歷史設計。現行架構見 [系統架構](../../../architecture/overview.md)。

Boxer 優先列出目前工作區的 Kong Service 與 Route，透過 OpenAPI 3.x 匯入操作、參數及請求與回應結構，缺少規格時允許手動定義操作與欄位。為支援未納入 Kong 的內部、Kubernetes 與第三方服務，由管理員在 Boxer 補充登錄核准的目的地，開發人員預設只能選用核准項目。

## 影響

- [Kong Route](https://developer.konghq.com/gateway/entities/route/) 的比對條件可能涵蓋多個操作，不能直接推定完整 API 契約。
- 匯入規格或手動定義操作不授予新目的地的存取權。既有 IR 可接受 URL，接入受管環境時須重新核對授權。
