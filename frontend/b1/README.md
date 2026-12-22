# Boxer 共用編輯器

[操作指南](../../docs/guides/editor.md) · [Manager 宿主](manager/README.md)

## 介面語系

介面文字集中在 `i18n/`。`en.ts` 是來源字典，`zh-TW.ts` 與 `zh-CN.ts` 須有相同的鍵與 `{name}` 占位符，`check.mjs` 會檢查。元件與模組以 `t('鍵', 參數)` 取字串，切換語系時畫面與 computed 會一起更新。已顯示的錯誤訊息維持產生當下的語言。語系依序取自網址 `?lang=`、localStorage `boxer:locale`、瀏覽器語言，最後用英文。判斷規則由 `../manager-integration/i18n.js` 提供，Editor 選定的語系也會套用到共用 protocol 的錯誤訊息。

## 獨立離線 Editor

在保留相鄰 `contracts/` 的隔離建置副本中，沿用發行流程的 Go、npm 離線快取與暫存目錄。從 `frontend/b1` 執行下列命令。

```sh
npm ci --offline --no-audit --no-fund --engine-strict
GOFLAGS='-mod=readonly -buildvcs=false' npm run build:editor
BOXER_CLI=/absolute/path/to/boxer node --test --test-name-pattern='離線 Editor' check.mjs
```

從專案根目錄執行 `sh scripts/composition/release.sh package editor "$out" "$version"`，指定新的輸出位置與版本。此流程建置 Editor、核對 WASM 及 worker，將靜態網站放在套件的 `web/` 目錄。預設 `npm run build` 仍供 Manager 使用。

以本機 HTTP 靜態站提供 `web/`，開啟目錄網址（尾端含斜線）或 index.html。支援子路徑，不支援直接雙擊 file://。不需要 Kong 或外部服務。

1. 輸入專案名稱並開啟，先匯入 Composition，再從「環境與測資」匯入 Environment 與 TestSuite。匯入測試套件會選取第一個案例。
2. 修改 jq，執行 Run TestSuite。對照 CLI 前解除 Pin，分別匯出三份 YAML。可在另一專案重新匯入，再用相同檔案執行 `boxer simulate composition.yaml --env environment.yaml --suite tests.yaml --case active-only` 與 `boxer test composition.yaml --env environment.yaml --suite tests.yaml`。依實際檔名與案例調整。
3. 同一瀏覽器來源、站台目錄與專案名稱共用一份 Composition 草稿，包含尚未修正的 YAML 原文。環境、測資及結果只留在記憶體，匯入流程、切換專案或重新整理會重設。請先匯出，勿輸入機密。本機草稿沒有加密或跨使用者存取控制。

### 受管全頁入口

以 `npm run build:editor` 產生同一份 `editor/dist/`，由管理服務同源 HTTPS 提供。預設離線，`?mode=managed` 列出工作區及受管實例。Manager adapter 使用已核准的 Editor 路徑，以新分頁（`target="_blank" rel="noopener"`）開啟，保留原實例頁。以 URLSearchParams 編碼下列參數。

```text
index.html?mode=managed&from=manager&workspaceId=demo&targetId=stage&instanceId=<uuid>&routeId=<uuid>
```

Editor 僅在頂層視窗載入受管資料，重新查詢實例、核對 Route，使用同源工作階段及回應的 CSRF 標頭。401 時另頁登入後重新載入。勿傳權杖、來源、Admin URL 或返回網址。關閉按鈕僅關閉分頁，原頁重新取得焦點時由 adapter 重讀實例。

共用畫布的編輯只保留在記憶體，按「儲存草稿」才條件寫入 v2。發布以伺服器驗證差異為準。查詢既有作業可另帶 `deploymentId` 或輸入 ID 更新狀態。斷線時留在原頁同鍵重試，UNKNOWN／PARTIAL 僅送查證。部署與查證需受管部署路由，缺少路由時顯示錯誤，不切回實驗 PATCH。
