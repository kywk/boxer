# Boxer 安裝、發行與復原契約

[系統規格](spec-design.md) · [分批計畫](implementation-plan.md) · [既有打包流程](../deployment.md) · [授權盤點](../licenses.md)

使用既有 Kong 時，先查相容矩陣，再安裝外掛與相符的本機執行元件。平台允許掛載檔案、啟動受限子程序且通過預檢時，可沿用原映像。需不可變映像的團隊可選預建映像，或以同一批套件製作企業衍生映像。這三條路都不要求從原始碼重新編譯 Kong。

## Kong OSS 3.9.1 試用

從乾淨的 Git 工作樹執行，需 Python 3.9+。以下只打包及校驗，不修改現有 Kong。每次使用新目錄，因為目前不同提交的外掛版本仍同為 0.6.0。請以完整提交、build.json 與 SHA-256 辨識工件。

```sh
set -eu
base="$HOME/workspace/tests/boxer/release"
mkdir -p "$base"
test "$(cd "$base" && pwd -P)" = "$base"
out=$(mktemp -d "$base/run.XXXXXX")
export TMPDIR="$out"
release=scripts/composition/release.sh
KONG_EXPECTED_VERSION=3.9.1 sh "$release" package boxer "$out"
sh "$release" verify "$out/boxer-0.6.0.tar.gz"
sh "$release" verify "$out/kong-plugin-boxer-0.6.0-1.all.rock"
sh "$release" install "$out/boxer-0.6.0.tar.gz" "$out/installed"
printf '%s\n' "$out"
```

1. 依 [worker 建置與自檢](../../../worker/README.md) 取得目標架構的版本目錄。將其唯讀掛載至 `/opt/boxer/workers/0.1.0-dev`。tar 路徑將 `installed/boxer-0.6.0` 唯讀掛載至 `/opt/boxer/plugins/0.6.0`。使用 rock 可透過下方 deploy 命令安裝，或採用 [LuaRocks 驗收流程](../../../lab/distribution/README.md) 的隔離安裝樹。不要同時載入兩套模組。
2. 在保留其他設定下，將 `/opt/boxer/plugins/0.6.0/?.lua` 放在 Lua 路徑前方，保留預設搜尋路徑 `;;`。保留 bundled 與既有外掛並加入 boxer。依[外掛設定](../../../kong/plugins/boxer/README.md)傳入 worker 絕對路徑與服務白名單。以非 root 的 Gateway 身分執行 `sh /opt/boxer/plugins/0.6.0/check-kong.sh`，確認顯示 protocol 1。
3. 直接部署 DB-less 站台時，依外掛文件先驗證實際要載入的 JSON。將文件範例的 `-I /opt` 與指令檔根目錄換成上述外掛版本目錄。再用[實機驗收工具](../../../lab/distribution/README.md)確認流量、移除與四目標行為。測試用站台不可覆蓋現役設定。
4. 使用不可變映像時，改依[離線組裝](../../../kong/distribution/README.md)或 [Helm](../../../charts/boxer/README.md) 部署。發行前另經[離線收件檢查](../../../scripts/distribution/README.md)。本機校驗檔只用於偵測損壞，正式安裝須從受信任清單取得摘要。

可寫入版本目錄的 Linux 節點若具備 Python、Kong 與相符 worker，可使用 `sh scripts/composition/release.sh deploy ARCHIVE PARENT VERSION SOURCE_COMMIT SHA256`。成功後依 JSON 結果設定節點並將目錄改為唯讀。此命令會預檢並拒絕覆寫不同內容。移除前須解除全部引用並保護路由，再以相同參數改用 `remove` 並附上 `--confirmed-unused`。單純 install 解包不代表預檢通過。

## 開工時的觀察與缺口

下表是開工依據，正式支援清單須用同一候選版重新產生。版本 `0.7.0` 是提議值，尚未發布。既有 `0.6.0` 曾對應多個工作樹，不能只比對版號。

| 本機組合 | 已觀察結果 | 不能推論的範圍 |
|---|---|---|
| Linux arm64、原始 `kong:3.9.1`、掛載 Boxer tar 安裝目錄 | 封裝、校驗與解包成功。預檢缺 `/usr/local/kong/lib/libjq.so.1` | 單裝 Lua 套件仍無法交付完整 jq 能力 |
| 同版衍生映像、現行 LuaJIT worker | 本機 libjq 1.7.1 在隔離條件下編譯中斷。改用 1.6 並補 libonig 後預檢通過 | 未證明其他發行版的 1.7.1 都有問題，亦未證明 1.6 適合公開散布 |
| [OSS 驗收環境](../../../lab/oss/README.md)、PostgreSQL | 流程分支、代理與受限回寫曾在本機運作 | 此映像包含整合程式，不能當成獨立套件通過的證據 |
| [舊版 3.10.0.0 紀錄](../deployment.md)、Linux arm64、DB-less | 舊建置有單節點及回環流量驗證 | 未重驗本次來源、正式授權環境與 Hybrid |

現有 [release.sh](../../../scripts/composition/release.sh) 能封裝外掛、CLI 和 UI。其外掛範本預設以 `kong/kong-gateway` 為基底，`KONG_EXPECTED_VERSION` 僅改版號。切換 OSS 時須另外指定基底並處理原生相依，參考 [Dockerfile.oss](../../../kong/Dockerfile.oss)。下列 F1–F8 內容為目標契約，實作範圍及尚未通過的組合見[交付紀錄](delivery.md)。

## 安裝單位

| 批次 | 交付物 | 安裝責任 |
|---|---|---|
| F1 | `boxer-<version>.tar.gz`、`kong-plugin-boxer` 的 rockspec 與 rock | 從同一來源產生兩種格式，模組名稱均為 `kong.plugins.boxer`。擇一安裝至獨立版本目錄。保留現有 worker.lua 與檢查程式供過渡環境使用 |
| F2 | `boxer-jq-worker-<version>-linux-<arch>.tar.gz` | 分別交付 amd64、arm64。包含執行檔、相依清單、必要私有函式庫、聲明與自我檢查。與外掛分開版本化並鎖定相容組合 |
| F3 | 含外掛與 worker 的 Kong OCI 映像、多架構索引、企業 Dockerfile 範本 | 由同一套已驗證成品組裝。記錄基底及各平台映像摘要。提供最小啟動範例，不預載示範帳密、公開 Admin API 或測試路由 |
| F4–F5 | 獨立 Editor、Management API、選配 Manager 整合包 | 與 Gateway 分開升級。Adapter 另列適用的 Manager build 與介面版本，未匹配時保留獨立 Editor |
| F6 | Helm Chart、範例值與離線映像清單 | 可選預建映像或以初始化容器佈署校驗後的版本目錄。掛載需允許執行 worker，正式容器僅能讀取 |
| F7–F8 | 相容紀錄、發行清單、簽章、安裝與復原證據 | 僅列出通過測試及散布審查的組合。CLI 依 OS 與架構獨立封裝，不要求安裝到 Kong 節點 |

`boxer-jq` 是另一個 HTTP 本文轉換外掛，保持獨立版本與安裝流程。安裝 `boxer` 不連帶啟用它。F2 的 worker 不自動承接該外掛的 raw、join 等旗標。

## F2 本機 worker 協定 1

1. **選擇**。由維運人員在 Gateway 節點設定 `BOXER_JQ_WORKER`，值為容器內或主機上的絕對執行檔路徑，透過 Nginx 主程序環境指令保留。保留原有 `BOXER_AGGREGATE_SERVICES`。校驗解析後路徑位於核准的唯讀版本目錄，執行身分不可覆寫程式或相依套件。不得從流程、請求或租戶設定指定命令。未設定時僅允許矩陣明列的舊版模式，設定後失敗禁止自動降級。
2. **平台**。worker 與 Gateway 在同一執行環境，每次 jq 呼叫以 `ngx.pipe` 啟動獨立程序。首選與 worker 一同交付經核准的相依庫，固定私有搜尋路徑，禁止覆蓋 Kong 的共享庫。清單明列 CPU、libc 及最低需求。不能在目標 Linux 上滿足相依或隔離要求的組合不放行。
3. **呼叫**。以 argv 傳入 `--protocol 1 --mode <check|single|first|array> --program-bytes <N>`。stdin 是 N 個 UTF-8 程式位元組，緊接一個 JSON 值並以 EOF 結束。check 僅有程式，完成編譯即退出。拒絕長度不符、未知旗標與額外資料。程序不經 shell，參數、日誌與環境不得含程式或本文。
4. **回傳**。stdout 每筆為一行精簡 JSON，行尾 LF。single 恰一筆，first 取第一筆並提前結束，兩者零筆均失敗。array 可零至 64 筆，由宿主組陣列。check 成功無輸出。只有退出碼 0 且格式完全正確才採用；退出碼 2 表示編譯錯誤、3 輸入錯誤、4 求值失敗、5 超額，其他退出或訊號視為執行環境失敗。錯誤只記類別與請求識別碼，已產生的部分結果全部丟棄。
5. **隔離與預算**。延續 [jq_single.lua](../../../kong/plugins/boxer/jq_single.lua) 的語法限制與 [worker.lua](../../../kong/plugins/boxer/worker.lua) 的系統呼叫限制。保留 LANG=C，清除其他繼承環境。載入必要相依及讀入有限輸入後，在編譯前啟用 seccomp。限制位址空間 128 MiB、CPU 1 秒、牆鐘 1 秒、core 0，程式上限 4096 bytes，JSON 輸入與輸出各 256 KiB，最終陣列亦驗大小。每個 Nginx worker 同時最多四個子程序。宿主採較短的流程剩餘期限，逾時終止並回收程序及名額。
6. **一致性**。CLI 與 Editor 的離線結果須比對指定 worker。管理端回寫使用相同摘要與隔離條件執行 check。禁止以編譯成功取代真實請求驗收。F1 的舊 worker 參數格式維持原樣，F2 由外掛明確選擇協定。

## F1 起的安裝與預檢順序

| 階段 | 通過條件 | 失敗處理 |
|---|---|---|
| 取得 | 比對來源、預期版本、發行清單與產物摘要。正式版依下節驗簽。版本目錄若已存在且逐檔摘要與相依完全相符，沿用並重跑預檢。內容不符時拒絕覆寫。解包前拒絕絕對路徑、跳出目的地、連結及重複路徑 | 停在暫存區，保留現役版本 |
| 安裝 | tar 將套件根目錄的 `?.lua` 加入搜尋路徑，rock 使用已安裝的模組樹。檢查 require 實際載入來源，避免舊外掛遮蔽新版。將 `boxer` 加入現有外掛清單，保留 bundled、其他外掛與原搜尋路徑 | 發現重複模組或漏裝節點即停止切換 |
| 啟動前 | 使用 Gateway 執行身分檢查 Linux、架構、檔案權限、Lua 模組、ngx.pipe、原生符號與隔離。舊模式執行 [check-kong.sh](../../../scripts/composition/check-kong.sh)。新模式檢查協定、實際編譯、JSON 往返與超限中止 | 分辨缺件、版本不合、隔離失敗與逾時，不降低隔離等級 |
| 啟動後 | 先在隔離節點載入設定，從受保護的 Admin API 讀取 `GET /schemas/plugins/boxer` 確認 Schema 可用。另查節點安裝紀錄、實例及平台設定以核對版本、Route 綁定及服務白名單。Hybrid 另核對每個資料平面載入結果 | 保持隔離，禁止發送新節點類型設定 |
| 流量 | 驗證聚合結果、代理只轉送一次、有分支能力時僅命中選定分支一次、非法 jq 遭拒，關閉管理元件後已發布流程仍能服務 | 停止擴大部署，保留逐節點證據並復原 |

預檢工具須回傳非零失敗碼與可機讀的階段、錯誤類別、實際平台、套件摘要及修正提示。CI 必須在乾淨節點、禁止執行期下載的條件下，分別驗證 tar 與 rock，避免誤用映像內原有外掛。LuaRocks 作業參考 [Kong 外掛安裝文件](https://developer.konghq.com/custom-plugins/installation-and-distribution/)。

## 發行清單與相容矩陣

每個候選版僅有一份 `release-manifest.json`。先產生成品與證據，再產生清單，最後以獨立簽章覆蓋清單原始位元組。清單不包含自身與自身簽章的摘要。

| 欄位 | 契約 |
|---|---|
| `schemaVersion`、`release`、`sourceCommit` | 首版整數 1、唯一發行識別碼、乾淨原始碼的完整 Git SHA。未知格式拒絕安裝 |
| `artifacts[]` | 每項有唯一 id、元件、版本、格式、平台、檔名或 OCI 參照、SHA-256、大小與相依 id。另以摘要連結 SBOM、來源證明、授權聲明與建置工具版本 |
| `compatibility[]` | 逐列列出 Kong 版本與發行版、基底映像摘要、作業系統與架構、libc、拓撲、外掛與 worker id、協定、設定能力、驗收結果及證據摘要。GUI 支援另綁 Manager build、Adapter 與管理介面版本 |

F7 按「乾淨安裝 → 啟動 → 實際流量 → 升級 → 失敗復原」逐列執行。從 OSS 3.9.1 的 Linux arm64 重建基線，補 amd64 原生節點，再擴展指定版本與 Traditional、DB-less、Hybrid。各版本選擇實際可用的拓撲與授權。只在開發機模擬其他架構、缺節點、未取得授權、未完成復原均列為未驗證。只放行完整通過的組合，未測與失敗分列，不能以一個成功映像推論整個版號範圍。

F8 前由發行人員凍結來源與建置輸入，固定基底、套件與工具鏈摘要，掃描機密及已知漏洞，提供每個平台的 SBOM、來源證明、測試報告與授權檔。依 [ADR 0016](../../adr/0016-open-monorepo.md) 補齊本專案聲明，分別確認 Kong、jq、正規表示式引擎、隔離函式庫及 UI 素材的重新散布權。未完成審查的產物不得公開。簽署身分與信任根由部署端預先設定，離線包附驗證材料。篡改、撤銷或缺簽的正式包拒絕安裝。修正版使用新識別碼與摘要，禁止覆蓋已發行版本。

## 升級、降版與移除

1. 保存可讀回的路由、服務、外掛、依賴與環境參照快照，記錄已生效的發行清單、設定指紋和節點集合。先驗證前版能否讀取新設定；含新節點或組態時須準備相容的舊設定。
2. 所有必要節點先安裝相容程式，再發布新設定。限縮流量試跑，逐節點比對結果。Traditional 透過唯一授權寫入端操作，Hybrid 經控制平面散布並等候資料平面證據，DB-less 經站台管線切換完整設定。不可從編輯器直接覆蓋站台。
3. 任一節點狀態不明、結果不符或部分生效時停止發布並隔離。確認資源仍屬本次變更且指紋符合，再還原相容設定、外掛、worker 和映像。若已有他人變更則人工核對。無法在線上安全切換時，以隔離的前版環境驗證後回切。全數通過預檢與流量驗證才解除隔離。
4. 移除前先保護聚合入口，確認沒有生效的外掛實例、委派或共用 worker 引用，再移除啟用設定與套件。Editor、Adapter 或管理服務可單獨退版，保留流程來源、版本與稽核紀錄。
