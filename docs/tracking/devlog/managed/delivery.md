# Boxer 地端整合交付紀錄

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../README.md)。

2026-12-13 · **可在隔離環境試用，正式上線尚未放行。** 依[部署指引](deployment.md)啟動。需求與放行條件見[分批計畫](implementation-plan.md)及[完整驗收表](validation.md)。

## 整合版本

| 波次 | 合併提交 | 已交付 | 驗證範圍 |
| --- | --- | --- | --- |
| D0 | 26c3927 | 需求、架構、ADR、分工與驗收 | Q1–28 設計基線 |
| D1 | 3713917 | 跨語言計畫、Route 外掛、實驗環境 | 未知版本、竄改、預設工作區雙節點與重連 |
| D2 | 3c74f3a | PostgreSQL、受管編輯器、部署工作與聚合 | 客戶與保單、冪等、回滾、離線服務 |
| D3 | 8015eef、057471e | 操作目錄、OpenAPI JSON 匯入、路由導入、OIDC | 測試 IdP、授權案例、Hybrid 發布 |
| D4 | d2f83f7 | 結構化控制流程、模擬、固定版本引用、舊格式遷移 | 串行、平行、條件、集合逐項比對 |
| D5 | f989ddf | OAuth2、mTLS、部署觀測、復原與打包 | 本機 TLS、兩拓撲資料庫還原、漂移、同版重啟 |
| D6 | 38e74a4 | 巢狀聚合預算、營運畫面、隔離試行 | 已知依賴圖、簽章與深度限制、Traditional 停用與恢復 |

候選包 `dist/boxer-38e74a4d9d87-darwin-arm64.tar.gz` 由程式提交建置，另附同名 .sha256。SHA-256 為 `3b700aaf058cca842dd15d3b802dfb70f3a3359ce9db957fcc881999c31c6df6`。其他平台依部署指引重建。套件只保留在本機。

## 如何重現

使用 Kong Gateway 3.10.0.0、PostgreSQL 16、預設工作區、合成客戶資料。先依部署指引安裝工具與 frontend 相依套件。

```sh
(cd contracts && go test -race ./...)
(cd codegen && go test ./...)
python3 -B lab/server-tests.py
(cd frontend && node --experimental-strip-types --test tests/simulation.test.mjs && npm audit --audit-level=high)
sh kong/tests/smoke.sh && sh kong/tests/auth.sh && sh kong/tests/nesting.sh
python3 -B lab/managed.py --programs --benchmark
python3 -B lab/managed.py --hybrid --programs
```

- 驗收解壓版時可指定 BOXER_LAB_BINARY 及 BOXER_LAB_WEB 指向套件內 bin/boxer 和 web。Kong 使用同提交的原始外掛。兩拓撲皆以不同節點網址核對回應和計畫摘要。回滾建立第三版，遇到 PARTIAL 對原部署重新查證。最後停止 Boxer，Hybrid 同時停 CP，確認兩個節點仍能提供已發布的回應。
- 跨引擎比較使用 lab/conformance.py。編輯器以模擬資料執行，Go 直連模擬上游，Lua 經實際 Gateway。比較四組指定回應，不外推到全部例外路徑。舊 codegen 的 go test 僅能證明沒有測試檔的套件可編譯。
- [復原](../lab/RECOVERY.md)和[隔離試行](../lab/PILOT.md)各自使用可銷毀的環境。停用生效前部分節點仍曾回 200，緊急隔離必須先封鎖入口。

## 正式放行前的責任與缺口

1. **平台與身分團隊**　實驗環境未安裝 Enterprise 授權，新增 Workspace 回 403。須用兩個真實工作區驗證 RBAC、企業 IdP、Manager 導入與跨區撤權。現行採獨立編輯器與 URL 導入，未驗證 Manager 原生按鈕。群組映射不即時查詢 Kong RBAC。共享撤權時由提供方阻擋舊流量，REVOKING 仍表示進行中。
2. **編輯器與契約團隊**　目前以核准的 GET 與單一 id 路徑參數為主。依[計畫契約](program-contract.md)使用結構化分支、fork/all、受限運算與迭代。完整 JSONata、race、allSettled、任意 DAG、完整舊版匯出等價性均未放行。測試案例使用模擬資料。摘要依[實作契約](../components/contracts/README.md)計算 config.plan 的原始 UTF-8 位元組，未使用 RFC 8785。
3. **平台與維運團隊**　秘密由執行端解析，待驗企業 Vault、輪替、異版升降級及 Hybrid 停用。巢狀呼叫預設關閉，已驗證 Go 與 Lua 個別限制及真實 Kong 三層呼叫。仍需在目標網段驗證混合引擎、入口政策及多節點的端到端預算。
4. **QA 與平台負責人**　完成 O02 長時間負載、超載對其他路由的影響、容量核定及授權工作區試行後再擴大。實驗數值不得當作正式 SLA。

## 候選包實測

Chromium、WebKit 均通過新建表單、鍵盤操作、C001 模擬回應 HTTP 200 含 P01、發布預覽。同列表單控制項皆為 38 px。重現時在已安裝 Playwright 和兩個瀏覽器的 Node 環境，對保持執行中的本機實驗服務跑 `BOXER_EDITOR_PORT=19471 node lab/editor.cjs`。前端另有 8 項模擬測試通過，npm audit 於驗收時未報告漏洞。

Traditional 節點 A 每組 60 次請求、並行 4，合計 300 次，錯誤 0，模擬上游共收到 960 次。延遲單位為毫秒。

| 路徑 | 上游次數 | p50 | p95 | p99 |
| --- | ---: | ---: | ---: | ---: |
| 一般代理 | 60 | 1.67 | 4.25 | 5.21 |
| 單次呼叫 | 60 | 1.56 | 2.55 | 3.18 |
| 客戶與保單 | 120 | 2.23 | 3.14 | 3.39 |
| 平行十次 | 600 | 2.95 | 4.51 | 6.19 |
| 慢速上游兩次 | 120 | 81.93 | 91.49 | 92.53 |

測後快照 A 為 176.2 MiB、B 為 161.2 MiB。此數值沒有涵蓋尖峰。單輪樣本小，受暖機與排程影響，無法據此推論單次聚合優於一般代理。
