# B1-04 桌面 UI 驗證簡報

**2026-12-20 台灣時間，指定的原型操作 5/5 通過，兩次執行皆以 0 結束。**

## 實測環境

- 原型版本 `8718e84`，macOS arm64，Node 22.23.1、npm 10.9.8、Playwright Core 1.58.2、Chrome 159.0.8154.113。
- `frontend/b1` 的 `npm ci` 使用本機快取離線安裝 37 個套件。Playwright Core 安裝於暫存目錄。
- 主案例以 1440×900、1× DPR、繁中執行。另做四種桌面尺寸的基本布局檢查。Vite 採 127.0.0.1 隨機埠，Chrome 每次啟動新設定檔、每組案例建立新 context，攔截非本機頁面請求。
- Manager A–D 為宿主替身。Mock 時間軸及資料由原型固定事件產生，草稿寫入隔離瀏覽器的 localStorage。

## 驗證結果

| 案例 | 實際操作與通過條件 | 頁面請求數 |
| --- | --- | ---: |
| UX01 | A 內嵌修改 YAML 名稱及註解、展開、返回、切換來源及重新載入後重開，草稿逐字保留，模擬線上原文維持原值。B 修改後取消，本機專案原文各自核對通過。 | 34 |
| UX06 子集 | C 顯示缺 YAML 且沒有編輯入口。D 可讀原文，文字區唯讀，儲存、清除對應與插入錯誤停用。 | 17 |
| UX05 子集 | 手動淺／深色及系統自動切換通過。元件展示可以 Enter 打開抽屜。深色 Flow 在 1280×720、1440×900、1920×1080、2560×1440 的內嵌與全螢幕皆無根頁水平溢位，Mock 按鈕在視窗內。 | 17 |
| UX04 | Pin 後單步逐筆核對 6 筆時間軸，Mock 全跑一致。停用重試出現過期提示，重跑停在保單 503；解除 Pin 再測，客戶事件改為 85 ms。 | 17 |
| UX03 子集 | Split 插入 `broken: [`，未同步提示第 51 行、第 10 欄，點擊後焦點移至 YAML 末尾（游標 1085）。保留最後有效連線，停用對應、單步及 Mock。重載保留錯誤原文；補 `]` 與還原有效版均可恢復。 | 34 |

Pin 與重試的實際時間軸為 customer Pin 0 ms（0 次呼叫）、policies 503 #1 60 ms、等待 100 ms、200 #2 80 ms、compose jq 9 ms、result 200 3 ms。取消重試後僅保留前兩筆事件。

末次執行共記錄 119 筆頁面請求（含載入及重載），全部為本機 Vite。Pin／重試操作期間新增請求 0，跨來源請求、HTTP ≥400、pageerror 及 console error 均為 0。

## 畫面證據與觀察

| 暫存截圖 | 畫面 |
| --- | --- |
| `/tmp/boxer-b1-ui.png` | 深色 Manager A 全螢幕，Pin 與重試時間軸六筆。1440×931 全頁截圖，視窗為 1440×900。 |
| `/tmp/boxer-b1-ui-yaml.png` | 淺色 Split 錯誤、停用控制項及已定位的 YAML。1440×900。 |

- Flow 在 1440×900 視窗產生 931 px 全頁高度，時間軸底端需要少量垂直捲動。
- Split 在 100% 縮放時畫布可視寬 562 px、內容寬 738 px，初始畫面右端 result 節點超出可視區，需水平捲動或縮放。
- 本輪未發現指定互動的功能錯誤。B1-04 仍待端點選取、組裝、實際拖放、密集連線及內嵌／全螢幕錄影。完整鍵盤流程、手機與英文、真實 Manager 宿主及實際編譯／執行也待後續驗證。

## 重跑方式

從儲存庫根目錄執行，需 Node 22、本機 Chrome 與 Playwright Core。以下為本輪使用的 macOS 離線安裝方式，所有新增工具及 npm 快取都在暫存區。

```sh
b1_tmp=$(mktemp -d /tmp/boxer-b1-browser.XXXXXX)
mkdir -p "$b1_tmp/npm"
cp -cR ~/.npm/_cacache "$b1_tmp/npm/_cacache"
(cd frontend/b1 && npm ci --offline --no-audit --no-fund --cache "$b1_tmp/npm")
npm install --prefix "$b1_tmp/tool" --offline --no-audit --no-fund --cache "$b1_tmp/npm" playwright-core@1.58.2
NODE_PATH="$b1_tmp/tool/node_modules" node lab/b1/browser/verify.cjs
```

若可使用 npm registry，可略過複製快取並移除兩個 `--offline`。Chrome 預設取 `/Applications/Google Chrome.app/Contents/MacOS/Google Chrome`，可用 `CHROME_PATH` 指定。執行環境須允許本機 loopback 監聽及啟動 Chrome，本輪的沙箱 EPERM 已透過本機執行授權解決。

腳本自動啟動並關閉 Vite、Chrome 與各瀏覽器 context；以 PASS／FAIL、請求摘要、畫面量測和結束碼記錄結果。有案例失敗時會繼續其他案例，將失敗畫面留在 `/tmp/boxer-b1-*-fail.png`，最後以非零結束。
