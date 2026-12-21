# 地端部署與本機驗收

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../README.md)。

首版使用獨立 Boxer 管理服務、PostgreSQL、共用 Kong Lua 外掛。先在隔離網段驗收。正式流量還需要企業授權、組織身分映射、入口政策與容量核定。請先讀[交付紀錄](delivery.md)的限制。

## 1. 快速體驗

準備 Go 1.27、Node.js 22.23、npm、Python 3.9 以上、Docker 與 OpenSSL。測試需本機已有 `kong/kong-gateway:3.10.0.0`、`postgres:16-alpine`。以下指令從儲存庫根目錄執行。

```sh
(cd frontend && npm ci && npm run build)
BOXER_LAB_PORT=19471 BOXER_LAB_WEB="$PWD/frontend/dist" python3 -B lab/managed.py --hold
```

看到 Managed lab ready 後開啟 [Boxer](http://127.0.0.1:19471/)，進入 Demo 工作區的 Overview。選取節點檢視客戶與保單操作，輸入 C001 執行模擬，比對線上版本與草稿。按 Enter 會停止管理服務、再次驗證代理並清除本次實驗容器和資料。資料需保留時，改用下一節的獨立資料庫。

測試使用合成資料與本機 Publisher，任何可存取此開發服務的人都能操作。不得將開發模式暴露在共用網路。需要前端熱更新時可不指定 BOXER_LAB_WEB，另於 frontend 設定相同 BOXER_LAB_PORT 後執行 `npm run dev -- --host 127.0.0.1`。

## 2. 建立候選包

```sh
sh scripts/package.sh
(cd dist && shasum -a 256 -c boxer-*.tar.gz.sha256)
```

預設為本機作業系統及架構。可設定 GOOS、GOARCH 交叉編譯，跨平台產物另需在目標環境驗收。從 Git 提交快照建置，不含本機設定、測試資料庫或環境機密。同一提交與平台的既有檔案不會被覆寫。

| 包內路徑 | 安裝目的 |
| --- | --- |
| bin/boxer | 管理 API、發布工作及選用的靜態網站 |
| web/ | 已建置的 Vue 編輯器 |
| kong/plugins/boxer/ | 共用外掛，所有 Lua 檔須同版安裝 |
| bin/boxer-codegen | 舊 IR 匯出／遷移 CLI，與受管發布分開 |
| REVISION | 來源 Git 版本 |

## 3. 部署順序

1. 依 [Kong 安裝說明](../components/kong/README.md) 裝到所有 Traditional 節點或 Hybrid CP／DP。保留既有 plugins 清單，確認每個節點已載入同版外掛、目標設定與所需環境變數。不要建立全域實例。
2. 先配置對外驗證、授權、限流、網路出口與稽核。預設只向核准的 Gateway 入口派送。管理員須確保發往受管端點的流量已有入口政策，Boxer 不會自動替新路由選擇企業驗證政策。
3. 建立獨立 PostgreSQL 設計庫，先備份，將連線資訊透過秘密管理服務注入。服務啟動時會在交易與 advisory lock 內執行內嵌 migration。資料庫角色需具備建立及更新應用 schema 的權限，不得使用 Kong 資料庫。
4. 在 Boxer 的 workspaces 建立 id 與 name，依平台授權清單設定工作區映射及 [OIDC 登入](../../../../server/auth.md)。透過同源 HTTPS 反向代理提供管理服務，保留原始 Host 與 Origin。Kong Admin API 僅允許管理服務及平台維運來源連線。
5. 解壓後在套件目錄執行下列指令。部署工具需預先注入設定，請勿將密碼或金鑰放在 shell 歷程或計畫內。

```sh
BOXER_WEB_ROOT="$PWD/web" BOXER_ADDR=127.0.0.1:8081 ./bin/boxer
```

6. 先於單一已核准的工作區驗證路由與外掛順序、已授權與未授權請求、節點摘要和回滾。Manager 未提供可驗證的動態入口時，使用 Boxer 首頁的「Kong 路由」。既有外掛可透過 `/?workspaceId=<工作區識別碼>&pluginId=<實例識別碼>` 導入，仍會重新檢查權限與快照。

## 4. 設定界線

| 變數 | 使用端 | 用途 |
| --- | --- | --- |
| BOXER_ADDR、BOXER_WEB_ROOT | Server | 僅監聽 loopback。未設網站根目錄時僅提供 API |
| BOXER_DATABASE_URL | Server | 專屬 PostgreSQL 連線。正式環境使用驗證伺服器身分的 TLS |
| BOXER_KONG_ADMIN、BOXER_KONG_TOKEN | Server | 受信任的 Admin API 根網址及受限技術身分，不傳給瀏覽器 |
| BOXER_KONG_WORKSPACES | Server | 例如 `{"insurance":"insurance-prod"}`。每個 Boxer ID 對應唯一的 Kong Workspace 名稱，未設定時只有 demo 使用預設根網址 |
| BOXER_KONG_PROBES | Server | 逗號分隔的獨立代理節點根網址。只可用允許主動 GET 測試的隔離入口，探測代入 C001。不可把負載平衡器當成完整節點清單 |
| BOXER_GATEWAY_URL | 編譯與執行端 | 受信任的 HTTP(S) 根網址。路徑由核准的操作決定 |
| BOXER_DIRECT_ROOTS | 編譯與執行端 | 逗號分隔的直接連線根網址。預設不開放 |
| BOXER_CREDENTIAL_PROFILES | 編譯與執行端 | 相同名稱、類型、root 與參照。實際秘密只在執行端解析，詳見 [Go 契約](../components/contracts/README.md) 及 [Kong 外掛](../components/kong/README.md) |
| BOXER_DEV | Server | 僅本機隔離環境明示設為 1，正式環境必須關閉 |

企業 RBAC 必須以受控群組同步，Boxer 的 OIDC 映射不會即時讀取個人當下的 Kong RBAC。共享撤權須在提供方真正阻擋舊流量。撤權尚未確認時禁止將 REVOKING 當作完成。不要用正式使用者資料進行主動探測。

## 5. 異常處理

- **草稿衝突**　收到 412 時保留本機內容，重讀草稿並合併，不直接覆蓋。
- **部分生效或證據不足**　對原 deploymentId 執行 reconcile，查核節點入口、摘要、外掛版本和政策。禁止為了刷新畫面再次建立實例。
- **控制平面漂移**　核對原始綁定、部署歷史與外部管理操作，保留原資源。禁止在未確認所有權時自動重送。
- **復原**　先停發布工作，再執行[備份還原與外掛升降版手冊](../lab/RECOVERY.md)。只有路由、實例、版本與資料平面結果一致時才重新開放流量。
- **緊急停用**　先在外層入口阻擋流量，再停用受管端點。設定傳播期間部分節點仍可能回應 200。逐一確認所有節點隔離後才解除應變狀態。恢復時重新驗證原版本、建立新部署，再確認節點結果。見[停用演練](../lab/PILOT.md)。
- **巢狀呼叫**　預設關閉。啟用前依[外掛手冊](../components/kong/README.md)配置 BOXER_NESTING_ENABLED 與 BOXER_NESTING_KEY，確認同工作區目標、簽章與預算限制。先在隔離環境驗證三層成功、第四層拒絕，再評估開放。
