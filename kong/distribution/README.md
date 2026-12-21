# Boxer F3 映像組裝

預設使用 OSS Kong 3.9.1 與 worker 0.1.0-dev（協定 1）。輸入沿用 [F1、F2 發行契約](../../docs/composition/distribution/packaging.md)，採用已通過 F2 協定一預檢的外掛成品。同一批外掛可選 tar 或 all.rock，組裝時校驗外部 SHA-256、套件內逐檔摘要、Kong 版本、worker 版本與 ELF 架構。正式發行前的簽章與相容驗收另依 F7、F8 執行。

準備下列已驗證的工件及校驗檔。

- `boxer-<version>.tar.gz` 或 `kong-plugin-boxer-<version>-1.all.rock`，以及對應的 `.sha256`。
- `boxer-jq-worker-<version>-linux-<arch>.tar.gz`，以及對應的 `.sha256` 或發行批次的 `archives.sha256`。多架構組裝需要 amd64、arm64 兩份。

建置主機需要 Python 3.9+、Docker，以及可用的本機基底映像。輸出請指定新的目錄。可設定 `BOXER_SOURCE_COMMIT` 比對預期的完整來源 SHA，`KONG_VERSION` 與 `WORKER_VERSION` 則選擇對應的套件版本。

## 離線單架構

將指定平台的基底映像事先載入 Docker。腳本使用本機 Docker legacy builder 的映像 ID 解析方式，依實際基底架構檢查輸入，並產出可用於 `docker load` 的封存檔。

```sh
export KONG_IMAGE=kong:3.9.1
export BOXER_SOURCE_COMMIT='<工件來源完整 Git SHA>'
kong/distribution/build-offline.sh \
  /path/to/boxer-0.6.0.tar.gz /path/to/workers /path/to/new-output arm64
```

輸出包含 `context/`（可重建的企業 Dockerfile 與核對過的工件）、`base.json`（基底 Config 摘要及已知 Registry 摘要）、`image-id`（成品 Config 摘要）、`image.tar`、SHA-256 與 `image-platforms.json`。較舊 Docker archive 可取得 Config 摘要，OCI Manifest 欄位為 null。使用輸出的 image ID 啟動或再設定所需的標籤。

## 離線多架構與 OCI

預先準備已取得兩個平台的 OCI layout，保留其 `index.json`、`oci-layout` 與 `blobs/` 目錄，並指定其中多架構索引描述子的摘要。使用可匯出 OCI 格式且已就緒的 Buildx builder。建置使用固定摘要的本機 OCI context 與相同的 Dockerfile，並停用 RUN 網路。

```sh
kong/distribution/build-multiarch.sh \
  /path/to/boxer-0.6.0.tar.gz /path/to/workers \
  /path/to/kong-oci-layout sha256:<base-index-digest> /path/to/new-oci-output
```

輸出包含 `image.oci.tar`、SHA-256、`base.json`、`buildx.json` 與 `image-platforms.json`。基底及成品紀錄索引和兩個平台的 Manifest、Config 摘要。Buildx exporter 的結果可用 OCI 工具匯入內部 Registry。

## 企業基底與最小啟動

可將 `KONG_IMAGE` 設為相容企業基底的本機參照。選擇未安裝 Boxer 的乾淨基底，沿用輸出 context 的 Dockerfile。透過 `BOXER_PLUGINS` 提供包含 bundled、boxer 與企業外掛的清單，並透過 `BOXER_EXTRA_LUA_PATH` 保留既有搜尋路徑（預設為 `;`）。在 Nginx 主程序設定中保留 `BOXER_JQ_WORKER`、`BOXER_AGGREGATE_SERVICES` 與企業所需的其他環境變數。

組裝時從 `charts/boxer/files` 複製共用啟動腳本與 JSON 檢查程式，並要求外掛套件包含 `check-config.lua`。使用預設入口及 `KONG_DATABASE=off` 啟動 DB-less 時，請指定不可變、唯讀的完整站台 JSON 絕對路徑（副檔名 `.json`）。請先轉換 YAML，停用 `KONG_DECLARATIVE_CONFIG_STRING`。圖形設定須提供與部署相符的 `BOXER_AGGREGATE_SERVICES`。入口以 Gateway 身分檢查含 Boxer 的站台，jq 編譯失敗即退出。無 Boxer 的設定仍交由 Kong 驗證。覆寫入口或透過 Admin API 動態更新不經此檢查。

映像內由 root 持有版本目錄，Kong 使用者執行 `/opt/boxer/workers/<version>/boxer-jq-worker`。預設 Admin API 只監聽容器內的 loopback，Manager 關閉。以下以空白 DB-less 設定啟動，Kong prefix 與暫存目錄請事先建立，並讓 Kong 執行身分具備寫入權限。

```sh
image=$(cat /path/to/new-output/image-id)
docker run --rm --pull=never --network none \
  --mount type=bind,src=/absolute/path/to/docker/kong-prefix,dst=/kong-prefix \
  --mount type=bind,src=/absolute/path/to/docker/tmp,dst=/tmp \
  --mount type=bind,src=/absolute/path/to/docker/kong.json,dst=/kong.json,readonly \
  -e KONG_PREFIX=/kong-prefix -e KONG_DATABASE=off \
  -e KONG_DECLARATIVE_CONFIG=/kong.json "$image"
```

`kong.json` 可用 `{"_format_version":"3.0","services":[]}`。在容器內以 Gateway 使用者執行版本目錄的 `check-kong.sh`（F2 整合後版本），再從 loopback Admin API 讀取 `/schemas/plugins/boxer`，依 [V06](../../docs/composition/distribution/validation.md) 驗證實際流量、離線重啟與依前版摘要回切。
