# 獨立編輯器與受管發布契約

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../README.md)。

[系統規格](../../../requirements/scope.md) · [B6 管理與安全](../composition/control-plane-spec.md) · [編輯器](../composition/editor-spec.md) · [ADR 0013](../decisions/0013-manager-and-optional-server.md)

**F4、F5 目標規格。** 目前實作見[伺服器與查證介面](../../../../server/testing.md)、[獨立 Editor](../components/frontend/b1/README.md) 和 [Manager 入口](../components/frontend/manager-integration/README.md)。現階段每個工作區限定一個登錄目標，支援基本編輯。缺少平台原子更新與節點證據時不得發布。 沿用 B6 的流程、草稿、預覽與發布作業，另加實例查找與能力判斷。管理服務及其儲存空間都不在代理請求路徑上。管理服務停機時，既有設定繼續執行，新發布暫停，未送出內容仍可在本機匯出。

## 入口與資料所有權

| 模式 | 必要元件 | 可做的事 |
|---|---|---|
| F4 獨立編輯 | Editor 靜態檔、版本相符的 WASM 與瀏覽器 Web Worker | 以本機或內網 HTTP 服務載入，斷開外網後可匯入 Composition、另載 Environment 與 TestSuite、編輯、跑 Mock、匯出。完全不需 Kong、登入或管理服務 |
| F4 受管編輯 | 同一份 Editor、管理服務、身分提供者及受管儲存 | 登入後選已授權的工作區、目標與實例，讀取版本、共用草稿與驗證結果。具備安全寫入能力時可發布 |
| F5 Manager 整合 | 選配的宿主介面及同一份 Editor | 從外掛詳情或編輯頁帶入指定實例，返回同一頁。無受管寫入時仍可用核准的唯讀宿主載入與匯出；無法核對來源就只提供手動匯入 |

本機模式的原始 YAML 由使用者保管，瀏覽器草稿不能取代匯出檔。受管模式以不可變來源版本保存註解與畫布，環境、服務網址和機密參照另行管理。從外掛重建的圖標示「依線上設定重建」，不宣稱能還原遺失的註解或布局。重建後重新編譯，核對服務表、端點、節點及省略欄位；只允許移除已知 Schema 補入的選填 null，保留 map 值及陣列順序。無法等價往返時僅提供經授權、遮罩的設定檢視與匯出，不建立可發布草稿。

## 管理服務介面

以下路徑均相對於 `/api/v2/workspaces/{workspaceId}`。令 `F=/flows/{flowId}`、`D=/deployments/{deploymentId}`。識別碼為不透明字串，目標由平台登錄。所有成功回應使用 JSON，敏感資料回應加 `Cache-Control: no-store`。寫入前驗證型別、大小及未知欄位，拒絕任意 Admin URL、原始 PATCH 指令或機密明文。

| 操作 | 最低角色 | 輸入及結果 |
|---|---|---|
| GET /flows | Viewer | 只列工作區可見的流程及目標綁定，可依 targetId 篩選。不得用其他工作區的游標列舉 |
| GET /targets/{targetId}/instances/{id} | Viewer | 核對 Boxer 外掛、UUID、Route、工作區歸屬與受管綁定。200 回實例快照、強 ETag、能力及限制原因。讀取不自動認領既有外掛 |
| GET F/draft | Viewer | 200 回 `sourceYaml`、`draftVersion`、`baseRevision` 與草稿強 ETag；尚無草稿回 404 |
| PUT F/draft | Developer | 傳 `sourceYaml`、`baseRevision`。首次建立帶 `If-None-Match: *`，更新帶草稿 `If-Match`。201 或 200 回新版本及 ETag。可保存未完成語法，診斷不等於允許發布 |
| POST F/validate | Developer | 傳目標、實例基準、環境版本，並指定 `draftVersion` 或歷史 `revisionId` 其中一項。執行目標驗證、政策檢查及必要測試。200 回差異、產物摘要、診斷與發布資格。不可發布時不發預覽識別碼 |
| POST F/deployments | Publisher | 傳 `previewId`、`reason`，帶 `Idempotency-Key`。202 回 `deploymentId`、`status` 及 Location 指向 D。只接受伺服器已驗證、已確認的預覽 |
| GET D | Viewer | 200 回狀態、版本、逐節點觀察時間、預期與實際摘要、遮罩後診斷及可採取的後續操作 |
| POST D/reconcile | Publisher | 帶 `Idempotency-Key` 與原因，202 排入查證工作，沿用 D 追蹤。僅讀回及探測，絕不重送外掛修改 |
| GET F/revisions | Viewer | 200 列不可變版本、發布人、來源與部署摘要，供回復時指定 `revisionId` |

回寫資格由後端計算。範例為已授權的 Traditional 實例，ID 與版本僅示意。

```json
{
  "targetId": "sandbox",
  "instanceId": "892c86f5-fef1-45fe-acf4-5ffb1db7f0d5",
  "routeId": "6df6b8aa-1d27-402b-85f2-610e7b2cc932",
  "flowId": "offer-selection",
  "mode": "aggregate",
  "baseline": "b17",
  "capabilities": ["export", "draft", "validate", "publish", "flow-edit"],
  "restrictions": []
}
```

`baseline` 是實例 ETag 對應的不透明版本，涵蓋完整外掛與 Route、目標及工作區綁定，與草稿 ETag 分開。以下請求送至 F/validate，伺服器由既存綁定判斷實例，沒有權限的欄位一律拒絕。

```json
{"targetId":"sandbox","baseline":"b17","environmentVersion":"e5","draftVersion":"d42"}
```

驗證成功後，預覽綁定工作區、流程、目標、實例、遠端基準、來源、環境、授權政策、相依與編譯器版本、測試結果、產物摘要和到期時間。Publisher 須先檢視同一份差異並確認。預覽過期、來源變動或授權撤銷後不可沿用。只讀時可保留本機草稿，介面須說明是缺少授權、能力不足、基準不明或需要部署管線。

## 誰能改哪些內容

1. 受管入口採 B6 的 OIDC、短期工作階段和工作區成員對照。後端逐次檢查角色、目標、資源及操作，實際寫入前再驗。瀏覽器採同源 HTTPS，工作階段 Cookie 設 Secure、HttpOnly、SameSite，變更請求驗證 Origin 及 CSRF token。管理憑證留在後端。OSS 未提供可驗證工作區隔離時每個目標僅允許單一隔離範圍。
2. 首批限已登錄且專屬 Route 的既有 `boxer` aggregate。目標須支援涵蓋外掛及其綁定的原子條件更新，或能證明所有相關寫入都經同一具持久鎖與失效隔離的入口。單靠讀後比對、程序內布林鎖、管理員身分或 PostgreSQL 已啟動，都不能宣告安全回寫。
3. 基本能力僅允許既有 jq 程式與 response 狀態碼。另有 `flow-edit` 且所有目標節點支援時，允許增刪與修改 branch、switch、merge 及重接 jq、response 輸入。凍結上游服務、呼叫參數、預算、Route、標頭、其他外掛與授權邊界。伺服器重建候選設定，逐欄比對，檢查未選分支、循環、每條路徑的資料揭露、允許的服務和實際 jq 編譯結果。
4. proxy、Service 範圍、舊 plan、未認領、DB-less、版本不明、無獨占或原子保障的目標只可在授權範圍內匯出。DB-less 由環境擁有者透過管線合併完整宣告，禁止用片段直接取代 `/config`。Hybrid 未取得控制平面及各資料平面證據前，只開放匯出。管理服務不直接寫 Kong 資料表。

## 競爭、故障與回復

- **稽核交易**。同一交易保存不可變版本、作業、待辦、稽核及冪等鍵。以工作區、目標、流程、操作、呼叫者和鍵界定重試範圍。同鍵同內容且仍有權限時回原作業，同鍵異內容回 409。管理資料庫與 Kong 不共用交易。
- **排他套用**。作業依工作區、目標、Route、實例取得排他權並核對來源、能力及遠端基準；鎖過期或失效的工作程序不得再寫。若不能保證舊寫入已停止，保留封鎖。外部異動時保留兩版差異並重新預覽。沒有安全合併依據時不做最後寫入者覆蓋。
- **成功路徑**。`QUEUED → APPLYING → CP_ACCEPTED → SYNCING → ACTIVE`。寫入前保存預期指紋，寫入後讀回實例及綁定、檢查無關設定不變。控制面接受後，對非空的預期節點清單逐一取得新鮮版本與無副作用的行為證據，全部符合才標 ACTIVE。Manager 顯示作業進度，禁止將 202 當成已上線。
- **中斷判定**。明確拒絕且未改動記 FAILED。部分節點新舊混用記 PARTIAL。逾時、遺失回應、重啟後無法證明執行階段或節點清單未知記 UNKNOWN。後兩者持久凍結同範圍一般發布並告警。重新查證若全部符合候選版即可轉 ACTIVE，若全部仍為前版且可證明無在途寫入則轉 FAILED；其他差異保留隔離交平台人員處理。
- **回復**。由 Publisher 選前版 revisionId，使用目前基準與環境重跑驗證並確認差異，以新鍵建立新部署。不得覆蓋未發布草稿。若舊版外掛不認識新節點，先回復相容設定再降版。管理服務復原先查證未完成作業，禁止批次重播。
- **錯誤**。回應統一包含 `code`、`traceId`、`issues[]`，逐項可含 node、field、target、message。401 未登入、403 無權、404 資源不可見、409 預覽或作業衝突、412 基準過期、428 缺前置條件、422 契約不符、503 管理相依暫不可用。稽核保留操作者、作用範圍、前後摘要、原因、時間及結果，禁止記錄權杖、原始請求本文或機密值。

## F5 宿主與遷移

[現有 OSS 實驗](../../../../lab/oss/README.md)使用本機 Basic 登入、同源代理、強 ETag 和程序內鎖，經 `/api/plugins/{id}` 直接 PATCH。現有 [Manager 宿主](../components/frontend/manager-integration/README.md) 依特定 GUI build 安裝。這些是相容性樣本，不得直接視為 F4 的正式授權、稽核與復原能力。

- 保留舊 [server v1](../../../../server/api.go) 及本機實驗的獨立命名空間，避免把舊 plan 或舊草稿靜默升級。受管部署改由 v2 取回能力、驗證並排入作業。不得在 v2 拒絕時回退到實驗 PATCH。切換前停用同目標舊寫入入口。
- 宿主先確認 GUI 版本、實例 ID 和 Route，再由受信任設定解析目標及工作區。使用同源 iframe 或已核准的全頁連結，不轉交權杖與任意返回網址。沿用 `boxer.manager.v1` 的來源、視窗、實例核對，傳遞版本化的 `ready → init → draft`。受管非同步提交另協商新版訊息，區分已排程與已生效，舊宿主未協商時禁止寫入。全頁模式由 Editor 重新登入及查詢實例。
- 開啟時讀已儲存實例，不採用尚未送出的原生表單。切換實例或工作區時取消舊讀取並隔離草稿。發布完成後重新載入來源頁再定位原實例。GUI 版本不符時不改寫其資產，保留獨立 Editor，Manager 整合標未驗證。

## 交付驗收

F4 驗收須展示離線 Mock 與匯出、兩位使用者競爭同一草稿、跨工作區拒絕、排程後撤權、同鍵重送、寫入後斷線再查證、管理服務重啟、前版復原及管理服務完全離線時的既有流量。F5 在每個宣告支援的 GUI build 分別從 Plugins 與 Route 進入 A、B 兩個實例，確認互不污染、偽造來源無效、返回正確、未授權環境只匯出。每組保存去識別的版本、角色、差異、作業狀態與流量證據。
