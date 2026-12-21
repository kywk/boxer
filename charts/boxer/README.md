# Boxer Helm Chart（F6-01）

此 Chart 安裝 Boxer Gateway，沿用 [獨立發行契約](../../docs/composition/distribution/packaging.md)。預設為兩個節點，僅建立代理流量的 ClusterIP Service。每個節點通過套件校驗及 Gateway 預檢後，才啟動 Kong，並以 `/status/ready` 決定是否加入 Service。

## 安裝方式

| `installation.mode` | Gateway 映像 | 套件來源 |
| --- | --- | --- |
| `prebuilt` | F3 驗證過的整合映像 | 映像內的版本目錄 |
| `init` | 相容的既有 Kong 基底 | F3 整合映像或具有相同契約的離線套件映像 |

兩種方式均須指定相容矩陣中的外掛、worker 版本及原生平台。`values.yaml` 的 `boxer-local/kong:3.9.1-0.6.0-0.1.0-dev` 是本機候選映像的參考名稱，部署時請換成實際取得的映像。正式部署使用發行清單核准的 `registry/repository@sha256:...` 參照。只有 `imagePullPolicy: Never` 的本機候選允許固定 tag。離線環境事先在所有目標節點載入映像。

### 映像與套件契約

- 預建及套件來源映像以 `KONG_LUA_PACKAGE_PATH` 的第一個 `/?.lua` 項目提供 Boxer 套件根目錄，並保留尾端的 `;;`。套件須包含 `COMPONENT`、`VERSION`、`KONG_VERSION`、`SHA256SUMS`、Lua 模組及支援協定 1 的 `check-kong.sh` 與 `kong/plugins/boxer/check-config.lua`。
- `BOXER_JQ_WORKER` 指向 `/opt/boxer/workers/<workerVersion>/boxer-jq-worker`。同目錄保留 F2 套件完整內容及 `SHA256SUMS`。例如 `0.1.0-dev` 使用 `/opt/boxer/workers/0.1.0-dev/boxer-jq-worker`。
- 預建模式直接讀取上述兩個映像環境變數。init 模式從來源映像複製已解包的套件，重新比對完整檔案清單及 SHA-256，分別放在 `emptyDir` 的 `plugins/<pluginVersion>` 及 `workers/<workerVersion>`。Gateway 在 `/opt/boxer` 下以各版本的子目錄唯讀掛載，目錄結構與 `kong/distribution` 一致。掛載必須允許 worker 執行，缺件、摘要不符或版本不合時停止初始化。
- Gateway 使用固定非 root 身分及唯讀容器根檔案系統，Kong prefix 與暫存另有可寫空間。`kong.uid`、`kong.gid` 須符合所選映像。基底需提供 `/docker-entrypoint.sh kong docker-start`、Shell、`sha256sum` 與套件預檢所需的 Kong/OpenResty 工具，以及可執行隔離 worker 的 Linux 環境。
- 啟動時以 Gateway 身分執行套件的 `check-kong.sh`，檢查實際 Kong 版本、Lua 載入來源、原生相依及協定 1 的 jq 執行。`BOXER_JQ_WORKER` 缺席或錯誤仍會阻止啟動。預檢成功才開啟 Kong 監聽埠，readiness 再檢查有效設定與節點狀態。部署期間以 `maxUnavailable: 0`、`maxSurge: 1` 逐節點更新。

Chart 僅啟用 `bundled,boxer` 及映像或 `kong.additionalPlugins` 已指定的其他外掛。`kong.additionalLuaPaths` 加入原有搜尋路徑，`kong.additionalNginxEnv` 保留其他 Nginx 環境變數名稱。Nginx 主程序必定保留 `BOXER_AGGREGATE_SERVICES` 與 `BOXER_JQ_WORKER`。服務來源與機密可透過 `kong.env` 的 `valueFrom` 傳入。請核對原有外掛清單、服務白名單及其他環境變數，排除同名 Boxer 模組遮蔽。

## 設定來源

| `config.mode` | 設定所有者及必要輸入 |
| --- | --- |
| `db-less` | 站台部署管線提供 `config.inline` 的完整宣告式設定，或 `config.existingConfigMap`、`config.existingSecret` 之一，使用 `config.key` 選定檔案 |
| `external` | 唯一授權管理端提供 Traditional 的外部 PostgreSQL，或 Hybrid 的外部控制平面 |

兩種安裝模式在套件預檢後使用與離線映像相同的啟動腳本。DB-less 先檢查 JSON 與重複鍵，含 Boxer 時以 Gateway 身分執行套件的 `check-config.lua`，使用相同的 `BOXER_AGGREGATE_SERVICES` 與 worker 編譯 jq。失敗即退出。無 Boxer 時略過外掛檢查，仍由 Kong 載入同一份唯讀檔案並驗證站台。外部資料庫與 Hybrid DP 不執行此檔案檢查。

DB-less 設為 `KONG_DATABASE=off`，掛載完整站台 JSON 至 `/boxer-site/kong.json`。外部來源的 `config.key` 預設仍為 `kong.yaml`，其內容也須為 JSON。既有 YAML 請先在發布端轉換。內嵌設定使用包含內容摘要的 immutable ConfigMap，設定變更會更新 Pod。外部 ConfigMap/Secret 亦應採不可變、版本化名稱。預設提供無 Boxer 的空站台，實際接流量前須提供已驗證且可就緒的完整站台設定。機密使用既有 Secret 與核准的發布方式。

外部模式以 [external.yaml](examples/external.yaml) 示範 Traditional 連線參數與既有 Secret。使用 `config.externalRole=data_plane` 可接既有 Hybrid 控制平面，此時 `KONG_DATABASE=off`。另由平台在 `kong.env` 提供 `KONG_CLUSTER_CONTROL_PLANE`、遙測端點及叢集憑證設定，透過 `kong.extraVolumes`、`kong.extraVolumeMounts` 唯讀掛載 TLS 憑證。Chart 只部署 Gateway，資料庫遷移、控制平面、管理端權限與發布紀錄由既有平台負責。

代理 Service 預設使用 8000。Admin API 預設 loopback（Hybrid Data Plane 關閉），Admin GUI 關閉，狀態埠供 kubelet 探測。若 Traditional 的授權寫入者需要遠端 Admin API，平台須透過 `kong.adminListen` 及既有私有存取、認證、網路政策提供受保護的管理路徑。

## 本機產出與離線映像清單

在儲存庫根目錄以 Helm 3 執行下列指令即可檢查預建 DB-less 及 init 外部設定兩組範例，不需連線 Kubernetes API。

```sh
helm lint charts/boxer
helm template boxer charts/boxer
helm lint charts/boxer -f charts/boxer/examples/init.yaml -f charts/boxer/examples/external.yaml
helm template boxer charts/boxer -f charts/boxer/examples/init.yaml -f charts/boxer/examples/external.yaml
```

兩個 values 範例可獨立套用。請先準備核准的實際部署 values，再由渲染結果列出所有節點需預載的完整映像參照。

```sh
helm template boxer charts/boxer -f approved-values.yaml \
  | awk '$1 == "image:" { gsub(/"/, "", $2); print $2 }' | sort -u
```

預建模式清單包含 `image.reference`，init 模式另包含 `installation.bundleImage.reference`。兩者均無執行期套件下載與額外工具映像。離線移轉時依發行清單比對各平台映像摘要、外掛與 worker 版本、套件摘要及驗證材料。

## 升版與回復

以[回復操作稿](RECOVERY.md)執行逐節點預檢、混版與流量演練。先保留相容設定完成程式 rollout，再由唯一授權的設定寫入者發布新能力。只有所有必要節點的版本、設定及流量都查證通過，才符合 [V11](../../docs/composition/distribution/validation.md) 的放行條件。
