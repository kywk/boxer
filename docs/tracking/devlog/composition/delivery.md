# Boxer 雙模式交付紀錄

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../README.md)。

[開工入口](spec-design.md) · [批次計畫](implementation-plan.md) · [工作卡](tasks.md) · [驗收與證據格式](validation.md)

B7 後的 [R0–R4 穩定化交付紀錄](../stabilization/delivery.md)涵蓋 Kong 產碼修正、執行器與受管發布重構。下列 B 批結果保留原實測版本。

## 2026-12-20　整合結果與放行條件

**可在隔離環境試用 C001 雙模式流程。完整第一階段仍有缺口。** 從[快速入門](../../../guides/quickstart.md)開始。下表更新 B0 開工紀錄及後續各案例的基線狀態。未驗證的組合不列入支援矩陣。

| 範圍 | 本輪結論 | 驗證界線 |
|---|---|---|
| B1–B2 雙目標 | [同源比對](../../../../lab/b2/check/run.py)重建 CLI、產生 Go 服務並載入 DB-less Gateway。客戶與保單各收一筆，原上游零筆，回應包含 Alice 和唯一有效保單 P001 | Kong Gateway Enterprise 3.10.0.0 arm64，未套用企業授權。合成上游使用隔離綁定 |
| B3 代理與 jq | [Gateway](../../../../lab/b3/gateway/evidence.txt)驗過原生代理、GET 重試、預算與錯綁拒絕。[委派設定](../../../guides/jq-delegation.md)實際送入 boxer-jq，請求與回應分別追加一次 | 企業 jq 設定遭拒，未證實共存。libjq 整數精度有差異，識別碼請用字串。Kong 節點子集見[支援範圍](../../../../kong/plugins/boxer/README.md) |
| B4 共用編輯器 | [瀏覽器五案](../lab/b4/README.md)及編輯器 12 項檢查通過。無效 YAML 兩個入口皆未啟動 WASM。Manager 已核對含重試的代理圖往返和兩個實例隔離 | 真實 Manager 須另安裝[宿主](../components/frontend/manager-integration/README.md)。瀏覽器端使用合成 API。具權限的原子條件回寫待實測 |
| B5 獨立 Go | Go 1.23.12 下 contracts 全套測試與 CLI 建置通過。產物實測多端點、代理後續請求、快取隔離、失敗處理及遮罩 | 離線依賴取自本機快取。完整空白環境、所有節點跨目標一致性尚待驗證 |
| B6 受管服務 | Go 1.27.5、PostgreSQL 16.11 Alpine 實測 server 與 kongadmin 全套通過。涵蓋撤權、冪等、漂移拒絕、回滾及補償 | [受管發布](../../../../server/testing.md)預設關閉。測試中的 Kong API 為替身，CP_ACCEPTED 不保證資料面版本 |
| B7-01 一致性 | C001 的編輯器 WASM、CLI mock、實機 Gateway 與獨立服務均取得相同業務結果 | 僅此案例。編輯器和 CLI 使用測資，另外兩個目標對合成服務發出實際 HTTP |
| B7-02 失敗與回復 | [Go 基準](../lab/b7/README.md)在整合版 2417070 共 108 筆、10 個階段全數符合預期，含逾時、超額、錯誤回應辨識和本機回切 | 只測本機小量負載。Redis 斷線以 RESP2 替身執行。未驗證多節點及正式容量 |
| B7-03 封裝 | [分套安裝與復原](deployment.md)涵蓋兩個外掛、CLI 與 Manager UI。2417070 四套均完成封裝、SHA-256 校驗與暫存安裝。CLI 為 darwin/arm64，含 boxer-jq-config。另見[授權盤點](licenses.md) | 尚無正式授權檔與完整再散布審查，未對外發行 |

### 放行前的優先工作

1. **執行器**依 B3-03～10 補齊跨目標差異。先處理 HTTP 服務解析、節點種類、提前回應及失敗處理。Go 可執行的圖不保證能產生 Kong 設定。
2. **編輯器與管理服務**補齊 B4 Live／Hybrid 授權、實際執行軌跡及 B6 資料面版本核對。未取得條件寫入保證時只提供匯出。
3. **部署與驗收**需補有效 Enterprise 授權、OSS 和 Hybrid 環境。本機查詢官方 Docker Hub library/kong 的 3.10、3.11、3.13 與對應 .0 標籤均回傳 MANIFEST_UNKNOWN，無法據此宣告版本支援。按下方缺口取得證據後才開放正式發行。



## 2026-12-20　B0 開工文件（歷史快照）

本批只交付規格與範例，未變更執行程式。B0 文件檢查和產品實測分開記錄。舊受管版本仍依[原交付紀錄](../managed/delivery.md)判讀。

| 批次 | 狀態 | 證據與下一步 |
|---|---|---|
| B0 | 文件檢查通過 | B0-01、B0-02 見下表 |
| B1 | 待開工 | 從 P0 隔離基準開始。P1–P5 分別檢查 Manager、Kong、jq、原型與契約 |
| B2 | 未驗證 | C1–C3 實際執行同一份客戶與保單範例 |
| B3 | 未驗證 | R1–R4 驗證節點、兩個外掛與執行語意 |
| B4 | 未驗證 | U1–U2 完成編輯器與 Manager 往返 |
| B5 | 未驗證 | G1 乾淨建置及反向代理 |
| B6 | 未驗證 | M1–M2 部署、復原及權限 |
| B7 | 未驗證 | V1–V2 核對正式候選套件及四目標證據 |

| 檢查 | 結果 |
|---|---|
| B0-01 文件導覽與需求追溯 | Q1–124 可由[系統規格](spec-design.md)追到對應批次。驗收矩陣 35 個唯一案例，含兩個文件案例與 33 個後續案例。六張架構圖及一張批次圖通過 Mermaid 解析 |
| B0-02 產品邊界 | 已核對兩種執行目標、選配管理、jq 委派與內部執行、舊版差異及未驗證限制。UX01–06 另列原型操作標準 |
| 範例檢查 | 依[最小驗證](program-contract.md)執行 Ruby YAML 解析與 jq，active-only 預期為 C001、Alice 及單筆 P001。此檢查未啟動 Gateway 或建置 Go 服務 |

## B1 待填實驗清單（B0 歷史快照）

| 試驗 | 證據負責人 | 待取得的證據 |
|---|---|---|
| P0 | QA | Kong 與 Manager 精確版本、授權可用性、拓撲、測試入口及清理紀錄 |
| P1 | UX | OSS、Enterprise 各兩份實例的開啟與儲存對照，整合元件範圍 |
| P2 | GW | 多型設定、階段紀錄、原上游零次或一次、回應後第二服務收件次數 |
| P3 | JQ | 引擎與套件版本、資源限制、設定與結果差異、兩個外掛共存時的轉換次數 |
| P4 | UX | 高擬真原型操作錄影、不同尺寸與主題、問題修訂及重測 |
| P5 | IR | 範例與反例、診斷對照及待凍結欄位 |

下一批按[驗收矩陣](validation.md)逐案例附結果、執行版本、重現指令與限制。無實機、無授權或無足夠資料時保留「未驗證」。對外發行不在本次文件交付內。

## 2026-12-20　實作基線 `5f65fde`

[驗收矩陣](validation.md)共 35 項。前兩項沿用上方 B0 文件結果，以下追蹤其餘 33 項。**C001 已通過實際 Kong 與產碼 Go 的雙目標比對。** 後續整合結果見頁首。上方批次狀態僅代表開工當時。

### 證據來源與判讀

下列三組實測均已通過。表中「通過」僅限明列的變體。「實作」表示可查到程式路徑。右欄均為未驗證範圍，缺功能者須先補實作再驗。歷史 lab 限原紀錄的版本與環境。

| 實測 | 重現入口與範圍 |
|---|---|
| C001 | 根目錄執行 [`python3 lab/b2/check/run.py /path/to/boxer`](../../../../lab/b2/check/run.py)。讀取 [Composition](../../../composition/examples/composition.yaml)、[環境](../../../composition/examples/environment.yaml)及[測資](../../../composition/examples/tests.yaml)，分別綁定隔離服務，建置啟動 Go 並載入 Kong Enterprise 3.10.0.0 DB-less。以回應與實收紀錄比對 |
| contracts | `cd contracts && go test ./...` 為全套測試入口。下表測試名預設位於 [composition](../../../../contracts/composition)，另標示 CLI、產碼器等子套件。Go 執行器的測試不涵蓋瀏覽器或實機 Kong |
| server | 根目錄執行 [`BOXER_LAB_PG=postgres:16.11-alpine python3 lab/server-tests.py`](../../../../lab/server-tests.py)。以暫用 PostgreSQL 執行 server 全測，新版只採計 [v2 API](../../../../server/api_test.go) 與 [Composition 匯出](../../../../server/composition_test.go)相關斷言 |

基線以 Git 版本識別。未逐次保存 runId 和原始日誌的執行結果只供本機重現，正式候選版須依驗收表留存完整附件。

### B1　技術實驗

[P0 隔離紀錄](../lab/b1/qa/README.md)記載 Traditional、PostgreSQL 16.11、兩個固定回應實例、503 序列與清理均通過。當時沒有有效企業授權或獨立 OSS 映像。P5 契約正反例續見 B2。

| 案例 | 已有證據 | 缺口與重測條件 |
|---|---|---|
| B1-01 | P0 Manager 首頁 200。另有 [3.10.0.0 唯讀探查](../components/frontend/manager-integration/README.md)，兩個 Boxer 實例可讀 | 補 OSS 與有授權 Enterprise 真實瀏覽器操作，各兩實例儲存、重開及互不覆寫的差異 |
| B1-02 | [Kong 3.10.0.0 PoC](../../../../lab/b1/gateway/evidence.txt) 通過設定讀回、四組 400、HTTP/1.1 聚合原上游 0 次、前後加工各 1 次、後加工追加 1 次。文字及過大本文回 502，上游失敗回 503 | 保留 PoC 結論，候選外掛須重驗緩衝界線及失敗時收件次數 |
| B1-03 | 同份 PoC 的 LuaJIT／libjq 合併、零筆、多筆、null、空陣列、型別與限制案例通過。大整數精度比對未通過，輸出 9007199254740992 | 補精度政策及重測。企業 jq 啟用遭 400 拒絕，需授權後記錄套件版號、共存順序與本文轉換次數 |
| B1-04 | [原型 8718e84 瀏覽器紀錄](../lab/b1/browser/README.md) 5/5 通過，涵蓋替身宿主、草稿、主題、固定事件與 YAML 錯誤復原 | 補端點選取、組裝、實際拖放與密集連線錄影。重測 Split 右側節點及時間軸捲動 |

### B2　共用契約與雙目標

| 案例 | 已有證據 | 缺口與重測條件 |
|---|---|---|
| B2-01 | contracts 的 TestExamples 與 parse.go 保留 YAML 來源及位置。C001 以同一流程換用兩組服務位址 | 補畫布往返、外部機密參照輪替與兩份部署檔移除 editor 的逐欄差異 |
| B2-02 | TestReject、TestSuiteReferences、TestUnused 及 gogen 的 TestRejectUnsupported 通過。[Gateway 負例](../../../../lab/b2/gateway/evidence.txt)含 jq、路徑、服務與 Set-Cookie | 補兩個產出目標逐項拒絕診斷及未使用節點的實收零次紀錄 |
| B2-03 | C001 通過。無管理服務下兩端 GET /customers/C001/overview 均回 200、application/json、C001、Alice、僅 P001。客戶及保單各 1 次，呼叫重疊、保單先回，原上游 0 次 | 補本次兩端建置、啟動與收件附件。編輯器及 CLI 模擬另由 B7 比對 |

### B3　節點與執行語意

以下 Go 證據可對照 [執行測試](../../../../contracts/composition/execute_test.go)、[執行環境測試](../../../../contracts/composition/runtime_test.go)與 [Kong 代理實測](../lab/b3/gateway/README.md)。

| 案例 | 已有證據 | 缺口與重測條件 |
|---|---|---|
| B3-01 | TestJQ、TestStop 通過。single 拒多筆，array 收集結果，first 空結果目前回 no jq result | first 空值規格待定。補 Mapping 等價、外部存取、編譯與單筆記憶體上限的四目標比對 |
| B3-02 | [boxer-jq 0.1.0](../../../../kong/plugins/boxer-jq/README.md) 有無授權映像實測。konggen/delegation_test.go 涵蓋委派設定 | 補企業授權下逐欄與位元組比對、共存僅轉換一次及缺件阻擋發布 |
| B3-03 | call.go 有七方法與 URL 服務解析。[Kong 收件紀錄](../../../../lab/b3/gateway/evidence.txt)含 Route、Service 代理、錯綁、旁路及拒絕 Service 聚合 | 補其他四種服務解析、直連與經 Gateway、表單、查詢、動態 URL 零派送及各方法實收 |
| B3-04 | TestDataFlow、TestMergeModes、TestRuntimeValidation 通過，nodes.go 與 validate.go 可查節點及相依檢查 | 缺提前回應與版本化子流程。補遞迴拒絕、分支副作用、順序、重複鍵與缺值規則 |
| B3-05 | TestProxy、TestCallPolicy、TestLogAndRecovery 通過，涵蓋代理、呼叫策略與復原 | 補同一 404 在兩來源及指定成功時的對照、處理器失敗次數與完整遮罩錯誤欄位 |
| B3-06 | Kong GET 已驗 503 後成功、額度與期限停止。call.go、simulate.go 有重試及樣本處理，TestCallPolicy、TestRejectPolicies 通過 | 補逐方法重送資格、退避抖動、Retry-After、分層期限及雙模擬器兩筆 503 要求三次的 repeatLast 對照 |
| B3-07 | TestOrderedCollection、TestItemPolicies、TestFailFastSharedResult 通過。Kong 代理 GET 併發峰值 1、2 有紀錄 | 補各目標三種平行及四種逐項策略反序完成、必要失敗後停派與已送副作用清單 |
| B3-08 | TestFallbackBudget、TestHardStops、TestSharedConcurrency 通過。Kong 拒絕 maxCalls=2 與 maxConcurrent=11 的測試設定 | 補 OAuth 取權杖、內部重試、巢狀與備援共用計數、20／21 零派送邊界。總量、記憶體及 jq 限值待定 |
| B3-09 | cache.go 與 TestLocalCache、TestRedisAndMock、TestCacheNamespaces 通過相關套件測試 | 補真實多節點 Redis 到期、斷線、刪寫失敗、身分切換、無工作區及共享隔離 |
| B3-10 | TestLogAndRecovery、TestRedisAndMock 通過。Go Log 遮罩輸入並產生請求識別碼 | 補合成機密跨紀錄、錯誤、模擬與產物掃描，以及正式部署拒絕 Mock 的實機證據 |

### B4　Editor 與 Manager

[共用編輯器](../../../../frontend/b1/prototype)的現行程式與 B1 原型錄影需求分開判讀。下列操作仍需在真實宿主留圖及網路摘要。

| 案例 | 已有證據 | 缺口與重測條件 |
|---|---|---|
| B4-01 | [宿主整合](../components/frontend/manager-integration/README.md)有同源握手、實例與版本檢查。可逆的 aggregate 圖僅允許既有 jq 節點的 jq 和 response 節點的 status 送審，缺安全寫回能力時匯出 | 補 RBAC、強 ETag 與條件 PATCH 的真實雙實例往返、缺來源防覆寫與瀏覽器憑證檢查 |
| B4-02 | Flow.vue、Inspector.vue、document.ts、useHistory.ts 有畫布、引用改名與歷史操作 | 補連接埠篩選、拖放與循環、子圖複製分組、布局復原、jq 定位及 OpenAPI 匯入驗收 |
| B4-03 | Editor.vue 提供並排操作。B1 實測錯誤原文、定位與最後有效畫布。宿主有衝突檢查 | 補競爭寫入保留兩版、語意錯誤交付阻擋、註解鍵序及雙目標唯讀預覽重驗 |
| B4-04 | OfflineLab.vue 與 Inspector.vue 有獨立及節點 jq Playground，使用離線 WASM | 補多筆與超限、錯誤位置、耗時大小、明確套用、不可逆 Mapping 及範本逐份建稿 |
| B4-05 | offline.ts 與 OfflineLab.vue 有 Mock、Pin、解除與過期提示。B1 的 503 後成功為固定事件 | Live／Hybrid 尚未開放。補授權、確認、缺樣本零派送與正式產物排除測資 |
| B4-06 | trace.ts 原型時間軸有六筆單步紀錄 | 補真正執行器斷點、子流程、雙向定位、剩餘額度與線上軌跡離線零派送重播 |
| B4-07 | Gallery.vue 及 B1 Chrome 159 紀錄涵蓋繁中、三種主題模式與四尺寸基本布局 | 補手機、英文、完整鍵盤與命令面板、焦點、非色彩提示及宿主樣式隔離 |

### B5　CLI 與 Go 產碼

| 案例 | 已有證據 | 缺口與重測條件 |
|---|---|---|
| B5-01 | [CLI](../../../../contracts/cmd/boxer) 的 TestProject、TestEditorFiles 通過，提供驗證、測試、模擬及產出入口 | 補無 Kong 與治理服務的完整指令、退出碼、錯誤定位、編輯器同源產物清單 |
| B5-02 | [gogen.TestProject](../../../../contracts/composition/gogen/project_test.go) 合併聚合、POST、PUT，獨立 consumer 模組以 GOWORK=off、唯讀相依測試通過。C001 另有啟動實測 | 補乾淨環境取得相依、多端點同程序啟動與逐路由實收 |
| B5-03 | TestGeneratedProxyFollowup 通過。Kong 3.10.0.0 實測訂單前加工、原上游 1 次、追加 GET 2 次、合併 total=105 | 補同流程雙端 HTTPS、404、逾時、提前回應零轉送與最終單次回應 |

### B6　選配治理與部署

| 案例 | 已有證據 | 缺口與重測條件 |
|---|---|---|
| B6-01 | C001 無治理可執行。server v2 測試含跨工作區 404、草稿、版本、部署匯出及 ROLLBACK_EXPORT 稽核 | 受管發布已驗合成控制面。補真實核准版套用、資料面流量、真實回滾與稽核逐筆核對。匯出成功只證明產物可取得 |
| B6-02 | Enterprise 3.10.0.0 無授權模式有 P0 Traditional 基線及 B2、B3 DB-less 流量 | 補 OSS、有授權 Enterprise、Hybrid 與其他版本，按組合執行新版安裝、更新、還原及資料面探測 |
| B6-03 | C001 換綁隔離服務。TestCompositionExport 檢查敏感 YAML，Kong 負例拒絕錯綁與部分超限設定 | 補機密參照輪替、下層僅限縮額度、拒絕後舊版持續回應及部署與稽核掃描 |

### B7　發行驗收缺口

| 案例 | 可沿用的準備資料 | 尚需候選版證據 |
|---|---|---|
| B7-01 | B2-03 的 active-only 輸入與實收斷言 | 同版編輯器、CLI、Kong、產碼 Go 的預期與交叉差異，逐列補 B2–B5 適用變體及專屬結果 |
| B7-02 | B3 預算、快取與 B6 回滾匯出案例 | 負載與樣本數、延遲分布、失敗率、記憶體、呼叫量、逾時超額與失聯復原、實際回滾及預設值依據 |
| B7-03 | [Boxer](../../../../kong/plugins/boxer/README.md) 與 [boxer-jq](../../../../kong/plugins/boxer-jq/README.md) 安裝說明 | 授權與相依盤點、版本套件與預建映像、兩外掛乾淨獨立安裝、支援矩陣及還原說明 |
