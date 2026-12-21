# 共用 Editor 的 Manager 宿主

此目錄供本機 iframe 整合。受管全頁入口使用同層 editor 目錄。示範模式使用 hosts.ts 的替身與依 id 隔離的本機草稿。Manager iframe 由 Manager.vue 接收宿主快照，aggregate.ts 核對來源與可回寫差異。Host.writable 只決定是否可編輯草稿，線上儲存另依宿主授權。session 草稿只保存在記憶體。

[安裝、API 契約、限制與兩實例驗證](../../manager-integration/README.md)

Manager 以 Route 與 Kong 圖還原 Composition，沿用原服務表驗證往返。預覽依節點類型找出可修改欄位，草稿變動後需重新預覽。經授權的 aggregate 可寫入既有 jq 與狀態碼，流程編輯另需宿主明確授權。proxy 可匯出 YAML，無法核對的圖退回原設定 JSON。共用畫布未完整呈現的 after 與 service_response.body 請以 YAML 核對。
