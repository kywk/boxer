# 獨立發行 QA（F1-03／F7-01）

依 [V03、V12 驗收矩陣](../../docs/composition/distribution/validation.md) 與
[安裝契約](../../docs/composition/distribution/packaging.md) 執行。
本輪環境、工件、判定及限制見 [BASELINE.md](BASELINE.md)。

## 重跑入口

從要驗證的 Boxer worktree 執行 `python3 -B lab/distribution/verify.py`。
需要 Python 3.11+、Docker、本機快取的 Kong 映像、Go、Node 22.18+、yq、tar 和 SHA-256 工具。
雙格式安裝時 Kong 映像另須提供 LuaRocks 與 `unzip`。使用實際發行的
`tar.gz`、`.rock` 與各自的 `.sha256`，選擇工件 `KONG_VERSION` 對應的映像。

| 參數 | 用途 |
|---|---|
| `--tar` | 必填，已產出的 Boxer tar 與同名 checksum sidecar |
| `--rock` | 同來源、外掛版本及 Kong 目標的 binary rock 與 checksum sidecar。LuaRocks 安裝於獨立 tree，核對 rock 自身的 doc 清單、模組及安裝版本 |
| `--image`／`--context` | 本機快取的 Kong 映像及 Unix socket Docker context |
| `--worker-dir` | 已解包、含 `SHA256SUMS`、`dependencies.txt` 和執行檔的 protocol 1 worker 版本目錄。依 daemon 架構選擇工件 |
| `--native-libs-from` | 舊版 tar 曾缺 libjq 時，可從指定的本機映像取出必要相依，於原始 Kong 唯讀掛載。與 `--worker-dir` 互斥 |
| `--modules-from` | 離線 Go module proxy 檔案來源（例如既有 `cache/download`）。只複製鎖定版本的檔案到本次 QA 快取 |
| `--v03-only` | 單跑套件、實際 Kong 與解除引用／移除驗收。省略時一併執行 V12 |

### 最終整合候選

將下列三個變數指定為整合後的同版 tar、rock 及含 LuaRocks／unzip 的相容 Kong 映像。
worker 使用已產出的 arm64 版本目錄。確認合併後 worktree 與工件來源一致。

```sh
python3 -B lab/distribution/verify.py \
  --tar "$candidate_tar" \
  --rock "$candidate_rock" \
  --image "$candidate_kong_image" \
  --context orbstack \
  --worker-dir "$HOME/workspace/tests/boxer/dist-waves/worker/docker/run.WnTIZk/boxer-jq-worker-0.1.0-dev-linux-arm64" \
  --modules-from "$HOME/workspace/tests/boxer/flow-go/go/pkg/mod/cache/download"
```

protocol 1 的 worker 以執行身分不可寫入的 bind 掛載，執行檔為
`/opt/boxer/workers/0.1.0-dev/boxer-jq-worker`。Gateway 需支援
`BOXER_JQ_WORKER`，Nginx 主程序保留兩個環境變數。
`KONG_NGINX_MAIN_ENV='BOXER_AGGREGATE_SERVICES; env BOXER_JQ_WORKER'` 已完成
實際 Kong worker 讀取驗證。指定 protocol 1 工件時，預檢失敗會阻擋流量。

### 本輪既有 tar 基準

```sh
python3 -B lab/distribution/verify.py \
  --tar "$HOME/workspace/tests/boxer/kong-editor/docker/plugin-check.UbftmB/boxer-0.6.0.tar.gz" \
  --context orbstack --image kong:3.9.1 \
  --native-libs-from boxer-local/kong-oss:3.9.1-0.6.0 \
  --modules-from "$HOME/workspace/tests/boxer/flow-go/go/pkg/mod/cache/download"
```

同版 Enterprise tar／rock 的 V03 可單獨重跑。先補齊該測試映像的 `unzip` 工具。

```sh
python3 -B lab/distribution/verify.py --v03-only \
  --tar "$HOME/workspace/tests/boxer/dist-waves/package/out/boxer-0.6.0.tar.gz" \
  --rock "$HOME/workspace/tests/boxer/dist-waves/package/out/kong-plugin-boxer-0.6.0-1.all.rock" \
  --context orbstack --image kong/kong-gateway:3.10.0.0 \
  --modules-from "$HOME/workspace/tests/boxer/flow-go/go/pkg/mod/cache/download"
```

## 共用測資與證據

[固定案例](cases.json) 以既有 [C001](../../docs/composition/examples/composition.yaml)、
[訂單](order.yaml)（沿用 B3 來源並明列 Content-Type）、[Offers](offers.yaml)、
[上游失敗／逾時](fault.yaml) 與[超額](budget.yaml) 為來源。相同案例產生 TestSuite
及隔離上游的回覆，僅針對實機替換服務 URL。預期值固定於案例文件。
本入口的固定集合適用含 branch／switch 能力的候選，較早版本需另驗 Offers 生成階段拒絕。

- Kong 與生成後啟動的 Go HTTP 服務保存每次合成上游收件紀錄，包含
  `caseId`、`node`、`service`、`method`、`path`、`attempt`、選用的合成本文與
  `credentialsForwarded`。逐案清空計數並比對集合及次數。
- CLI 正例比對實際模擬結果、trace 和完整 TestSuite 斷言。Editor 以 Node worker
  載入同源實際 WASM 和正式 Editor engine client，正例亦執行完整 TestSuite。
  WASM 目前的錯誤 API 缺逐次呼叫紀錄，依證據標記 BLOCKED。
- Kong 從乾淨基礎映像讀 Schema，透過實際 Nginx worker 核對 handler／schema
  載入路徑；檢查原路由的 bundled 外掛與上游收件，解除 Boxer 引用、移除版本目錄，
  再以乾淨節點驗相同原路由。非法 jq 直接送 Admin API 並驗拒絕結果。
- 目標能力負例取自 [既有能力表](../../docs/composition/stabilization/capabilities.md)，
  分別核對 flow onError、GET Call inputs.body、重複路徑參數及非法 jq 的產生結果。

所有本次產物在 `~/workspace/tests/boxer/dist-waves/qa/runs/<runId>`，Docker
bind 來源在 `~/workspace/tests/boxer/dist-waves/qa/docker/<runId>`。
容器由不可變映像 ID 建立，host 路徑先解析、再核對實際 Mounts；使用 network none、
唯讀 rootfs、容器內 loopback Admin／Proxy，並以 run label 核對清理。
Go build、暫存、module cache、報告皆在本次 QA 目錄。原始工件與離線 module 來源唯讀。

`result.json` 保存來源 SHA、工件摘要、工具與映像、預期／實際結果、收件、階段判定及
清理紀錄。非完整通過回傳非零；`--v03-only` 將 V12 記為 NOT_RUN。
保留的證據目錄含 `KEEP.md`，可重建的測試暫存於執行後清理。
