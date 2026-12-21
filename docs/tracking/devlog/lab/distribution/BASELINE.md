# F1-03／F7-01 驗收基準

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../../README.md)。

## 七波合併後的乾淨候選版

2026-12-21，來源提交 `7ac395038a399e430a2bccf440b815e17b794b27`。每組使用獨立的 tar、rock 和 SHA-256 清單。驗收工具執行前均需確認工作樹乾淨。證據位於 `~/workspace/tests/boxer/dist-waves/receipts/runs/<Run ID>/result.json`。

| Gateway | 執行環境 | Run ID | 結果 |
|---|---|---|---|
| OSS 3.9.1 | OrbStack Linux arm64，DB-less | `20261221T091353Z-5f5f9e97` | V03、V12 通過，101/101 |
| Enterprise 3.10.0.0 | OrbStack Linux arm64，DB-less，另用 OSS 3.9.1 安裝 rock | `20261221T091628Z-ae7bdcbc` | V03、V12 通過，101/101 |

OSS 外掛 tar SHA-256 為 `f99b882ba59ff98cc65f027354cdbe34630e016c79e0956db53164934389040a`，all.rock 為 `0a19576275eb80afb3d31d2e089599770eb8c5ebcc73c8829371a05644a70d5f`。平台 worker 封存檔為 `61cc75d7c97a3203af654733c5ba04826506ce07a96eacb273cc55c9dd8b4c5d`。這些摘要僅供內部核對。三組 Helm 3.19.0 lint 與渲染通過，實際叢集另行驗收。

## OSS 3.9.1 合併前驗收

2026-12-21，**V03 PASS，V12 PASS，101/101 通過，退出碼 0**。
外掛 tar／rock 從 HEAD `8aeeb838321b84c666aa8abcb48212a813e9fcf6` 重建。
Go 產生器、Editor 與 QA 使用本 worktree 的未提交變更。
原生 `kong:3.9.1` 內建 LuaRocks 與 unzip，兩種格式均搭配 Linux arm64 worker 0.1.0-dev 驗證。

六個正例與三個錯誤案例均通過。Go 與 Kong 共用相同 HTTP 預期，逐案檢查 JSON
Content-Type、非空 requestId、完整欄位與錯誤碼。上游失敗為 502 `BOXER_UPSTREAM`，
逾時為 504 `BOXER_TIMEOUT`，超額為 500 `BOXER_LIMIT_EXCEEDED`。
前兩項取代生成服務原有的純文字回應，既有服務須重新產生及建置。
`TestGeneratedProxyFollowup` 與 `TestGeneratedCacheLogRecovery` 均通過。

`~/workspace/tests/boxer/dist-waves/receipts/` 下保留 `oss-8aeeb83/` 與
`runs/20261221T090711Z-bfd6de16/`，各有 `KEEP.md`。後者含 `result.json`、
`gogen-regression.log`、`qa-changes.patch`。8 個容器、bind 暫存與測試快取已清理。

## Enterprise 3.10 修正前交叉證據

2026-12-21 在 `dist/receipts` 從 `8aeeb838321b84c666aa8abcb48212a813e9fcf6`
封裝 Boxer 0.6.0，搭配本次未提交的 QA 與 Editor 轉接，完整執行一次。
**V03 PASS，V12 FAIL**。101 項檢查中 99 項通過，2 項失敗，程序退出碼 1。

- 使用 `kong:3.9.1` 的 LuaRocks 離線安裝 rock。tar 與 rock 均在原生
  `kong/kong-gateway:3.10.0.0` 搭配 Linux arm64 worker 0.1.0-dev
  通過預檢、流量、非法 jq 拒絕、解除引用與移除驗證。
- 六個正例與 call-limit 通過四目標比對。超額時 Kong／Go 均回傳
  500 `BOXER_LIMIT_EXCEEDED`，CLI／WASM 均為 `CALL_LIMIT`，只送出首次呼叫。
- upstream-failure 與 timeout 的狀態分別同為 502、504，CLI／WASM 呼叫紀錄一致。
  Kong 回傳 `BOXER_UPSTREAM`、`BOXER_TIMEOUT` 與 requestId，生成的 Go 服務
  仍回傳純文字 `flow failed`。差異位於 `contracts/composition/gogen/runtime.go.tmpl`，
  後續已修正，修正後僅重跑 OSS 矩陣。

工件與證據位於 `~/workspace/tests/boxer/dist-waves/receipts/` 的 `gateway/`
與 `runs/20261221T090405Z-6090d041/`，各有 `KEEP.md`。8 個驗收容器、bind
暫存與 scratch 已清理。以下保留先前版本紀錄。

## 歷史基準

2026-12-21，來源 `03c6026f1e816b21f44a4e3a6ca1390f2545b54c`，QA worktree
`dist/qa`。**V03、V12 均有可重現的不符，判定 FAIL。** 本輪已交付可重跑入口，
供整合候選修正後沿用。

## 環境盤點

| 項目 | 本輪可用範圍 |
|---|---|
| 實體路徑 | `~/workspace/worktrees/boxer/qa`、`~/workspace/tests/boxer/dist-waves/qa`，解析後位於 workspace |
| 主機／原生架構 | macOS 27.3（Darwin 27.3.0）、arm64，生成的 Go 服務實際於此平台啟動 |
| Docker | OrbStack 29.8.2，Unix socket 本機 daemon，Linux aarch64/arm64；可使用同架構 Linux 容器。獨立原生 Linux 節點與 amd64 原生節點待驗 |
| Kong 映像 | OSS `kong:3.9.1`、Enterprise `kong/kong-gateway:3.10.0.0` 已快取。皆使用 DB-less 隔離單節點及合成資料，Enterprise 正式授權範圍待驗 |
| 相依映像 | `boxer-local/kong-oss:3.9.1-0.6.0` 已快取，僅取舊版 libjq／libonig 檔案 |
| Helm／Kubernetes | helm 未安裝、此 worktree 無 Chart；kubectl client 1.33.9。Helm 及實際叢集驗收 BLOCKED |
| 開發工具 | Python 3.13、Go 1.23.12、Node 22.23.1、npm 10.9.8、yq 4.55.1、jq 1.8.2、LuaJIT（主機）、bsdtar、SHA-256、Docker Compose client 均可用 |
| LuaRocks／unzip | 主機缺 LuaRocks；Kong 容器有 `/usr/local/bin/luarocks`。Enterprise 映像缺 `unzip`，需在最終測試映像提供此工具才能執行 rock 離線安裝 |

### 基礎映像摘要

| 映像 | Repo digest |
|---|---|
| Kong OSS 3.9.1 | `sha256:76c14b93e989f7f4418039f7f9789ca32564016211c86ac1a18022f4788e7b9c` |
| Kong Enterprise 3.10.0.0 | `sha256:ad58cd7175a0571b1e7c226f88ade0164e5fd50b12f4da8d373e0acc82547495` |

## 工件基準

| 工件／來源 | SHA-256 |
|---|---|
| 既有 OSS `boxer-0.6.0.tar.gz` | `962e5fad2fe572206007fa2b663742bcc22b034c759bfa75f4af8afb2032939e` |
| F1 新 Enterprise `boxer-0.6.0.tar.gz` | `3f54af87a8ad7d0fe2b54758274e4c0936160d809106f8a1fd36e13ca082d43d` |
| F1 `kong-plugin-boxer-0.6.0-1.all.rock` | `b0135f8061ad869c06fffcade6f635315b423d28850429e7f75506ddab10697e` |
| worker 0.1.0-dev，Linux arm64 執行檔 | `13f7166f69b1d43807c56792f261c8ad2d2e3837887ac3a04e6b0563b4e309fc` |

既有 tar 的外層及內層校驗、解包、12 個 Lua 模組逐檔 SHA-256 均通過，
模組內容與目前來源相符，含 branch／switch／merge。舊工件的 BUILDINFO 未記錄完整提交，
以工件摘要及模組比對識別基準。新 tar／rock 的版號 0.6.0、
rock 版次 1、Kong 3.10.0.0、`build.json` 來源提交一致，兩個封存檔的
12 個 Lua 模組摘要亦相符。

## V03 實際結果

| 檢查 | 既有 OSS tar | F1 Enterprise tar | F1 rock |
|---|---|---|---|
| 工件摘要、Lua 模組 | PASS | PASS | PASS（封存檔比對） |
| 乾淨安裝／原始映像預檢 | BLOCKED，原始映像缺 libjq | PASS，內建 libjq、libseccomp 2.5.5、實際舊 worker JSON probe | BLOCKED，LuaRocks 缺 unzip |
| 補相依後預檢 | PASS，從已快取映像取 libjq、libonig，唯讀掛載至原始 OSS | — | — |
| 實際 Schema／載入來源 | PASS，HTTP 200，handler、schema 在 `/qa-plugin/kong/plugins/boxer/`、版本 0.6.0 | PASS，同樣核對 | NOT_RUN |
| 6 個正例／3 個故障案例及收件 | PASS，9/9 | PASS，9/9 | NOT_RUN |
| 非法 jq 直接套用 | **FAIL**，`POST /config` HTTP 201，預期 400 | **FAIL**，HTTP 201 | NOT_RUN |
| 解除引用、移除、復原 | PASS，原 Route／Service／response-transformer 回 200、保留標頭及單次上游收件，重建後 Boxer Schema 404 | PASS | NOT_RUN |

OSS 補入的 libjq 摘要為
`3fe9da6e432ca0aea352c3dfe1c27c1cd2ac653813921d29a5a37b15a07a6cbc`，
libonig 為 `f30e3f30287be9fa0ecd115787c37a2f766c4352eab51b5db805f3d4b1cba0b4`。
完整實際摘要以 run 的 `result.json` 為準。

Enterprise 既有 LuaRocks 安裝錯誤為 `'unzip -n' program not found`。
該次原始報告將 rock 階段記為 FAIL，工具缺件應歸為 BLOCKED，入口已補上工具判定。
其餘 V03 仍因非法 jq 可啟用而 FAIL。

## V12 實際結果

同一來源及固定測資，CLI、Editor 正式 WASM worker、Kong OSS（補舊版相依）
及生成後啟動的 Go 服務逐案驗證。

| 案例 | 結果與收件 |
|---|---|
| Customer Overview | 四目標 PASS，200、Alice、activePolicies=[P001]，customer／policies 各 1 次 |
| POST /orders/TW | 四目標 PASS，201、total=105，原訂單 POST 1 次、price／tax 各 1 次 |
| Offers vip／business／member／guest | 四目標 PASS，25／15／10／0，每次只命中選定端點 1 次 |
| 上游失敗 | Kong 502 `BOXER_UPSTREAM`、Go 502、CLI/WASM HTTP_STATUS，實機各 1 次；完整錯誤證據 BLOCKED |
| 逾時 | Kong 504 `BOXER_TIMEOUT`、Go 504、CLI/WASM deadline exceeded，實機各 1 次；完整錯誤證據 BLOCKED |
| 呼叫超額 | Kong 500 `BOXER_LIMIT_EXCEEDED`、Go 502、CLI/WASM CALL_LIMIT，實機各 1 次；HTTP 狀態不同，**FAIL** |
| 能力拒絕 | handler onError、額外 GET body、重複路徑參數的 Go／Kong 產生器判定均依能力表通過；CLI 兩目標及 WASM 拒絕非法 jq；Kong 實際啟用拒絕失敗 |

正例的必要 Content-Type、回應本文與收件次數均比對成功。Kong／Go 錯誤回應
及已保存的執行日誌未包含合成機密。Editor 正例的 method／path／count 由完整
TestSuite 驗證，現有 WASM 錯誤 API 缺逐次 trace，Go HTTP 錯誤本文只有
`flow failed`；因此負例的完整跨目標錯誤與呼叫紀錄一致性仍未證明。
本輪 Editor 證據來自實際 WASM engine，瀏覽器 UI 另由 F4 驗收。

## protocol 1 接線

已唯讀校驗 worker 0.1.0-dev arm64 的 SHA256SUMS，複製至 QA 專用 Docker 目錄，
以實際 Kong 3.9.1 啟動後核對執行檔唯讀、可執行及兩個 Nginx env 均生效。

```nginx
env BOXER_AGGREGATE_SERVICES;
env BOXER_JQ_WORKER;
```

`BOXER_JQ_WORKER=/opt/boxer/workers/0.1.0-dev/boxer-jq-worker`。
既有 0.6.0 tar 仍是 legacy worker，protocol 1 Gateway 整合與同版 tar／rock 完整重跑待
Astra 整合候選。最終參數見 [README](../../../../../lab/distribution/README.md#最終整合候選)。

## 證據與收尾

原始證據根目錄 `~/workspace/tests/boxer/dist-waves/qa/runs/`。

| Run ID | 結果與附件 |
|---|---|
| `20261221T084725Z-229528a1` | 既有 OSS tar，V03 FAIL／V12 FAIL，`result.json`、`commands.log`、錯誤日誌與 fixtures |
| `20261221T085240Z-fda48031` | 新 Enterprise tar／rock，僅 V03 FAIL，V12 NOT_RUN |
| `20261221T085536Z-947eee18` | protocol 1 worker 校驗及 Nginx 接線 PASS，Boxer 整合流量待驗 |

12 個本次專用容器均移除，run label 查詢為空。Docker 暫存及 Go 快取已清除；
第一輪 Go module 目錄的唯讀權限經確認後清理，另存 `cleanup-recovery.json`。
各 run 保留 `KEEP.md` 及必要證據，QA 的 docker 目錄與 scratch 殘留皆為空。
本次 Git 變更集中於 `lab/distribution`。
