# P1　Manager 入口探查

**B1-01 尚未通過。** 本次唯讀執行 `docker ps --filter name=kong --format '{{.Image}} {{.Ports}}'` 結果為空。沒有指定 OSS、Enterprise 版本或可用實例網址，未建立實例、呼叫 Admin API 或寫入 Kong。此結果無法排除其他名稱或遠端的環境。

## 本機證據與決策

- [ADR 0013](../../../docs/adr/0013-manager-and-optional-server.md) 優先內嵌並允許帶實例上下文展開。[ADR 0001](../../../docs/adr/0001-kong-manager-integration.md) 的獨立頁假設不足以驗收。
- [現有 schema](../../../kong/plugins/boxer/schema.lua) 要求 route，排除 service 與 consumer，config 要求 plan、plan_hash。無 YAML 與編輯位置欄位，不能從這兩欄保證還原來源。C 模擬此情境並封鎖編輯。
- 既有 frontend/package.json 未宣告 Manager 元件庫。原型獨立使用 Vue、原生表單與限定在 .bx 的樣式。目標 Manager 的擴充點、Vue 版本、鍵盤焦點、主題注入及打包相容性均待實機核對。

## 宿主替身

App.vue 在實例預覽、內嵌及全螢幕布局間切換。同一個 Editor 保留展開前的狀態。hosts.ts 提供工作區／route／實例組成的 id、來源、可寫權限與選配主題。drafts.ts 以 id 隔離本機草稿。取消回到本次開啟的內容，返回實例後可並排核對草稿與模擬線上來源。只供合成資料使用。

| 替身 | 初始內容 | 操作後預期 |
|---|---|---|
| sales/route-a/A | customer-overview | 修改名稱並返回，重開只看到 A 的草稿變更 |
| sales/route-b/B | customer-summary | 編輯後取消，重開與原始 B 相同 |
| C / D | 缺來源 / 無寫入權 | C 無編輯入口，D 可看來源但禁止回寫 |

check.mjs 在記憶體測試儲存介面，A 增加註解、B 取消後逐字不變、D 無寫入。上表的 UI 流程及兩份真實實例差異仍待實測。

## 實機接續

1. 在 P0 指定的兩種 Manager 各建立兩個 route 綁定實例，記下版本、權限與修改前設定。先找外掛設定頁可用的自訂區塊及儲存事件。
2. 可內嵌時由該區塊掛載編輯器，傳入實例上下文、主題、已核對的來源與返回動作。若只能連結，改由設定頁導向帶實例識別的全螢幕頁。若兩者均不支援，評估只修改外掛詳情頁與路由的整合建置。
3. 真實儲存需另接宿主授權、版本比對、設定差異確認與提交介面，後端重驗工作區及綁定。不將 Admin API 憑證放進網址或本機儲存。逐一驗證 A 儲存、B 取消、重新載入、拒寫與返回，留下兩份設定差異及錄影。
