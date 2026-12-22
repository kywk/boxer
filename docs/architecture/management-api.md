# 受管實例與發布 API

[English](management-api.en.md)

平台在 PostgreSQL 的 `managed_targets`、`managed_revisions` 與 `managed_bindings` 登錄目標、來源版本及實例。目前每個工作區一個目標，僅開放已綁定的 aggregate 修改既有 jq 程式及回應狀態碼。瀏覽器不持有 Kong Admin token。

由同源 `/api/v1/auth/login` 登入，使用 `GET /api/v2/workspaces` 選取工作區。使用 Cookie 時從 v2 GET 取得 `X-CSRF-Token`，寫入須同源並附該標頭。參閱[身分設定](../../server/auth.md)。

## 管理服務介面

以下路徑均相對於 `/api/v2/workspaces/{workspaceId}`。令 `F=/flows/{flowId}`、`D=/deployments/{deploymentId}`。識別碼為不透明字串，目標由平台登錄。所有成功回應使用 JSON，敏感資料回應加 `Cache-Control: no-store`。寫入前驗證型別、大小及未知欄位，拒絕任意 Admin URL、原始 PATCH 指令或機密明文。

| 操作 | 最低角色 | 輸入及結果 |
|---|---|---|
| GET /flows | Viewer | 只列工作區可見的流程及目標綁定 |
| GET /targets/{targetId}/instances/{id} | Viewer | 核對 Boxer 外掛、UUID、Route、工作區歸屬與受管綁定。200 回實例快照、強 ETag、能力及限制原因。讀取不自動認領既有外掛 |
| GET F/draft | Viewer | 200 回 `sourceYaml`、`draftVersion`、`baseRevision` 與草稿強 ETag，尚無草稿回 404 |
| PUT F/draft | Developer | 傳 `sourceYaml`、`baseRevision`。首次建立帶 `If-None-Match: *`，更新帶草稿 `If-Match`。201 或 200 回新版本及 ETag |
| POST F/validate | Developer | 傳 `targetId`、`baseline`、`environmentVersion`，並指定 `draftVersion` 或歷史 `revisionId` 其中一項。執行目標驗證、政策檢查及必要測試。200 回差異、產物摘要、診斷與發布資格。不可發布時不發預覽識別碼 |
| POST F/deployments | Publisher | 傳 `previewId`、`reason`，帶 `Idempotency-Key`。202 回 `deploymentId`、`status` 及 Location 指向 D。只接受伺服器已驗證、已確認的預覽 |
| GET D | Viewer | 200 回狀態、版本、逐節點觀察時間、預期與實際摘要、遮罩後診斷及可採取的後續操作 |
| POST D/reconcile | Publisher | 帶 `Idempotency-Key` 與原因，202 排入查證工作，沿用 D 追蹤。僅讀回及探測，絕不重送外掛修改 |
| GET F/revisions | Viewer | 200 列不可變版本、發布人、來源與部署摘要，供回復時指定 `revisionId` |

## 寫入條件與故障處理

1. 讀取實例，保存 baseRevision、baseline、environmentVersion。取得草稿時另存 ETag。條件不符時重新讀取與比較，避免覆寫他人變更。
2. Publisher 以自己的身分重新驗證。含 jq 的產物須有精確摘要核准，Traditional 目標須有仍有效的原子更新證明與完整節點清單。原生 Admin API 缺少所需的原子更新介面。DB-less 請走匯出與外部部署。
3. 確認差異後送出。HTTP 202 僅代表受理，輪詢 Location 至 ACTIVE 才能確認已生效。狀態不明時依 actions 查證，禁止直接重送修改。
4. 回復時用前一版 revisionId 和最新基準重新預覽，以新的冪等鍵提交。平台介面與查證欄位詳見[伺服器驗證](../../server/testing.md)。

管理服務停機時，Gateway 繼續執行已載入的設定。新發布暫停。
