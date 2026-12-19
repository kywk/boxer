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
