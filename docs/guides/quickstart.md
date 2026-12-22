# 用 Boxer 組合客戶概覽 API

[English](quickstart.en.md)

從隔離副本的專案根目錄開始，先用 Mock 查詢客戶 C001 和兩張保單，再用 jq 只留下有效保單。可直接跑 CLI，或跳到[共用 Editor](#共用-editor)操作畫布。兩條本機路徑都不需要 Kong 或 Boxer 管理服務。

## 獨立 CLI

準備 Go 1.23，首次建置需能取得 [Go 模組](../../contracts/go.mod)。以下指令使用同一個終端機，先進入 `contracts`。三份輸入分別是[流程](../composition/examples/composition.yaml)、[服務位址](../composition/examples/environment.yaml)與[測試資料及預期結果](../composition/examples/tests.yaml)。

```sh
cd contracts
d=../docs/composition/examples
flow="$d/composition.yaml"
envfile="$d/environment.yaml"
suite="$d/tests.yaml"
mkdir -p "$HOME/workspace/tests/boxer"
run=$(mktemp -d "$HOME/workspace/tests/boxer/cli.XXXXXX")
export TMPDIR="$run" GOCACHE="$run/cache"
go build -o "$run/boxer" ./cmd/boxer

"$run/boxer" validate "$flow" --env "$envfile" --target go
"$run/boxer" validate "$flow" --env "$envfile" --target kong
"$run/boxer" simulate "$flow" --env "$envfile" --suite "$suite" --case active-only
"$run/boxer" test "$flow" --env "$envfile" --suite "$suite"
```

兩次驗證應各顯示 `static validation passed`。模擬會將呼叫次數寫到標準錯誤，標準輸出是 HTTP 200 的 JSON 回應，其中本文如下。

```json
{"activePolicies":["P001"],"id":"C001","name":"Alice"}
```

`test` 另核對兩支 API 的方法、路徑與各一次呼叫，以及回應狀態、標頭和本文。預期看到 `1 mock cases passed`。可在測資副本把預期保單改成 P002，再執行測試確認能抓出差異。

### 重新驗證既有流程

Kong 產生器會以結束碼 4 拒絕下列情況。先處理診斷，再重新產碼。

- 流程使用 `spec.onError.jq`。Kong 無法保留此處理器，請選擇支援的目標，保留設計稿。
- GET Call 的輸入鍵未對應完整路徑區段。若需要 HTTP 本文，請另選支援的目標。路徑為 `/items/{body}` 時可使用同名參數。
- 端點或單一 Call 路徑重複使用同名參數，例如 `/items/{id}/{id}`。請分開命名並調整引用。不同路徑各使用一次 `{id}` 仍有效。

請以原始 YAML 執行上方驗證。詳見[能力案例](../requirements/capabilities.md)。

### 選擇輸出

沿用上面的目錄和變數。每個 `--out` 都要指定尚未存在的新目錄，路徑不可經過符號連結。重跑時請換目錄名稱。

```sh
"$run/boxer" generate go "$flow" --env "$envfile" --module example.org/overview --out "$run"/out/go
"$run/boxer" generate kong "$flow" --env "$envfile" --out "$run"/out/kong
"$run/boxer" build "$flow" --env "$envfile" --suite "$suite" --out "$run"/out/build
```

- `out/go` 含可引用的 Go 套件、`go.mod` 與 `cmd/server`。單獨執行 `generate go` 不會編譯。
- `out/kong` 含 DB-less 設定 `kong.yaml` 和相依清單 `dependencies.yaml`。請先核對[外掛與環境](#kong-雙外掛)，產生設定不會套用到 Gateway。
- `build` 從 YAML 重新產生專案、執行 Go 測試並編譯，印出執行檔路徑與 SHA-256。可加 `--platform linux/amd64` 指定目標。傳入 `--suite` 才會先檢查指定的 Mock 案例。

**要實際呼叫上游時**，先複製環境檔為 `contracts/local.yaml`，把兩個 `.example.invalid` 位址換成已核准且能回應範例路徑的測試服務。在 `contracts` 執行下列指令。即使有傳入測試套件，啟動後的 HTTP 請求仍會連到真實服務。

```sh
"$run/boxer" serve "$flow" --env local.yaml --suite "$suite" --addr 127.0.0.1:8080
```

另開終端機執行 `curl -i http://127.0.0.1:8080/customers/C001/overview`，結果取決於上游資料。回到原終端機按 Ctrl+C 停止。

多端點可在選項前依序列出流程檔，或使用 `boxer.yaml` 的 `flows`、`env`、`suites`、`module` 欄位集中管理。靜態驗證只檢查契約與目標產生器。即使 [Mock 執行器](../../contracts/composition/README.md)能執行重試、快取或逐項處理，也要分別驗證輸出目標。遇到不支援的節點或欄位，請依診斷調整流程並重測。

## 共用 Editor

在隔離的專案副本根目錄，使用 Go 1.23、Node.js 22.23.1、npm 與 Python 3 建置獨立版。

```sh
cd frontend/b1
npm ci && npm run build:editor && python3 -m http.server 8787 --bind 127.0.0.1 --directory editor/dist
```

開啟 [Editor](http://127.0.0.1:8787/)，建立專案並匯入本頁三份 YAML。執行 **Run TestSuite**，確認 active-only 只回傳 P001。詳見[編輯與儲存](editor.md)。

## Kong 雙外掛

| 需求 | 選用外掛 | 使用邊界 |
|---|---|---|
| 組合多支 API 或加工代理流量 | [boxer](../../kong/plugins/boxer/README.md) | `aggregate` 限 GET 與 Route，略過原上游。`proxy` 可綁 Route 或 Service，支援 GET、POST、PUT、PATCH、DELETE |
| 只轉換 HTTP 請求或回應本文 | [boxer-jq](../../kong/plugins/boxer-jq/README.md) | 可單獨安裝，依媒體類型及回應狀態等條件套用 jq，不執行組合圖 |

客戶概覽的 `dependencies.yaml` 只列出 `boxer` 和兩個服務。環境檔的 `kong.plugins.jq` 不會自動把圖內的 `compose` 移給另一個外掛。若要委派 HTTP 本文，依[委派範例](jq-delegation.md)準備 `contracts/delegation.yaml`，在 `contracts` 另行驗證並匯出。

```sh
go run ./cmd/boxer-jq-config validate < delegation.yaml
go run ./cmd/boxer-jq-config export < delegation.yaml
```

上機前核對 `BOXER_AGGREGATE_SERVICES` 與服務來源、外掛版本、執行順序及每個方向的轉換次數。請依[安裝指南](installation.md)確認 worker，並依[驗收矩陣](../requirements/validation.md)核對實際流量。
