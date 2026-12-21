# B4 U2 Editor 瀏覽器整合報告

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../../README.md)。

2026-12-20 台灣時間，整合基線 `667a982`。**5 項必要案例，同輪全數通過（exit 0）。**

## 建置與環境

- `frontend/b1/engine/build.sh` 與 `npm run build` 均以 0 結束。沿用已安裝的前端依賴，在 worktree 內的暫存副本建置。Go 1.23.12、Node 22.23.1、Vite 8.4.4，WASM 成品 8,254,687 B。
- macOS arm64、Chrome 159.0.8154.113、Playwright Core 1.58.2，1440×900、DPR 1、繁中。以正式 `dist` 靜態服務及實際 `host.js`＋Editor iframe 執行，Manager Admin API 使用兩個合成實例。
- Chrome 使用獨立暫存設定檔與各案例 context，loopback 隨機埠、僅 GET、阻擋跨來源與 WebSocket。本機沙箱限制 loopback 監聽，經本機執行授權完成。

## 實測

| 案例 | 觀測結果 | HTTP／WASM／Worker | 結果 |
| --- | --- | ---: | --- |
| active-only | `200`、`Content-Type: application/json`、`{"id":"C001","name":"Alice","activePolicies":["P001"]}`，整套 `{ "passed": 1 }`。357 ms，格式化輸出 194 B。 | 7／2／2 | PASS |
| jq | 載入合成 Mock，`.customer.name \| ascii_upcase` 實際輸出 `"ALICE"`，錯誤篩選式 `[` 顯示 `Error: invalid jq syntax`。 | 7／2／2 | PASS |
| 錯誤 YAML | `broken: [` 定位第 51 行、第 10 欄，游標 1085，保留 4 節點與 3 連線。工具列停用測試及清除對應，還原後恢復。環境與測資入口也未啟動引擎。 | 3／0／0 | PASS |
| Manager | A 草稿 `result.status` 200→201，唯讀預覽差異正確且無儲存按鈕，返回同頁重開保留。同頁切換 B 時 YAML 節點等於 B 原始設定，無 A 註解。合成 API 10 次 GET。 | 23／0／0 | PASS |
| 主題 | 手動深色、淺色及跟隨系統雙向切換，實際背景色 `rgb(16, 20, 28)`、`rgb(244, 246, 249)`。 | 3／0／0 | PASS |

本輪共 43 次本機 HTTP，含 4 次 WASM、4 次 Worker。跨來源請求、WebSocket、非 GET、HTTP ≥400、pageerror 與 console error 均為 0。

## 修正與回歸

- B4-03 前次可從「環境與測資」繞過錯誤 YAML 封鎖。本輪兩個入口均通過，錯誤期間 WASM 載入 0 次，還原後可重新測試。
- Manager 測試服務已補上 `protocol.js` 匯入的 `/bundle/graph.js`，排除 404。首次重跑因舊版唯讀提示逾時，更新提示斷言並檢查儲存按鈕不存在後，完整五案通過。

## 證據與範圍

- 終端輸出 `驗證結束 · 失敗 0/5`。本次截圖目錄由腳本印出，`boxer-b4.png` 記錄 active-only 回應及整套斷言。
- [重跑方式](../b1/browser/README.md) · [驗證腳本](../../../../../lab/b1/browser/verify.cjs)
- 具授權的 Kong Manager 實機與線上回寫仍待驗。Live／Hybrid、Pin 與真實執行斷點／回放需後續對應驗收。
