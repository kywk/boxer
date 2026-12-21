# 用 Boxer 組合客戶概覽 API

從專案根目錄開始，先用 Mock 查詢客戶 C001 和兩張保單，再用 jq 只留下有效保單。可直接跑 CLI，或跳到[共用 Editor](#共用-editor)操作畫布。兩條本機路徑都不需要 Kong 或 Boxer 管理服務。

## 獨立 CLI

準備 Go 1.23，首次建置需能取得 [Go 模組](../../contracts/go.mod)。以下指令使用同一個終端機，先進入 `contracts`。三份輸入分別是[流程](examples/composition.yaml)、[服務位址](examples/environment.yaml)與[測試資料及預期結果](examples/tests.yaml)。

```sh
cd contracts
d=../docs/composition/examples
flow="$d/composition.yaml"
envfile="$d/environment.yaml"
suite="$d/tests.yaml"
go build -o ./boxer ./cmd/boxer

./boxer validate "$flow" --env "$envfile" --target go
./boxer validate "$flow" --env "$envfile" --target kong
./boxer simulate "$flow" --env "$envfile" --suite "$suite" --case active-only
./boxer test "$flow" --env "$envfile" --suite "$suite"
```

兩次驗證應各顯示 `static validation passed`。模擬會將呼叫次數寫到標準錯誤，標準輸出是 HTTP 200 的 JSON 回應，其中本文如下。

```json
{"activePolicies":["P001"],"id":"C001","name":"Alice"}
```

`test` 另核對兩支 API 的方法、路徑與各一次呼叫，以及回應狀態、標頭和本文。預期看到 `1 mock cases passed`。可在測資副本把預期保單改成 P002，再執行測試確認能抓出差異。

### 重新驗證既有流程

新版 Kong 產生器會以結束碼 4 拒絕下列情況。先處理診斷，再重新產碼。

- 流程使用 `spec.onError.jq`。Kong 無法保留此處理器，請選擇支援的目標，保留設計稿。
- GET Call 的輸入鍵未對應完整路徑區段。若需要 HTTP 本文，請另選支援的目標。路徑為 `/items/{body}` 時可使用同名參數。
- 端點或單一 Call 路徑重複使用同名參數，例如 `/items/{id}/{id}`。請分開命名並調整引用。不同路徑各使用一次 `{id}` 仍有效。

舊產物可能已遺失欄位，請以原始 YAML 執行上方驗證。詳見[能力案例](stabilization/capabilities.md)。

### 選擇輸出

沿用上面的目錄和變數。每個 `--out` 都要指定尚未存在的新目錄，路徑不可經過符號連結。重跑時請換目錄名稱。

```sh
./boxer generate go "$flow" --env "$envfile" --module example.org/overview --out out/go
./boxer generate kong "$flow" --env "$envfile" --out out/kong
./boxer build "$flow" --env "$envfile" --suite "$suite" --out out/build
```

- `out/go` 含可引用的 Go 套件、`go.mod` 與 `cmd/server`。單獨執行 `generate go` 不會編譯。
- `out/kong` 含 DB-less 設定 `kong.yaml` 和相依清單 `dependencies.yaml`。請先核對[外掛與環境](#kong-雙外掛)，產生設定不會套用到 Gateway。
- `build` 從 YAML 重新產生專案、執行 Go 測試並編譯，印出執行檔路徑與 SHA-256。可加 `--platform linux/amd64` 指定目標。傳入 `--suite` 才會先檢查指定的 Mock 案例。

**要實際呼叫上游時**，先複製環境檔為 `contracts/local.yaml`，把兩個 `.example.invalid` 位址換成已核准且能回應範例路徑的測試服務。在 `contracts` 執行下列指令。即使有傳入測試套件，啟動後的 HTTP 請求仍會連到真實服務。

```sh
./boxer serve "$flow" --env local.yaml --suite "$suite" --addr 127.0.0.1:8080
```

另開終端機執行 `curl -i http://127.0.0.1:8080/customers/C001/overview`，結果取決於上游資料。回到原終端機按 Ctrl+C 停止。

多端點可在選項前依序列出流程檔，或使用 `boxer.yaml` 的 `flows`、`env`、`suites`、`module` 欄位集中管理。靜態驗證只檢查契約與目標產生器。即使 [Mock 執行器](../../contracts/composition/README.md)能執行重試、快取或逐項處理，也要分別驗證輸出目標。遇到不支援的節點或欄位，請依診斷調整流程並重測。

## 共用 Editor

從專案根目錄另開終端機。準備 Go 1.23、Node.js 22（開發基線為 22.23.1）與 npm。使用 `frontend/b1` 自己的鎖定檔。先建置離線引擎，再打包前端。

```sh
(
  cd frontend/b1 || exit 1
  npm ci && sh engine/build.sh && npm run build
) && (
  cd contracts || exit 1
  go run ./cmd/boxer editor ../docs/composition/examples/composition.yaml \
    --dist ../frontend/b1/dist --addr 127.0.0.1:8787
)
```

建置成功後開啟終端機印出的 [本機網址](http://127.0.0.1:8787/)。開發時也可在完成 WASM 建置後於 `frontend/b1` 執行 `npm run dev`，使用 Vite 顯示的網址。

1. 切到 **Split**，選取 `compose`，對照畫布與 YAML 中的 `.active == true`。
2. 開啟「環境與測資」，確認兩份 YAML 與範例一致。案例填入 `active-only`，按 **Run TestSuite**，核對 P001。清空案例名稱可驗整套測試。若曾固定 Mock，先解除 Pin 再測新資料。
3. 用 **jq Playground** 試算篩選式。「儲存草稿」只存到瀏覽器，從「命令」選「匯出 YAML」才會下載流程。環境與測資只保留在這次工作階段，請另存副本。

本機伺服器僅接受 loopback IP。開啟流程檔時，既有同來源草稿會優先載入，原檔不會被覆寫。若要保留舊稿並試另一份流程，可換連接埠。請使用去識別化資料。

若畫布可開但測試失敗，檢查 `dist/engine/` 下是否同時有 `boxer.wasm` 與 `worker.js`。缺檔時重跑 [WASM 建置](../../frontend/b1/engine/build.sh)與前端建置，再重啟 Editor。測試只使用 Mock，未開放 Live／Hybrid。

**從 Kong Manager 開啟時**，需另有[宿主整合](../../frontend/manager-integration/README.md)。獨立頁面切換來源只會模擬 Manager。實例草稿保留在頁面記憶體，重新整理前請先匯出。一般授權宿主允許修改既有聚合圖的 jq 與回應狀態碼。[本機 OSS 驗收環境](../../lab/oss/README.md) 另支援新增、修改與移除 If / Else、Switch 及 Merge，儲存前須預覽差異並確認。舊 plan 唯讀，無法安全回寫時請匯出。

## Kong 雙外掛

| 需求 | 選用外掛 | 使用邊界 |
|---|---|---|
| 組合多支 API 或加工代理流量 | [boxer](../../kong/plugins/boxer/README.md) | `aggregate` 限 GET 與 Route，略過原上游。`proxy` 可綁 Route 或 Service，支援 GET、POST、PUT、PATCH、DELETE |
| 只轉換 HTTP 請求或回應本文 | [boxer-jq](../../kong/plugins/boxer-jq/README.md) | 可單獨安裝，依媒體類型及回應狀態等條件套用 jq，不執行組合圖 |

客戶概覽的 `dependencies.yaml` 只列出 `boxer` 和兩個服務。環境檔的 `kong.plugins.jq` 不會自動把圖內的 `compose` 移給另一個外掛。若要委派 HTTP 本文，依[委派範例](../jq-delegation.md)準備 `contracts/delegation.yaml`，在 `contracts` 另行驗證並匯出。

```sh
go run ./cmd/boxer-jq-config validate < delegation.yaml
go run ./cmd/boxer-jq-config export < delegation.yaml
```

上機前核對 `BOXER_AGGREGATE_SERVICES` 與服務來源、外掛版本、執行順序及每個方向的轉換次數。兩個外掛都需核對 Linux 映像中的 ngx.pipe、prlimit、LuaJIT、libseccomp 與 libjq ABI。現有 Linux Kong Gateway 3.10.0.0 的紀錄不能推論其他映像或企業版 jq 相容。請依[共同驗收](validation.md)另測實際流量，包含原上游呼叫次數與回應差異。
