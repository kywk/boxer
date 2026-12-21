# 獨立發行交付與風險追蹤

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../README.md)。

[規格](../../../requirements/scope.md) · [計畫](implementation-plan.md) · [派工](tasks.md) · [驗收](../../../requirements/validation.md)

## 2026-12-21 本機整合交付

**內部試用，未公開發布。** 本次驗收以 Kong OSS 3.9.1、Linux arm64、DB-less、隔離 worker 0.1.0-dev 為核心。外掛沿用 0.6.0，必須同時核對來源提交及工件摘要。不同批次證據保留原始來源，不能合併推論為正式支援清單。

| 批次 | 本次交付 | 驗收範圍與保留條件 |
|---|---|---|
| F0 | [ADR 0023](../../../architecture/adr/0023-independent-kong-distribution.md)、[架構](../../../architecture/overview.md)、[工作卡](tasks.md) | 需求、部署及復原責任已記錄 |
| F1 | [封裝、預檢、安裝、移除](packaging.md) | tar 與 all.rock 同源。實機檢查 Schema、流量、解除引用及移除。原始映像需另掛載 worker |
| F2 | [Linux worker](../../../../worker/README.md) 與 [Gateway](../../../../kong/plugins/boxer/README.md) | arm64 自檢、28 個協定案例及資源限制通過。並行與回收另有模擬測試。amd64 僅模擬建置，原生驗收未通過前不列支援 |
| F3 | [離線映像與 OCI 組裝](../../../../kong/distribution/README.md) | arm64 映像已核對 Schema、Customer Overview 和呼叫數。多架構索引腳本已有檢查，未完成雙平台實際交付 |
| F4 | [Editor](../components/frontend/b1/README.md)、CLI、[受管 API](../../../../server/testing.md) | PostgreSQL 整合測試及 B1 21/21 通過。受管寫入使用模擬平台，正式啟用需要平台原子更新及逐節點證據 |
| F5 | [Manager 受管入口](../components/frontend/manager-integration/README.md) | 新分頁、實例隔離、未知 build 拒絕及模擬安裝通過。真實 Manager 與身分端到端驗收仍待執行 |
| F6 | [Chart、預建與 init 模式](../../../../charts/boxer/README.md) | Helm 3.19.0 lint、三組渲染、隔離容器 init 與 readiness 已測。未驗雙節點 Kubernetes、外部資料庫及 Hybrid 回復 |
| F7 | [四目標完整案例](../lab/distribution/BASELINE.md) | OSS 3.9.1 及 Enterprise 3.10.0.0 的 arm64 DB-less V03、V12 各通過 101/101。其他版本、拓撲、容量預算及告警演練不在通過範圍 |
| F8 | [離線清單與簽章工具](../../../../scripts/distribution/README.md) | 一次性測試金鑰驗簽及 12 項拒絕案例通過。正式信任根、SBOM、來源證明、授權審查與上架尚未完成 |

### 合併與驗收紀錄

F 編號代表功能範圍。下表依實際平行開發後的合併順序排列。工作樹建立前先保存流程控制 `4ea04ea` 與設計 `03c6026`。

| 波次 | 整合提交 | 驗收重點 |
|---|---|---|
| 1 | `8ccef10` | tar、rock 模組逐檔一致，離線 Editor 與 CLI 一致，條件草稿與授權 |
| 2 | `acef79e` | 原始 OSS 映像掛載 worker，兩格式均通過預檢、Schema 與 C001 |
| 3 | `5026227` | 管理端作業與持久查證。跨入口返回及查證權限落差移入下一波修正 |
| 4 | `fce33b1` | 發行腳本與受管入口，Contracts、Server、PostgreSQL、B1、WASM 和 Manager 模擬驗收 |
| 5 | `8aeeb83` | 拒絕非法 jq、對齊 call-limit，後續驗收發現 Go 上游錯誤及逾時仍為純文字 |
| 6 | `0eaa344` | 映像與 Helm 整合，補強 DB-less 冷啟動的需求移至下一波 |
| 7 | `7ac3950` | 統一 JSON 錯誤與呼叫紀錄，串接部署前站台檢查 |

### 升級注意事項

- 整合映像及 Chart 的 DB-less 入口先檢查完整站台 JSON，再載入同一檔案。既有 YAML 須先轉檔。arm64 實測非法 jq 在啟動前退出、合法路由回 200、原映像回切空站台後回 404。此結果僅涵蓋設定回切，尚未做舊版映像回切。

- 重新產生與建置 Go 服務後，上游錯誤、逾時與呼叫超額依序為 502、504、500，本文改讀 JSON 的 code 與 requestId。舊客戶端若比對純文字，先調整解析再升級。
- 已有流程控制的站台要先保留相容設定。回切時先恢復舊版可讀的設定，再換回舊套件與 worker。不要直接覆寫既有版本目錄。
- 管理端使用新工作區資料表及受管綁定，上線前應在隔離資料庫核對遷移。原生 Kong 缺少受管發布所需的原子介面時只開放授權範圍內的預覽、草稿與匯出。不得回退到 demo PATCH。

## 正式放行前待辦

| 風險與待決項 | 主責與決策時點 | 尚未解決時的處置 |
|---|---|---|
| 舊版號無法辨別工作樹，候選版號尚未定案 | 發行工程，F1 建置前 | 以完整提交及內容摘要識別內部結果，禁止上架 |
| jq、libc 與隔離機制相容性 | Runtime，F2 選定相依前 | 保留重現資料，封鎖該組合，不放寬隔離 |
| 基底可否重新散布、授權與聲明缺件 | 發行負責人，F3 選基底及 F8 放行前 | 只提供通過審查的工件，自建範本亦須獨立審查 |
| Kong 目標缺少可證明的排他寫入或節點查證 | 管理服務，F4 啟用寫入前 | 唯讀、預覽與匯出，交由既有部署管線處理 |
| GUI 更新造成宿主失效 | Manager 整合，F5 每次更新前 | 保留獨立入口，移除該 build 的支援聲明 |
| 缺少原生硬體、合法測試環境或容量預算 | 平台與 QA，F7 執行前 | 記為 BLOCKED，縮小支援範圍並列補測需求 |
| 簽署身分、信任根、撤銷與公開渠道未定 | 發行負責人，F8 簽署前 | 僅保留內部草案，不提供正式安裝指引 |

後續每批補上日期、工作卡、完整提交、套件與報告摘要、驗收結果、回復位置、已知限制及下一位主責。不得以本機展示畫面代替逐節點結果。
