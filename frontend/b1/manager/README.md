# 共用 Editor 的 Manager 宿主

獨立模式使用 hosts.ts 的替身與依 id 隔離的本機草稿。Manager iframe 由 Manager.vue 接收宿主快照，aggregate.ts 核對來源與可回寫差異。Host.writable 只決定是否可編輯草稿，線上儲存另依宿主授權。session 草稿只保存在記憶體。

[安裝、API 契約、限制與兩實例驗證](../../manager-integration/README.md)
