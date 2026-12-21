# B6 M2／B7 發行打包、離線部署與復原

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../README.md)。

依[管理、部署與安全機制](control-plane-spec.md)及[共同驗收矩陣](validation.md)準備發行候選。兩個 Kong 外掛、CLI 與 Manager UI 分別封裝，管理服務為選配。本頁操作使用目前工作樹的入口，合併其他批次後須重新封裝並核對 Schema、CLI 契約與宿主整合。

## 1. 產物與版本

| 套件 | 來源及內容 | 版本與相依 |
|---|---|---|
| `boxer-<版本>.tar.gz` | `kong/plugins/boxer` 的全部 Lua 模組、外掛說明、預檢程式、Dockerfile | 由 `handler.lua` 的 `VERSION` 決定。需目標 Kong、Lua/OpenResty 及原生 jq 執行環境 |
| `boxer-jq-<版本>.tar.gz` | `kong/plugins/boxer-jq` 的 Lua 模組（含 `worker.lua`）、說明、預檢程式、Dockerfile | 獨立版本與原生 jq 執行環境。可單獨安裝 |
| `boxer-cli-<版本>-<GOOS>-<GOARCH>.tar.gz` | `bin/boxer`、`bin/boxer-jq-config`、模組鎖定檔、合成 YAML 範例 | 發行人員提供版本標籤，依實際 Go 工具鏈與目標平台編譯 |
| `boxer-manager-ui-<版本>.tar.gz` | 選配的 `web/index.html`、靜態資產、`web/engine/{boxer.wasm,worker.js}` 及 Go／npm 鎖定檔 | 發行人員提供版本標籤，預設來源為 `frontend/b1` |

每份套件內含 `COMPONENT`、`VERSION`、`BUILDINFO.txt`、逐檔 `SHA256SUMS`，外掛另有 `KONG_VERSION`。`BUILDINFO.txt` 記錄直接引用的 Lua 模組、已知原生路徑與符號，或 Go／Node 的建置資訊。壓縮檔旁有 `.tar.gz.sha256`。每個外掛套件獨立收錄該外掛的 Lua 原始碼及說明／授權檔，CLI 與 UI 使用各自鎖定檔。封裝排除建置主機的延伸屬性與 ACL。正式版的機密、部署環境、資料庫與測試實收資料另行保管。

整合版 `boxer` 仍為 `0.6.0`，支援舊版 `plan`／`plan_hash` 與 `generate kong` 產出的 aggregate／proxy 圖。請以套件摘要和實際 Schema 辨識同版號的不同建置。`boxer` 內建自己的 jq worker，無須另裝 [boxer-jq](../../../../kong/plugins/boxer-jq/README.md) 才能執行圖中的 jq 節點。`boxer-jq` 為獨立的 HTTP 本文轉換外掛。

## 2. 建置候選套件

在儲存庫根目錄執行。兩個外掛打包只需 shell、tar、find、sed、awk 與 `sha256sum` 或 `shasum`。同一目錄可放多個不同版本的套件，已存在的同名套件或安裝目錄會拒絕覆寫。合併後同版本的測試候選請使用新的輸出及安裝父目錄。

```sh
release=./scripts/composition/release.sh
out="$PWD/dist/composition/rc1"

# 各自封裝，依 handler 版本命名
"$release" package boxer "$out"
"$release" package boxer-jq "$out"

# CLI，預設本機平台
"$release" package cli "$out" rc1
# 如需 Linux arm64 交叉編譯，改用這個指令
# GOOS=linux GOARCH=arm64 "$release" package cli "$out" rc1

# 選配的 Manager UI，預設 frontend/b1
"$release" package manager-ui "$out" rc1
```

外掛預設目標精確版本為 Kong `3.10.0.0`。測試其他映像時，以 `KONG_EXPECTED_VERSION=<實際版本>` 呼叫外掛打包，並重新執行所有相依及流量檢查。這個值是預檢比對目標，支援矩陣由實測證據決定。

- CLI 以 `contracts/go.mod` 指定的 Go 版本為準（目前 Go 1.23）。在暫存來源執行 `go mod verify` 及 `go build -mod=readonly -trimpath -buildvcs=false`，設定 `CGO_ENABLED=0`、`GOWORK=off`、`GOTOOLCHAIN=local`、`GOPROXY=off`、`GONOPROXY=none`、`GOSUMDB=off`。離線建置以先前取得且經查核的 `go.sum` 與本機模組快取為基礎，鎖定檔變更即停止。`BUILDINFO.txt` 包含 `go version -m` 的套件版本、雜湊與目標平台。
- UI 也需要上述 Go 工具鏈及模組快取。腳本在隔離副本保留 `contracts`、B1 與 Manager 共用模組的相對位置，排除既有 `public/engine`、`dist`、`node_modules`、`.env*`、`.npmrc`。依序執行 `npm ci --offline --no-audit --no-fund --engine-strict`、`sh engine/build.sh`、`npm run build -- --base=./`，確認輸出的 WASM 和 worker 均非空且與新建置的檔案一致。自訂 UI 路徑須提供同樣的建置入口與產物。
- 需要在無網路的建置機重新編譯時，先由有授權網路的建置準備機依鎖定檔執行 `GOWORK=off GOTOOLCHAIN=local go mod download`（在 `contracts`）及 `npm ci --no-audit --no-fund`（在所選 UI 目錄），保存對應平台的依賴快取，離線機以 `GOMODCACHE`、`GOCACHE`、`npm_config_cache` 指向已準備的快取。缺少相依時補齊快取後再建置。安裝預編譯的 CLI、靜態 UI 或 Lua 套件時可省去上述建置工具鏈。

## 3. 離線安裝與校驗

將 `release.sh`、要安裝的 `.tar.gz` 與同名 `.sha256` 一起交付。從可信任的發行來源取得摘要與套件，SHA-256 用於傳輸及檔案完整性查核。以下以本次工作樹兩個版本示範，合併後改用實際產物名稱。

```sh
# 在離線安裝機的交付檔案目錄
release=./release.sh
prefix="$PWD/boxer-releases"

sh "$release" verify ./boxer-0.6.0.tar.gz
sh "$release" install ./boxer-0.6.0.tar.gz "$prefix"
sh "$release" verify ./boxer-jq-0.1.0.tar.gz
sh "$release" install ./boxer-jq-0.1.0.tar.gz "$prefix"

boxer_dir="$prefix/boxer-0.6.0"
jq_dir="$prefix/boxer-jq-0.1.0"
sh "$release" verify "$boxer_dir"
sh "$release" verify "$jq_dir"
```

`install` 先查外部摘要與封存路徑，在同一安裝父目錄的暫存區解包並比對所有檔案，再移入版本化目錄。檔案被更改、增刪、損毀或安裝目的地已存在時會停止。安裝成功後才選用該目錄，保留前版供復原。以唯讀方式提供版本目錄給 Gateway 執行帳號。只需其中一個外掛時執行該套件的安裝指令即可。

### Gateway 啟用與預檢

於相同 Gateway 映像／主機與執行帳號下執行 `check-kong.sh`。它讀取套件指定的精確 Kong 版本，比對 handler 版本、載入 Lua 相依、編譯 Schema 檔案，檢查已知原生路徑及函式庫。實際 Schema 註冊由 Kong 啟動後的 Admin API 查證。

乾淨節點依所需外掛設定搜尋路徑與啟用清單。下列三組設定各自對應一種安裝方式。

```sh
# Boxer
export KONG_LUA_PACKAGE_PATH="$boxer_dir/?.lua;;"
export KONG_PLUGINS=bundled,boxer
sh "$boxer_dir/check-kong.sh"

# boxer-jq
export KONG_LUA_PACKAGE_PATH="$jq_dir/?.lua;;"
export KONG_PLUGINS=bundled,boxer-jq
sh "$jq_dir/check-kong.sh"

# 同一節點啟用兩個外掛
export KONG_LUA_PACKAGE_PATH="$boxer_dir/?.lua;$jq_dir/?.lua;;"
export KONG_PLUGINS=bundled,boxer,boxer-jq
sh "$boxer_dir/check-kong.sh"
sh "$jq_dir/check-kong.sh"
```

既有節點合併原有自訂搜尋路徑與外掛清單，自訂路徑須能找到 `kong/plugins/<name>/handler.lua`，並以 `;;` 保留 Lua 預設搜尋路徑。每個同名外掛選定唯一版本，移除舊版重複搜尋項。所有驗證及執行節點完成安裝並經核准流程重啟後，查 `GET /schemas/plugins/boxer` 或 `GET /schemas/plugins/boxer-jq`，核對實際設定、綁定範圍及逐節點流量。

| 原生相依 | 查核方式 |
|---|---|
| `boxer` 額外相依 | Kong PDK、cjson、resty.http、resty.sha256、resty.string、ngx.ssl、resty.openssl.hmac 與 OpenSSL `CRYPTO_memcmp`。預檢載入 handler 及其相依並查核該符號 |
| `boxer` 與 `boxer-jq` 各自必備 | Linux、ngx.pipe、`/usr/bin/prlimit`、`/usr/local/bin/luajit`、`/usr/local/kong/lib/libjq.so.1`、`libseccomp.so.2`。預檢執行實際 worker 的固定 JSON 轉換，使用與 handler 相同的 CPU／記憶體限制、乾淨程序環境與 seccomp 政策 |
| 其他候選映像 | 記錄精確版號、架構、映像 ID／digest、LuaJIT、libjq 檔名／SHA-256、libseccomp 版本。原生元件由目標基礎映像提供，須符合 `worker.lua` 的 jv ABI。缺件、版本不符或 worker 探測失敗時停止套用 |

### Docker 隔離驗證及離線映像

以已取得的本機映像測試。隔離容器使用 `--pull=never --network none --rm`、唯讀套件掛載與容器內 loopback，無發布埠與共用資料卷。

```sh
image=kong/kong-gateway:3.10.0.0
docker image inspect "$image" --format '{{.Id}} {{.Os}}/{{.Architecture}} {{json .RepoDigests}}'

probe_kong() {
  package_dir=$1
  test_script=$2
  shift 2
  plugin=$(cat "$package_dir/COMPONENT")
  docker run --rm --pull=never --network none \
    -v "$package_dir:/bundle:ro" \
    -e KONG_DATABASE=off -e "KONG_PLUGINS=bundled,$plugin" \
    -e 'KONG_LUA_PACKAGE_PATH=/bundle/?.lua;;' \
    -e KONG_NGINX_WORKER_PROCESSES=1 -e KONG_ANONYMOUS_REPORTS=off \
    "$@" --entrypoint sh "$image" -ec '
      sh /bundle/check-kong.sh
      kong start
      trap "kong stop" EXIT
      name=$(cat /bundle/COMPONENT)
      resty -e "local r=assert(require(\"resty.http\").new():request_uri(\"http://127.0.0.1:8001/schemas/plugins/$name\")); assert(r.status==200,r.status); print(\"schema HTTP \",r.status)"
      if [ -n "$1" ]; then resty "$1"; fi
    ' sh "$test_script"
}

probe_kong "$boxer_dir" ''
probe_kong "$jq_dir" ''
```

若需在隔離環境重現本次的實際流量案例，於儲存庫根目錄額外掛載既有合成測試。沿用上方 `probe_kong` 函式與安裝目錄。

```sh
probe_kong "$boxer_dir" /test/smoke.lua \
  -v "$PWD/kong/tests/smoke.lua:/test/smoke.lua:ro" \
  -v "$PWD/contracts/fixtures/b01.json:/boxer/b01.json:ro" \
  -e KONG_PROXY_ERROR_LOG=/tmp/proxy.log -e KONG_LOG_LEVEL=notice \
  -e BOXER_GATEWAY_URL=http://127.0.0.1:8000 -e KONG_NGINX_MAIN_ENV=BOXER_GATEWAY_URL \
  -e B01_ONLY=1

probe_kong "$jq_dir" /test/test.lua \
  -v "$PWD/kong/tests/boxer-jq:/test:ro" \
  -e KONG_NGINX_HTTP_INCLUDE=/test/mock.conf
```

選配映像建置以已校驗的獨立套件作為 build context。各套件內附適用於乾淨基礎映像的 Dockerfile。基礎映像須已存在於本機 builder，建置採 `--network=none --pull=false`，若 builder 無法離線解析基礎映像，採前述唯讀掛載方式。下列映像僅供隔離環境留存。

```sh
docker build --network=none --pull=false --build-arg "KONG_IMAGE=$image" \
  -t boxer-local:0.6.0 "$boxer_dir"
docker build --network=none --pull=false --build-arg "KONG_IMAGE=$image" \
  -t boxer-jq-local:0.1.0 "$jq_dir"

# 在已有且獲准移轉映像的準備機匯出，隨附可信摘要
docker image save -o kong-base.tar "$image"
sha256sum kong-base.tar > kong-base.tar.sha256
# 在離線機先校驗，再載入本機 daemon
sha256sum -c kong-base.tar.sha256
docker image load -i kong-base.tar
```

也可用相同 save／校驗／load 流程移轉已驗證的本機候選映像。映像內的 `/opt/boxer/check-kong.sh` 可在該映像的隔離容器執行，重新確認原生環境。`sha256sum` 可改用 `shasum -a 256`。商用基礎映像與原生套件的移轉及後續重新散布條件須於發行前確認。

## 4. 離線 CLI 與選配 Manager UI

將對應目標平台的 CLI 套件用相同 `install` 指令安裝。以下用本機驗證的平台與標籤舉例。`work` 應為新的輸出目錄。

```sh
sh "$release" install ./boxer-cli-rc1-darwin-arm64.tar.gz "$prefix"
cli_dir="$prefix/boxer-cli-rc1-darwin-arm64"
cli="$cli_dir/bin/boxer"
examples="$cli_dir/examples"
work="$PWD/composition-output"
mkdir -p "$work"

# 選配的 HTTP 本文轉換委派，部署前依目標環境更新能力宣告
"$cli_dir/bin/boxer-jq-config" validate < "$examples/delegation.yaml" &&
  "$cli_dir/bin/boxer-jq-config" export < "$examples/delegation.yaml" > "$work/boxer-jq.yaml"

"$cli" validate "$examples/composition.yaml" --env "$examples/environment.yaml" --target kong
"$cli" simulate "$examples/composition.yaml" --env "$examples/environment.yaml" --suite "$examples/tests.yaml" --case active-only
"$cli" test "$examples/composition.yaml" --env "$examples/environment.yaml" --suite "$examples/tests.yaml"
"$cli" generate kong "$examples/composition.yaml" --env "$examples/environment.yaml" --out "$work/kong"
"$cli" generate go "$examples/composition.yaml" --env "$examples/environment.yaml" \
  --module example.org/customer-api --out "$work/customer-api"

# 產出的 Go 專案另以已準備的 Go 模組快取建置（產碼時未建置）
(cd "$work/customer-api" && GOWORK=off GOTOOLCHAIN=local GOPROXY=off GONOPROXY=none \
  GOSUMDB=off CGO_ENABLED=0 go build -mod=readonly -trimpath -o customer-server ./cmd/server)
```

範例環境使用保留網域，供離線模擬與匯出。實機部署前需核准實際服務綁定、目的地及機密參照。`generate kong` 的 `kong.yaml` 與 `dependencies.yaml` 是版本化部署輸入，先比對目標 Schema 與外掛範圍，再由部署流程納入完整站台設定。

UI 為選配靜態資產，可依相同方式安裝後由核准的 HTTP(S) 宿主提供 `web/`。使用相對資產路徑以利宿主掛載。已安裝上述 CLI 時，可用本機編輯器預覽。

```sh
sh "$release" install ./boxer-manager-ui-rc1.tar.gz "$prefix"
web="$prefix/boxer-manager-ui-rc1/web"
test -s "$web/engine/boxer.wasm" && test -s "$web/engine/worker.js" &&
  "$cli" editor "$examples/composition.yaml" --dist "$web" --addr 127.0.0.1:8080
```

整合 Kong Manager 時，依[宿主安裝說明](../components/frontend/manager-integration/README.md)將完整的 `web/` 交給同版 `install.sh`。宿主需提供已授權的實例上下文、來源、版本比對、儲存與返回介面。管理權杖留在宿主後端，靜態檔只提供瀏覽器資產。非受管模式以團隊保存的 YAML、環境、測試及 CLI 匯出檔交付，已生效流量獨立於選配管理服務運作。

## 5. 部署前檢查及三種拓撲

1. 保存前版套件與摘要、映像 ID／digest、完整 Kong 設定、路由與外掛綁定、流程及環境版本、核准的機密參照版本、預期節點清單與實際前版流量證據。受管模式另備份管理資料庫、發布紀錄與資源所有權。備份由核准的儲存與權限機制保護。
2. 依 [control-plane-spec.md](control-plane-spec.md) 核對工作區、來源及實例所有權、有效政策、授權、目的地及用量限制。重新取得 Gateway 版本、可用外掛、Schema、所有可能生效的綁定與遠端指紋。CLI 的靜態結果及套件預檢通過後，仍須逐節點驗證部署設定與行為。
3. 在所有相關設定驗證與執行節點安裝相同外掛版本，重啟或替換隔離節點。直接聚合使用專屬 Route，先配置驗證、授權、限流及停用時的入口封鎖。代理按實際 Route／Service 及 HTTP 方法核對未命中的流量。明確委派 jq 時只選定一個已驗證可用的本文外掛，核對 `spec.kong.plugins.jq`、實際作用範圍、執行次數與順序，禁止重複本文轉換。

| 拓撲 | 安裝及套用 | 完成判準 |
|---|---|---|
| Traditional | 在各節點先完成上述安裝與預檢。由具發布權限的部署流程對正確工作區的 Admin API，依核准的資源 ID 套用完整差異，讀回 Route、Service 及相關外掛。相容性不足時先隔離入口與節點 | 每個提供流量的節點讀回相符版本，通過實際代理或聚合探測，再恢復流量 |
| Hybrid | 控制及資料平面均先安裝相容的同版套件。設定只提交控制平面，記錄 CP 接受時間及各 DP 同步結果。離線、舊版或重新接入的 DP 維持隔離，直到查得證據 | 預期非空節點清單中每個 DP 均具備新鮮設定及行為證據，始標為 ACTIVE |
| DB-less | 取得完整宣告基準，將 CLI 設定片段依資源所有權合併至完整站台檔。於相同版本且啟用目標外掛的隔離 Gateway 驗證，例如依既有測試以 `/config` 載入完整 JSON 宣告並取得 201。部署管線以核准的完整檔案逐節點替換，缺少基準時僅匯出片段 | 逐節點核對完整設定版本及個別流程。探測確認直接聚合原上游零次、代理原上游一次，以及委派本文只轉換一次 |

服務位置、機密與政策輪替依環境版本管理。先在隔離節點準備新服務綁定、核准目的地、信任 CA 與新的外部機密參照，驗證權限、逾時和應用行為，再依該拓撲套用。現有 D6 外掛使用 `BOXER_GATEWAY_URL`、`BOXER_DIRECT_ROOTS`、`BOXER_CREDENTIAL_PROFILES` 等環境變數，依 [Kong 說明](../components/kong/README.md)在 Nginx 主區段保留所需環境變數名稱。機密值由受保護的機密管理機制注入。輪替、撤權後逐節點查證並確認低層政策只能限縮額度。保存核准的舊環境版本以供相容復原。受管服務離線時停止受管寫入，查證既有流量與非受管操作。

## 6. 更新、停用與復原

1. 更新前完成上節備份與版本、原生相依檢查。安裝新版到新的版本目錄。在隔離入口比對設定、授權、上游收件量及回應，確認套件與部署設定相容後才切換搜尋路徑或映像。對於無法原子更新的部署，先移出受影響節點的流量。直接聚合入口先封鎖，避免異常停用時落入原上游。
2. 出現 `PARTIAL`、`UNKNOWN`、異常流量或授權失效，先停止相關寫入及隔離受影響節點，保存逐節點證據並讀回實際資源、所有權及指紋。Traditional 從前版快照復原經授權的資源。Hybrid 由控制平面還原並對所有預期資料平面重新查證。DB-less 由管線還原前版完整站台檔。受管回滾以歷史版本建立新預覽及發布，保留未發布草稿。首次發布失敗僅補償本次擁有且指紋仍相符的資源。
3. 成對選回前版外掛目錄／映像與相容設定，依現行授權重新核對環境、機密參照及 CA，逐節點重啟或替換。若需移除外掛，先封鎖其入口並盤點全部 Route、Service、Consumer 等生效範圍，撤除所有對該外掛的實例及委派引用，再從 `KONG_PLUGINS`、搜尋路徑與映像移除它。保留入口保護措施直至探測完成。
4. 重跑 `release.sh verify`、`check-kong.sh`、Schema 讀回及實際路由探測。核對各節點前版設定、角色、機密使用與行為。全部預期節點一致才開放流量，其餘維持隔離。管理資料庫復原須在隔離環境核對線上實況再恢復工作程序。
5. 獨立 Go 服務成對回到前版執行檔／映像及授權的相容環境。CLI 使用前版版本目錄，Manager UI 切回前版 `web/` 及對應宿主版本。重新驗證相容的來源、測試及實際回應。保留本次的新舊套件與稽核證據以便追查。

## 7. 驗證範圍

整合版以隔離副本驗證封裝前的內容。Vite 轉換 111 個模組，使用 `web/engine` 產物執行 `engine/check.mjs` 通過模擬、jq、逾時與復原測試。兩支 CLI 通過 Kong 靜態驗證與委派 validate／export。兩個外掛在無網路的 Kong Enterprise 3.10.0.0 容器各自回傳 `{"trace":["probe"]}`。最終封存檔、安裝與實際流量須另驗。

### 合併前的歷史紀錄

以下測試與摘要僅適用於舊建置，不可用來驗收整合版。

2026-12-20 於隔離工作樹執行。建置機為 darwin/arm64，Go 1.23.12、Node 22.23.1、npm 10.9.8。Docker 使用本機 Linux/arm64 `kong/kong-gateway:3.10.0.0`，採無授權模式。暫用容器均採唯讀掛載、停用網路、無發布埠與 `--rm`。

| 檢查 | 實際結果 |
|---|---|
| 腳本與封裝 | `sh -n` 兩份 shell、`luajit -b` 預檢 Lua 均通過。兩外掛於 macOS 及隔離 Linux 容器分開解包、逐檔校驗，各自 `kong/plugins/` 僅含該外掛，分別為 8 與 3 個 Lua 檔。最終封裝排除 Linux 解包時遇到的 macOS 延伸屬性，四個套件重建後的逐檔摘要與已驗證版本一致 |
| 負例 | 損毀的 tar.gz、已存在的安裝目錄與修改過的 handler 檔都被拒絕，原安裝重新校驗通過 |
| Boxer 安裝 | Kong Enterprise 3.10.0.0、LuaJIT 2.1.0-20240815，`CRYPTO_memcmp` 通過，啟動成功，Schema HTTP 200。以已安裝套件執行 `B01_ONLY=1` 的既有回環測試，輸出 `PASS B01 gateway, capture, mapping, headers, credential isolation, 502, 504` |
| boxer-jq 安裝 | util-linux prlimit 2.39.3、LuaJIT 2.1.0-20240815、`libjq.so.1 -> libjq.so.1.0.4`、libseccomp 2.5.5。worker 輸出 `{"trace":["probe"]}`，Schema HTTP 200。現有 `kong/tests/boxer-jq/test.lua` 整體 PASS，雙向 trace 為 req、res 各一次，含 CPU 超限與並行探測。大整數運算精度限制仍存在 |
| CLI | darwin/arm64 離線編譯、`go mod verify`、解包校驗通過。`validate --target kong` 靜態通過，`test` 輸出 `1 mock cases passed`，`generate kong` 與 `generate go` 各產生新目錄。實際模組為 gojq v0.12.17、timefmt-go v0.1.6、yaml.v3 v3.0.1 |
| 選配 UI | `npm ci --offline` 及 Vite 8.4.4 建置通過，96 modules transformed。解包校驗通過，`web/index.html` 引用 `./assets`。內容為 B1 原型 |

本次映像及原生證據如下。初次直接於 resty 載入 Enterprise Schema 時遇到 `kong.enterprise_edition.distributions_constants` 相依缺失，預檢改為 Schema 語法檢查，並在真正 Kong 啟動後讀回 Schema，兩個獨立容器重測均通過。

```text
image ID sha256:323dbafa82e748cf7ce0777056173461968e81a7e3ba2bbae57fb073ada4d4e5
repo digest kong/kong-gateway@sha256:ad58cd7175a0571b1e7c226f88ade0164e5fd50b12f4da8d373e0acc82547495
libjq.so.1 sha256 a25ed94ac89fc226bbf234109f772e8b5ec86b000b6caa5eaa1a25a47901fc3a
```

本次驗證的封存檔摘要供交接查證，重新封裝以新產物的 `.sha256` 為準。

```text
3d81cfae19ca347004da5ea61ce243758cb91de0d26883a91069cb05f8a7a4f8  boxer-0.6.0.tar.gz
c1cfb8ba2b560fd9af3fb8f02749d6043729e20213d9db77021cdbe2a3a70eb2  boxer-jq-0.1.0.tar.gz
e64ff24f76a7bbd836dd62928e6da75bb9c9ccb04efbfac7398ef1f2050d317f  boxer-cli-rc-local-darwin-arm64.tar.gz
87bb13f86adccf3de7e5ef0a1d3f9a3dc3c4d71ad192cf0287093e39ce58ab4f  boxer-manager-ui-rc-local.tar.gz
```

本次證據覆蓋 Enterprise 映像的 DB-less 單節點獨立安裝及合成流量。B6-02／B6-03 的其他 Gateway 版本、OSS／具授權 Enterprise、Traditional／Hybrid、多節點復原、真實機密輪替及工作區授權仍待相應環境驗收。本機 Dockerfile 衍生映像建置、離線映像移轉、CLI 其他平台及產生的 Go 服務實機流量、真實 Manager 宿主整合也須補證。

B7-01／B7-02 的新版四目標語意、壓測及失聯復原依共同驗收矩陣另行執行。B7-03 尚待合併後候選版重跑及授權審查。目前工作樹未含正式 LICENSE／NOTICE，依 [ADR 0016](../../../architecture/adr/0016-open-monorepo.md) 的 Apache-2.0 目標，須完成既有來源、Go／npm 第三方套件、Kong 映像及 jq 原生相依的版本、授權與重新散布條件盤點，再提供正式發行檔。此次套件和容器僅供本機隔離驗證，候選產物由整合後的工作樹重新建置。
