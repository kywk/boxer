# Boxer 共用編輯器

在 frontend/b1 使用 Node 22.23.1，執行下列命令並開啟 Vite 顯示的本機網址。原型有專用 lockfile 與建置目錄，不載入既有 main、IR 或 API proxy。

```sh
npm ci
sh engine/build.sh
npm run dev
```

[Manager 整合探查與待測項](manager/README.md) · [設計規格](../../docs/composition/editor-spec.md)

WASM 引擎由相鄰 contracts 模組以 Go 建置，變更後請重跑 engine/build.sh。獨立模式可匯入與下載 YAML，草稿只存於本機。來源選單提供的 Manager 範例用於模擬。實際宿主須另安裝。僅使用合成資料。

[雙模式快速入門](../../docs/composition/quickstart.md) · [實際 WASM 與瀏覽器驗收](../../lab/b4/README.md)

## P4 操作與驗證紀錄（初版歷史）

以下記錄為早期固定圖原型。現行版本支援動態圖、改名及離線執行 jq 與 TestSuite。示範時間軸仍使用固定事件。

prototype/example.yaml 是 [規格範例](../../docs/composition/examples/composition.yaml) 的副本。只支援這四個節點的固定順序與 compose 兩個純量輸入。畫布以來源範圍替換欄值，解除時保留 null 供重接。Mock 使用固定事件與資料，不執行 jq、編譯或發送請求。請勿輸入真實客戶資料。自動儲存含錯誤原文，本機重開錯誤草稿時以原始範例作為有效畫布。

| 案例 | 可重現步驟 | 已驗證範圍及待補 |
|---|---|---|
| UX01 | 切換來源，按實例預覽的內嵌、展開、返回 | 儲存隔離邏輯通過，真實往返待測 |
| UX02 | 清除兩組對應，拖曳兩個 .body 到 compose 同名欄位，也可按來源按鈕 | 解除與重接保留註解測試通過。待測實際拖放、密集連線，尚未提供改名與布局復原 |
| UX03 | Split 插入錯誤，點未同步定位，補上 ] 或還原有效版 | 解析與修正測試通過。未實作產物預覽 |
| UX04 | 勾 Pin，單步或測試 Mock，再取消重試並重測 | 事件測試通過。客戶 0 次，保單 503、等待 100 ms、200。改條件標為過期 |
| UX05 | 元件展示切換主題，以 Tab、Enter 操作 | 提供繁中、淺深與自動主題。英文、鍵盤全流程及尺寸實測待補 |
| UX06 | 選 C、D 檢查缺來源及唯讀 | 無 Live 入口。衝突、缺樣本與 jq 超限待補 |

本次 `npm run build` 通過，`node --experimental-strip-types --test check.mjs` 4/4 通過。既有專案未安裝 node_modules，原型已獨立安裝。未找到 playwright-core，未執行瀏覽器驗收或錄影。B1-04 仍需在 1280×720、1440×900、1920×1080、2560×1440 與手機核對內嵌、全螢幕、錯誤畫面和雙主題，記錄瀏覽器版本及網路摘要。後續優先補端點選取與組裝，再以正式文件模型替換 document.ts 的範例限制及 trace.ts 的固定事件。

## F4-01 獨立離線 Editor

在保留相鄰 `contracts/` 的隔離建置副本中，沿用發行流程的 Go、npm 離線快取與暫存目錄。從 `frontend/b1` 執行下列命令。

```sh
npm ci --offline --no-audit --no-fund --engine-strict
GOFLAGS='-mod=readonly -buildvcs=false' npm run build:editor
BOXER_CLI=/absolute/path/to/boxer node --test --test-name-pattern='離線 Editor' check.mjs
```

發行端新增獨立的 `boxer-editor` 工件時，可沿用 manager-ui 的來源暫存與版本紀錄。以 `build:editor` 取代該分支的引擎與 UI 建置兩步，按原流程比對 `public/engine/{worker.js,boxer.wasm}` 與 `editor/dist/engine/`，將整份 `editor/dist/` 放入工件的 `web/`。預設 `npm run build` 仍供 Manager 使用。

以本機 HTTP 靜態站提供 `web/`，開啟目錄網址（尾端含斜線）或 index.html。支援子路徑，不支援直接雙擊 file://。不需要 Kong 或外部服務。

1. 輸入專案名稱並開啟，先匯入 Composition，再從「環境與測資」匯入 Environment 與 TestSuite。匯入測試套件會選取第一個案例。
2. 修改 jq，執行 Run TestSuite。對照 CLI 前解除 Pin，分別匯出三份 YAML。可在另一專案重新匯入，再用相同檔案執行 `boxer simulate composition.yaml --env environment.yaml --suite tests.yaml --case active-only` 與 `boxer test composition.yaml --env environment.yaml --suite tests.yaml`。依實際檔名與案例調整。
3. 同一瀏覽器來源、站台目錄與專案名稱共用一份 Composition 草稿，包含尚未修正的 YAML 原文。環境、測資及結果只留在記憶體，匯入流程、切換專案或重新整理會重設。請先匯出，勿輸入機密。本機草稿沒有加密或跨使用者存取控制。

### F4-04 受管全頁入口

以 `npm run build:editor` 產生同一份 `editor/dist/`，由管理服務同源 HTTPS 提供。預設離線，`?mode=managed` 列出工作區及受管實例。Manager adapter 使用已核准的 Editor 路徑，以新分頁（`target="_blank" rel="noopener"`）開啟，保留原實例頁。以 URLSearchParams 編碼下列參數。

```text
index.html?mode=managed&from=manager&workspaceId=demo&targetId=stage&instanceId=<uuid>&routeId=<uuid>
```

Editor 僅在頂層視窗載入受管資料，重新查詢實例、核對 Route，使用同源工作階段及回應的 CSRF 標頭。401 時另頁登入後重新載入。勿傳權杖、來源、Admin URL 或返回網址。關閉按鈕僅關閉分頁，原頁重新取得焦點時由 adapter 重讀實例。

共用畫布的編輯只保留在記憶體，按「儲存草稿」才條件寫入 v2。發布以伺服器驗證差異為準。查詢既有作業可另帶 `deploymentId` 或輸入 ID 更新狀態。斷線時留在原頁同鍵重試，UNKNOWN／PARTIAL 僅送查證。部署與查證需 F4-03 路由，缺少路由時顯示錯誤，不切回實驗 PATCH。
