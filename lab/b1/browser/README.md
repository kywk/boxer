# Editor 瀏覽器驗證

B4 U2 整合後改用正式建置的 Editor 與 WebAssembly 引擎。五項案例涵蓋 active-only、jq、錯誤 YAML、Manager 實例隔離與主題切換。[本輪實測與缺陷](../../b4/README.md)

## 執行

從儲存庫根目錄執行，需 Go、Node 22、本機 Chrome 與 Playwright Core 1.58.2。先建置引擎再建置前端。

```sh
frontend/b1/engine/build.sh
(cd frontend/b1 && npm ci && npm run build)

# 指向既有的 Playwright 暫存安裝目錄
b1_tool=/tmp/boxer-b1-browser.p0v6yt/tool
NODE_PATH="$b1_tool/node_modules" node lab/b1/browser/verify.cjs
```

本機 npm 快取可用時，可複製至專用暫存目錄，改以 `npm ci --offline --no-audit --no-fund --cache <暫存快取目錄>` 安裝。Go 可設專用 `GOCACHE` 與 `GOPROXY=off` 使用既有 module 快取。Chrome 路徑可由 `CHROME_PATH` 指定。

腳本透過 loopback 隨機埠提供 `frontend/b1/dist`、既有 Manager 宿主與合成唯讀 API，並為各案例建立隔離 Chrome context。只允許該來源的 GET，結束自動關閉服務及 Chrome。任一案例失敗回傳非零結束碼並繼續驗證其他案例。

可在腳本後指定 `suite`、`jq`、`yaml`、`manager` 或 `theme` 單獨驗證。主要截圖為 `/tmp/boxer-b4.png`，失敗證據另存於 `/tmp/boxer-b4-*.png`。
