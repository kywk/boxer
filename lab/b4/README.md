# B4 U2 Editor 瀏覽器整合報告

2026-12-20 台灣時間，整合基線 `fcf5971`。**5 項必要案例，4 項通過、1 項缺陷待修。**

## 建置與環境

- `frontend/b1/engine/build.sh`、`npm ci --offline --no-audit --no-fund`、`npm run build` 均以 0 結束。Go 1.23.12、Node 22.23.1、npm 10.9.8、Vite 8.4.4，WASM 成品 7,370,327 B。
- macOS arm64、Chrome 159.0.8154.113、Playwright Core 1.58.2，1440×900、DPR 1、繁中。以正式 `dist` 靜態服務及實際 `host.js`＋Editor iframe 執行，Manager Admin API 使用兩個合成實例。
- Chrome 使用獨立暫存設定檔與各案例 context，loopback 隨機埠、僅 GET、阻擋跨來源與 WebSocket。本機沙箱限制 loopback 監聽，經本機執行授權完成。

## 實測

| 案例 | 觀測結果 | HTTP／WASM／Worker | 結果 |
| --- | --- | ---: | --- |
| active-only | `200`、`Content-Type: application/json`、`{"id":"C001","name":"Alice","activePolicies":["P001"]}`，整套 `{ "passed": 1 }`。376 ms，格式化輸出 194 B。 | 7／2／2 | PASS |
| jq | 載入合成 Mock，`.customer.name \| ascii_upcase` 實際輸出 `"ALICE"`，錯誤篩選式 `[` 顯示 `Error: invalid jq syntax`。 | 7／2／2 | PASS |
| 錯誤 YAML | `broken: [` 定位第 51 行、第 10 欄，游標 1085，保留 4 節點與 3 連線。工具列停用測試及清除對應，還原後恢復。另一路徑仍可執行測試。 | 5／1／1 | FAIL |
| Manager | A 草稿 `result.status` 200→201，預覽差異正確，返回同頁重開保留。同頁切換 B 時 YAML 節點等於 B 原始設定，無 A 註解。合成 API 10 次 GET。 | 22／0／0 | PASS |
| 主題 | 手動深色、淺色及跟隨系統雙向切換，實際背景色 `rgb(16, 20, 28)`、`rgb(244, 246, 249)`。 | 3／0／0 | PASS |

有效五項案例共 44 次本機 HTTP，含 5 次 WASM、5 次 Worker。離線執行僅請求引擎資產。跨來源請求、WebSocket、非 GET、HTTP ≥400、pageerror 與 console error 均為 0。首輪 jq 因兩個同名按鈕定位失敗，修正腳本後僅補跑 jq（exit 0），其餘案例沿用首輪紀錄（exit 1）。

## 缺陷交接 Astra

**B4-03／U2 的 YAML 語法錯誤可經環境與測資啟動離線測試。**

- 重現步驟為本機專案 → Split → 插入錯誤 → 環境與測資 → Run TestSuite。
- 實際仍啟動 1 次 WASM，由引擎回報 `Error: composition.yaml [go] YAML: yaml: line 51: did not find expected node content`。
- 預期所有 TestSuite 執行入口皆受 Editor 的 `blocked` 狀態約束，錯誤 YAML 時引擎載入 0 次，還原有效版即可恢復執行。`Editor.vue` 的 `blocked` 已用於工具列，`OfflineLab.vue` 的 TestSuite 按鈕與 `run()` 尚未使用該狀態。

## 證據與範圍

- `/tmp/boxer-b4.png`　active-only 回應及整套斷言通過，1440×900。
- `/tmp/boxer-b4-yaml-bypass.png`　錯誤 YAML 由對話框啟動 WASM 的診斷，1440×900。
- [重跑方式](../b1/browser/README.md) · [驗證腳本](../b1/browser/verify.cjs)
- 具授權的 Kong Manager 實機與線上回寫仍待驗。Live／Hybrid、Pin 與真實執行斷點／回放需後續對應驗收。
