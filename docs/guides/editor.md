# 編輯、測試與儲存

[English](editor.en.md)

| 入口 | 登入與資料來源 | 儲存的影響 |
|---|---|---|
| [獨立 Editor](quickstart.md#共用-editor) | 無需登入，匯入本機 YAML | 專案草稿留在瀏覽器，另外匯出檔案 |
| [本機 OSS 示範](../../lab/oss/README.md) | 127.0.0.1:39102，使用 boxer 與示範目錄 .env 的 EDITOR_PASSWORD | 預覽並確認後更新指定測試實例 |
| [受管 Editor](../../frontend/b1/README.md) | 同源站台 `?mode=managed`，以 OIDC 登入並選取工作區 | 共用草稿與部署分開，需通過伺服器檢查 |

介面支援英文、繁體中文與簡體中文。從右上角選單切換，瀏覽器會依來源記住選擇。也可在網址加上 `?lang=en`、`?lang=zh-TW` 或 `?lang=zh-CN`。未指定時依瀏覽器語言，無法對應則用英文。Kong Manager 內的 Editor，以及 Manager 頁面注入的 Boxer 按鈕與狀態列都沒有選單，會沿用同一 Manager 來源記住的選擇，否則依瀏覽器語言。

## 用 Low-code 畫布組合客戶與保單

### 1. 匯入三份檔案

先[啟動獨立 Editor](quickstart.md#共用-editor)，輸入專案名稱後按「開啟或建立」。按「匯入 YAML」選[流程](../composition/examples/composition.yaml)，再開「環境與測資」，依序匯入 [Environment](../composition/examples/environment.yaml) 與 [TestSuite](../composition/examples/tests.yaml)。關閉對話框，選 Flow 和「全圖」。

![客戶與保單的本文都連到 compose，右側列出輸入名稱](../images/flow.png)

兩個 HTTP 節點都從 `request.path.id` 取得 C001。點選 `compose`，在「Mapping · 輸入來源」確認 `customer` 對應 `customer.body`、`policies` 對應 `policies.body`。需要重新接線時，從來源節點的輸出點拖到對應輸入點。最後選 `result`，確認 `body` 來自 `compose`。

### 2. 修改篩選條件，觀察結果

回到 `compose`，按「定位 YAML」進入 Split。在右側 jq 欄位將 `select(.active == true)` 改為 `select(.active == false)`，按「套用 jq」。中間的 YAML 會同步更新。未套用的內容不參與測試，離開節點就會捨棄。

![Split 顯示修改後的 false 條件、相依圖與 jq 編輯欄](../images/split.png)

按 **Run TestSuite**，若有固定的 Mock 先解除 Pin 再重跑。現在回應仍是 HTTP 200，卻選到了失效的 P002，所以 `active-only` 顯示 `expect.response mismatch`。關閉對話框，按「復原」回到 `true`，重新執行。

### 3. 核對回應並帶走成果

![離線 TestSuite 回傳 Alice、P001 與 HTTP 200，整套驗證通過](../images/suite.png)

確認右側顯示 P001 和「整套驗證通過」。下方「示範時間軸」只播放合成事件。請以 TestSuite 判斷 Mock 結果。

「匯出 YAML」只下載流程。另從「環境與測資」匯出 Environment 與 TestSuite，再用 [CLI](quickstart.md#獨立-cli) 重跑。瀏覽器只保留流程草稿，重新整理、切換專案或匯入流程會重設環境和測資。請使用合成資料。

## 在本機 Kong 驗證實例

依[本機驗收指南](../../lab/oss/README.md)啟動示範環境，從 Plugins 開啟 customer-overview 的 boxer，按「全螢幕開啟 Editor」。在示範實例將 result 的 status 改成 201，預覽差異並確認儲存。從[驗收頁](http://127.0.0.1:39100/demo)查詢 C001，核對 HTTP 201，再依相同步驟改回 200。原測資預期 200，修改期間斷言會不符。
重新整理示範頁前，先匯出未儲存的變更。

## 編輯條件分支

在離線 Editor 另開專案，匯入[流程控制範例](../../contracts/composition/testdata/targets/flow-control.yaml)，選 `choose`，按「自動布局」及「全圖」。圖中 `choose` 以已套用的 `.code == 200` 決定取用 `selectPolicy` 或空陣列。右側「建立 If 條件」是新條件的輸入區，原條件可按「定位 YAML」查看。

![choose、selectPolicy 和多種 Merge 在同一張畫布上](../images/branch.png)

另一個範例在本機 Kong 示範環境。開啟 offer-selection 選「＋ 流程控制」。If / Else 判斷 VIP，False 接 Switch，以 business、member 和預設值選取優惠。Merge 只接選中的結果。分別測試 vip、business、member、guest，預期折扣為 25、15、10、0%。參閱[節點契約](../architecture/composition.md)。

## 其他編輯介面

若來源是 Gateway IR v1.0 JSON，請使用[另一套 IR 畫布與測試面板](../../frontend/README.md)，以 Import IR 載入。

## 看不到入口或無法儲存

Manager 原生表單只提供外掛欄位。若 Configuration 顯示 Request rejected，先確認是否能從 Boxer 入口讀取指定實例。請勿以原生 Save 覆蓋圖設定。若沒有入口，核對 [GUI build 與轉接程式](../../frontend/manager-integration/README.md)、登入來源及 Route 綁定。

受管入口透過新分頁開啟。目前只允許調整已登錄 aggregate 的既有 jq 程式與回應狀態碼。未取得寫入權限或節點證據時，依顯示的能力預覽或匯出。草稿版本衝突請重新讀取並比對。詳見[發布條件](../architecture/management-api.md)。
