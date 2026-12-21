# Boxer 管理服務規格

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../README.md)。

**狀態**　[ADR 0001](../decisions/0001-kong-manager-integration.md) 至 [0009](../decisions/0009-published-aggregation-reuse.md) 定義已確認邊界。下列 API、欄位、狀態命名及復原策略是首版建議設計。現行差異見[交付紀錄](delivery.md)。Kong 相容性需以實際 Enterprise 版本驗證。

## 1. 管理責任與資料流

Boxer 後端接收編輯器請求，管理工作區授權、草稿、測試與版本。發布工作由同一服務的背景工作程序執行，先以 PostgreSQL 持久化待辦，再透過 Kong 介接模組套用。初期可共用一個部署單元，不要求額外訊息佇列。Boxer 不直接修改 Kong 資料表，線上請求不回查 Boxer。

| 操作 | 權威資料來源 | 實作要求 |
|---|---|---|
| 登入與工作區 | 企業 IdP、Kong 工作區與 RBAC | 以穩定身分識別碼映射，無正確對應即拒絕 |
| 流程設計與發布意圖 | Boxer PostgreSQL | 草稿與發布快照分離，草稿可先於 Route 存在 |
| 路由與外掛的實際設定 | 指定工作區的 Kong Admin API | 每次寫入前重新讀取，禁止以過期快取覆寫 |
| 線上實際執行版本 | 各承接流量的 Gateway 節點 | 記錄可歸屬個別節點的生效證據與時間 |
| 後端機密 | Kong Vault 或企業秘密管理服務 | 設計資料、API 回傳及日誌不得包含機密值 |

## 2. 資料模型與一致性

API 識別碼採不透明 UUID，版本號採單一流程內遞增整數。下列邏輯集合可用 PostgreSQL 關聯表實作，只有 IR、畫布、執行計畫與結構可變的測試資料採 JSONB。

| 集合 | 關鍵欄位、約束與用途 |
|---|---|
| workspace、membership | workspaceId 對應唯一的 gatewayId + kongWorkspaceId。以 issuer + subject 識別人員，角色以工作區為界 |
| flow、draft | flowId、名稱、端點或子流程類型。每份流程一份團隊草稿，保存 draftVersion、trigger、IR、畫布與最後編輯者 |
| binding | flowId 唯一，routeId 與 pluginId 在同一工作區各自唯一，未建立前可空。記錄來源 managed 或 adopted、上次確認的路由與外掛指紋 |
| revision | (flowId, revision) 唯一。保存不可變的設計快照、編譯器版本、依賴版本、執行計畫、planHash 與可選的來源版本。發布失敗可留下未生效的候選號碼，不回收 |
| deployment、observation | deploymentId、目標版本、前次已確認版本、操作者、冪等鍵、狀態、步驟紀錄、重試時間。按節點記錄觀察值、來源與時間 |
| service、operation | Kong 或管理員登錄來源、核准的入口、方法、路徑樣板、呼叫模式、規格版本、停用狀態 |
| grant、credentialProfile | 提供方、使用方、操作、有效期與撤權狀態。設定檔保存認證類型、機密參照、可用目的地與使用範圍 |
| dependency | 版本依賴的操作、授權、認證設定檔、子流程版本與聚合端點。對被引用對象建立反向索引，供撤權與循環檢查 |
| testCase、auditEvent | 測試輸入、模擬回應、預期結果。稽核事件僅附加，記錄時間、身分、動作、對象、結果、差異摘要及 traceId |

所有工作區資料以 workspaceId 共同查詢與建立外鍵。跨工作區僅經明確授權投影有限的操作資訊。每個流程同時最多一個未結案的發布作業，使用資料庫唯一約束及有期限的工作租約。每次外部呼叫前後記錄步驟，程序重啟後先查證結果。不可持有長交易等待 Kong 回應。

## 3. Boxer HTTP API

下列路徑除首列以外均相對於 `/api/v1/workspaces/{workspaceId}`。角色沿用 [ADR 0005](../decisions/0005-workspace-authorization.md)，表中列出最低角色，仍須具備相應 Kong 與資源權限。

| 方法與路徑 | 角色 | 行為 |
|---|---|---|
| GET /api/v1/me、GET /api/v1/workspaces | 已登入 | 回傳本人、可見工作區及可用動作 |
| GET /flows、GET /flows/{flowId} | Viewer | 清單與詳情，分列草稿版本、發布狀態、執行版本及漂移 |
| GET /routes、GET /instances/{pluginId} | Viewer | 可見路由與實例對應，供獨立入口與管理介面導入 |
| POST /flows | Developer | 建立新草稿，或帶 routeId、選填 pluginId 接入既有路由。只建立 Boxer 紀錄，回 201 |
| GET、PUT /flows/{flowId}/draft | Viewer、Developer | 讀取回 ETag。寫入要求 If-Match，成功回新 ETag，缺少條件回 428，版本過舊回 412 |
| POST /flows/{flowId}/validate | Developer | 傳入 draftVersion 或 sourceRevision 與 target，預覽下一候選版本，回傳 planHash、診斷與受影響資源，禁止連動修改 Kong |
| GET、POST /flows/{flowId}/test-cases | Developer | 讀取與保存去識別化測試案例 |
| POST /flows/{flowId}/tests | Developer | 指定草稿版本、案例與測試模式。預設模擬，真實連線須額外授權，限制環境及可用操作 |
| GET /services、GET /services/{serviceId}/operations | Viewer | 僅回可見項目，含取得授權的跨工作區操作 |
| POST /services、POST /services/{serviceId}/operations、POST /services/{serviceId}/imports | Admin | 登錄服務、手動定義或匯入 OpenAPI。先預覽差異，再明確套用 |
| GET /credential-profiles、POST /credential-profiles | Developer、Admin | 列出可用名稱、識別碼及類型，或建立設定檔。不得回傳機密路徑給一般使用者 |
| POST /grants、DELETE /grants/{grantId} | 提供方 Admin | 建立操作授權或啟動撤權，保留歷史紀錄 |
| GET /flows/{flowId}/revisions、GET /flows/{flowId}/revisions/{revision} | Viewer | 查看不可變快照與發布結果，區分未生效候選版本 |
| POST /flows/{flowId}/deployments | Publisher | 發布指定草稿或重發歷史版本，回 202 與 Location |
| GET /deployments/{deploymentId} | Viewer | 查詢進度、目標版本、節點摘要、錯誤及可用復原動作 |
| POST /deployments/{deploymentId}/reconcile | Publisher | 重新查證實際狀態，僅允許續作仍符合預期前置條件的步驟 |
| POST /flows/{flowId}/disable | Publisher | 帶入預期線上版本與冪等鍵，建立隔離作業。逐節點證明無轉送後更新綁定狀態為 DISABLED，無法證明則保留 UNKNOWN |
| GET /audit-events | Admin | 依資源、操作者與時間查詢稽核紀錄 |

清單使用 cursor、limit 分頁。跨工作區不可見資源回 404，未登入回 401，無操作權回 403，發布衝突或狀態漂移回 409，流程語意錯誤回 422，依賴服務暫不可用回 503。錯誤格式為 `{code, message, traceId, issues:[{nodeId, path, code, message}]}`。禁止傳回原始 Kong 錯誤內容、憑證或上游資料。

發布請求範例，識別碼以代稱呈現。

```http
POST /api/v1/workspaces/{workspaceId}/flows/{flowId}/deployments
Content-Type: application/json
Idempotency-Key: 8ad1275f-e7cd-4479-b833-491b077f3869

{"draftVersion":12,"expectedActiveRevision":3,"planHash":"{planHash}"}
```

```http
HTTP/1.1 202 Accepted
Location: /api/v1/workspaces/{workspaceId}/deployments/{deploymentId}
Content-Type: application/json

{"deploymentId":"{deploymentId}","flowId":"{flowId}","revision":4,"status":"QUEUED"}
```

首次發布的 expectedActiveRevision 為 null。回滾改傳 `{"sourceRevision":2,"expectedActiveRevision":4,"planHash":"{planHash}"}`，draftVersion 與 sourceRevision 必須擇一。相同工作區、操作者、路徑與冪等鍵配合同一請求內容回既有作業，內容不同回 409。拒絕因網路重送而建立第二份實例。

## 4. 身分、呼叫與機密處理

- Boxer 與 Kong Manager 各自透過企業 SSO 登入。建議後端完成 OIDC 登入，使用安全的伺服器端工作階段，寫入需防跨站請求。入口網址上的工作區、路由及實例 ID 都必須重新核對。
- 以使用者的工作區權限、Boxer 角色與操作授權交集判定。執行發布工作前重驗身分及授權有效性，權限來源不可用時暫停寫入。平台管理與工作區 Admin 分離，後者無權提高平台上限。
- Admin API 僅允許受控後端以最小權限存取。若使用服務帳號，記錄發起者與技術身分，限制可用路徑及方法。同步限制 Manager、其他自動化工具與人員直接改寫受管實例的權限。
- 流程透過 operationRef 指向目錄的操作識別碼，以 credentialRef 指向認證設定檔。編譯時固定核准入口、方法、路徑樣板與允許的參數。禁止以輸入改寫目的主機、透過轉址切換目的地或從規格自動授權外部參照。跨工作區經提供方核准入口，直接連線需另有明確授權。
- 後端憑證只在執行端按核准設定解析。預設不轉送 Cookie 或 Authorization，使用者授權轉送須限制目標。API Key、Basic、OAuth2 與 mTLS 各有獨立解析器，解析失敗時禁止匿名降級。依 [Kong Vault 文件](https://developer.konghq.com/gateway/entities/vault/) 核對可參照欄位，不能假設任意巢狀計畫字串會自動展開。

## 5. 發布、確認與復原

1. **預檢**。確認版本與權限，檢查端點專屬性、路由衝突、外掛順序、共享授權、執行引擎能力、資源上限及循環依賴。接管既有 Route 時顯示原有轉送行為與流量差異，要求發布者確認。若缺少原始設計快照，只能顯示未受管實例，禁止以空白畫布直接覆寫。
2. **凍結**。固定子流程與服務相依版本，依 [Runtime 規格](runtime-spec.md) 編譯。建議以 RFC 8785 正規化執行計畫 JSON 後計算 SHA-256 作為 planHash，排除畫布、時間及摘要欄本身。交易內核對候選號碼及 planHash，若與預覽不同回 409 並要求重新驗證。保存不可變快照、版本號、待辦與稽核事件。
3. **套用**。依 [Kong Admin API](https://developer.konghq.com/admin-api/) 加入工作區前綴，從已核准對應取得連線目標。讀取 services、routes、plugins，核對預期指紋。新端點先建立不接收正式流量的專屬路由，再綁定外掛與必要政策，驗證後才切入流量。無法證明安全切換時停止自動建立。沿用既有實例時按 ID 更新，禁止誤建全域外掛。設定包含 flowId、revision、planHash、完整計畫與格式版本，實際序列化由外掛 schema 定義。
4. **查證**。讀回控制平面設定，重算計畫摘要並比對路由、實例、版本與啟用狀態。Traditional 也要驗證實際代理節點。[Hybrid 離線節點會沿用舊設定](https://developer.konghq.com/gateway/hybrid-mode/)，須按承接流量的節點清單核對受保護的執行觀察值。整體設定雜湊不可直接與單一 planHash 比較。
5. **回滾**。以舊快照建立新版本與新 deploymentId，不修改目前草稿。重新驗證目前權限、憑證、路由與版本相容性，禁止恢復已撤銷的權限。首次發布沒有前版時，隔離流量並按所有權復原。

| 作業狀態 | 判定與下一步 |
|---|---|
| QUEUED → APPLYING | 已入列，工作程序取得租約後重驗前置條件 |
| CP_ACCEPTED → SYNCING | 控制平面已讀回目標版本，等待代理節點確認 |
| ACTIVE | 所有預期服務節點均有新鮮且一致的版本證據。空清單不可判定成功 |
| PARTIAL | 僅部分節點確認或仍有舊版。列出受影響範圍，持續查證或執行受控回滾 |
| UNKNOWN | 寫入逾時、節點清單不明或證據不足。停止盲目重送，先讀回查證 |
| FAILED | 已確認失敗，保存最後成功步驟、已產生資源及補償結果 |

PARTIAL 與 UNKNOWN 在查證完成前禁止一般發布。若需緊急回滾，先由發布者確認控制平面基準、隔離狀態不明的節點，終止舊作業的寫入租約並留下替代關係，再建立新作業。歷史 ACTIVE 表示當時確認成功，現在的運行狀態由最新觀察值決定。

### 異常處理與驗收

| 情境 | 期望結果 |
|---|---|
| 建立路由後外掛寫入失敗 | 先隔離流量。僅清理本次建立且指紋未變的資源。既有資源不得刪除，復原失敗須告警 |
| Kong 已接受變更，Boxer 在落庫前中斷 | 依持久化步驟與實際設定找回目標實例，續做查證。無法唯一辨識時轉 UNKNOWN |
| 其他管理工具變更路由或外掛 | 定期及發布前比對指紋，獨立標記 DRIFTED 或 MISSING，停止自動覆寫。由管理員檢閱差異，選擇重新綁定或受控重發 |
| 撤銷共享或停用憑證 | 立即禁止新測試與發布，依反向索引列出受影響版本。優先在提供方入口或認證端拒絕既有呼叫，再重發移除依賴的版本或隔離端點 |
| 撤權時部分節點離線 | 授權由 ACTIVE 轉 REVOKING，直到已驗證拒絕或隔離才標 REVOKED。無法即時阻擋時顯示風險並告警，不能單靠刪除 Boxer 紀錄宣告撤權完成 |

## 6. Kong 介接驗證門檻

先以隔離工作區、模擬服務、兩個可區分的代理節點建立可重現測試。每項保存版本、拓撲、遮罩後的請求與結果、失敗後資源清單。

- 驗證 Manager 可用導入入口及權限映射。無動態連結時，從 Boxer 首頁選取實例。
- 驗證專屬路由隔離、既有路由接管、外掛優先順序與停用後行為。停用不得意外將請求轉送至原後端。
- 實測設定大小、計畫摘要往返、各節點版本查證與斷線重連。無法取得可靠節點證據時維持 UNKNOWN。
- 驗證 Vault 參照、憑證輪替、撤權與授權來源中斷，確認所有測試輸出與日誌均無明文機密。
