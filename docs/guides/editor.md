# 編輯、測試與儲存

| 入口 | 登入與資料來源 | 儲存的影響 |
|---|---|---|
| [獨立 Editor](quickstart.md#共用-editor) | 無需登入，匯入本機 YAML | 專案草稿留在瀏覽器，另外匯出檔案 |
| [本機 OSS 示範](../../lab/oss/README.md) | 127.0.0.1:39102，使用 boxer 與示範目錄 .env 的 EDITOR_PASSWORD | 預覽並確認後更新指定測試實例 |
| [受管 Editor](../../frontend/b1/README.md) | 同源站台 `?mode=managed`，以 OIDC 登入並選取工作區 | 共用草稿與部署分開，需通過伺服器檢查 |

## 修改 Customer Overview

1. 本機專案匯入[流程](../composition/examples/composition.yaml)，在「環境與測資」匯入[環境](../composition/examples/environment.yaml)與[測試套件](../composition/examples/tests.yaml)。使用示範環境時直接從 [Plugins](http://127.0.0.1:39102/plugins) 開啟 customer-overview 的 boxer，按「全螢幕開啟 Editor」。
2. 切到 Split，選取 compose，對照 YAML 中的 `.active == true`。解除已固定的 Mock，再執行 active-only，確認只有 P001。
3. 在示範實例將 result 的 status 改成 201，預覽差異並確認儲存。從[驗收頁](http://127.0.0.1:39100/demo)查詢 C001，核對 HTTP 201，再依相同步驟改回 200。原測資預期 200，修改期間斷言會不符。
4. 獨立模式請分別匯出三份 YAML，再用 CLI 重跑測試。示範頁重新整理前先匯出未儲存變更。

## 編輯條件分支

在本機 offer-selection 選「＋ 流程控制」。If / Else 判斷 VIP，False 接 Switch，以 business、member 和預設值選取優惠。Merge 只接選中的結果。分別測試 vip、business、member、guest，預期折扣為 25、15、10、0%。參閱[節點契約](../architecture/composition.md)。

## 看不到入口或無法儲存

Manager 原生表單只提供外掛欄位。若 Configuration 顯示 Request rejected，先確認是否能從 Boxer 入口讀取指定實例。請勿以原生 Save 覆蓋圖設定。若沒有入口，核對 [GUI build 與轉接程式](../../frontend/manager-integration/README.md)、登入來源及 Route 綁定。

受管入口透過新分頁開啟。目前只允許調整已登錄 aggregate 的既有 jq 程式與回應狀態碼。未取得寫入權限或節點證據時，依顯示的能力預覽或匯出。草稿版本衝突請重新讀取並比對。詳見[發布條件](../architecture/management-api.md)。
