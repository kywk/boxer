# Boxer 前端

編輯 Composition YAML 請使用 [獨立 Editor](b1/README.md)。在 Kong Manager 開啟實例請使用 [Manager 轉接程式](manager-integration/README.md)。以下指令適用於 frontend/src 的 Gateway IR 介面。

## Gateway IR 編輯器

Vue 3 + Vue Flow + TypeScript 視覺化流程編輯器。

透過 **Import IR** 匯入[條件分支範例](../docs/architecture/gateway-ir.md#條件分支)，再按 **▶ Test** 開啟右側面板。下圖是執行前的狀態。若手上是客戶概覽的三份 YAML，請到 [Composition 畫布](../docs/guides/editor.md)。

![Gateway IR 的 HTTP Call、VIP 條件分支、Transform 與測試面板](../docs/images/gateway-ir.png)

## 開發

從隔離副本的 `frontend/` 執行。

```bash
npm ci
npm run dev      # → http://localhost:5173/?prototype
npm run build    # 生產建置
```

開發站台首頁使用受管工作區。開啟 Gateway IR 編輯器時請保留所列的查詢參數。匯出程式碼前請在另一個終端機從 frontend 目錄啟動 [codegen 服務](../codegen/README.md)（Go 1.26.1）。

```bash
cd ../codegen
go run ./cmd serve -addr localhost:8080
# → http://localhost:8080（前端 vite 自動 proxy /api/codegen）
```

## 使用方式

### 流程設計

1. 從左側 **Node Palette** 拖拉節點到畫布
2. 連接節點（自動驗證連線合法性，不合法的連線會被拒絕）
3. 點擊節點在右側 **ConfigPanel** 編輯屬性
   - 所有欄位依節點類型動態顯示
   - 支援 retry/fallback 開關、upstream provider 選擇等進階設定

### 測試執行

4. 點擊 **▶ Test** 開啟測試面板
   - 輸入 Mock Params（JSON，如 `{ "userId": "42" }`）
   - 輸入 Mock Upstreams（JSON，upstream name → mock response）
   - 點擊 **Run** 執行流程
   - 查看 Response（status code + body）和 Trace（每個節點的狀態/耗時）
   - 執行中的節點會在畫布上高亮顯示（綠色=成功、紅色=失敗、黃色脈衝=執行中）
   - 點擊節點可在 ConfigPanel 底部查看該節點的輸出

### 匯出 / 匯入

5. **Export IR** — 匯出 IR JSON 到剪貼簿
6. **Import IR** — 開啟 modal 貼入 IR JSON 載入流程（支援大段 JSON）

### 程式碼生成

匯出前請查[模板限制](../codegen/README.md)。畫布可描述的重試、備援或多層平行等設定會被獨立模板拒絕。

7. **⚙ Go** — 呼叫 codegen service 生成 Go HTTP handler，可預覽並下載
8. **⚙ Lua** — 呼叫 codegen service 生成 Kong Plugin Lua，可預覽並下載

> ⚙ Go / ⚙ Lua 需要 codegen service 運行中（見上方「開發」章節）
