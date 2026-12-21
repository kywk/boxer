# Boxer API 組合編輯器

用同一份 Boxer YAML 描述 API 如何呼叫服務、用 jq 整理資料並回應。可先在本機用 Mock 測試，再依目標產生 Go 專案或 Kong 設定。目前為整合試用基線，跨目標一致性與實機相容性仍待驗收。

**[快速上手](docs/composition/quickstart.md)** · [文件與決策索引](docs/composition.md) · [系統規格](docs/composition/spec-design.md) · [架構圖](docs/composition/architecture.md) · [批次計畫](docs/composition/implementation-plan.md) · [任務分工](docs/composition/tasks.md) · [交付進度](docs/composition/delivery.md)

[穩定化交付紀錄](docs/composition/stabilization/delivery.md)涵蓋 R0–R4。升級前請用原始 YAML 重新驗證 Kong 目標，尤其是[流程錯誤處理、Call 本文輸入與重複路徑參數](docs/composition/stabilization/capabilities.md)。

**Boxer 獨立發行試用版**　[安裝方式與規格](docs/composition/distribution/spec-design.md) · [架構流程圖](docs/composition/distribution/architecture.md) · [F0–F8 進度](docs/composition/distribution/delivery.md)。已有 [Kong OSS 安裝範例](docs/composition/distribution/packaging.md)、[離線映像建置](kong/distribution/README.md) 與 [Helm Chart](charts/boxer/README.md)。正式支援範圍仍待放行。

## 先跑一次客戶概覽

準備 Go 1.23 與模組相依套件，從專案根目錄執行。此案例不需 Kong、管理服務或真實上游。

```sh
(
  cd contracts || exit 1
  d=../docs/composition/examples
  go run ./cmd/boxer test "$d/composition.yaml" --env "$d/environment.yaml" --suite "$d/tests.yaml"
)
```

看到 `1 mock cases passed` 後，依用途選擇下一步。

- [獨立 CLI](docs/composition/quickstart.md#獨立-cli) 可驗證兩個目標、模擬案例、產生設定或建置 Go 服務。
- [共用 Editor](docs/composition/quickstart.md#共用-editor) 使用 `frontend/b1`。先建置 WASM，再開啟畫布與離線測試。
- [Kong 雙外掛](docs/composition/quickstart.md#kong-雙外掛) 中，`boxer` 執行組合流程，`boxer-jq` 可獨立轉換 HTTP 本文。

## 舊版受管模式（D0–D6）

平台管理員在 Kong 節點安裝一次共用 Lua 外掛。工作區開發人員在獨立的 Boxer 編輯器選取端點、組裝已核准的 API 並模擬回應。發布人員確認差異後將計畫綁到指定 Route。線上流量由 Kong 執行，管理服務離線時仍可使用已生效的版本。

**目前適用隔離試用。** [交付紀錄與未驗收項目](docs/delivery.md) · [部署與設定](docs/deployment.md) · [復原手冊](lab/RECOVERY.md)

### 在本機試用舊版受管模式

先備妥[測試環境](docs/deployment.md)，於根目錄執行下列指令。

```sh
(cd frontend && npm ci && npm run build)
BOXER_LAB_PORT=19471 BOXER_LAB_WEB="$PWD/frontend/dist" python3 -B lab/managed.py --hold
```

看到 Managed lab ready 後開啟 [Boxer](http://127.0.0.1:19471/)，選 Overview，輸入 C001 執行模擬。回到終端按 Enter 可結束並清除實驗資料。

### 受管模式文件

- [系統規格](docs/spec-design.md) · [架構流程圖](docs/architecture.md) · [分工與進度](docs/implementation-plan.md) · [驗收案例](docs/validation.md)
- [編輯器](docs/editor-spec.md) · [管理服務](docs/control-plane-spec.md) · [登入與角色](server/auth.md) · [測試案例](server/testing.md)
- [執行規格](docs/runtime-spec.md) · [計畫格式](docs/program-contract.md) · [Go 契約](contracts/README.md) · [外掛安裝](kong/README.md)
- [領域名詞](GLOSSARY.md) · [決策](docs/adr/) · [整合測試](lab/README.md)

## 舊版獨立匯出

開啟 `/?prototype` 使用原型。舊版 [IR v1](docs/ir-spec.md) 的匯出能力與限制見 [Codegen](codegen/README.md)。產出的 Lua 範例需獨立封裝，受管模式直接使用共用外掛。

### 前端編輯器

```bash
cd frontend
npm ci
npm run dev
# → http://localhost:5173/?prototype
```

### Codegen Service（搭配前端使用）

```bash
cd codegen
go run ./cmd/main.go serve
# → http://localhost:8080
# 前端 vite dev server 自動 proxy /api/codegen 到此服務
```

啟動後在前端編輯器中點擊 **⚙ Go** 或 **⚙ Lua** 即可生成程式碼並下載。

### Codegen CLI（獨立使用）

```bash
cd codegen

# IR → Go handler
go run ./cmd/main.go -input testdata/flow-user-profile.json -target golang -output handler.go

# IR → Lua 模組 + kong.yaml 範例
go run ./cmd/main.go -input testdata/flow-user-profile.json -target kong -output handler.lua -deck
# → handler.lua + kong.yaml（需補齊外掛入口、安裝包及環境設定後另行驗證）
```

### Demo Server（E2E 驗證）

```bash
cd codegen
go run ./demo -input testdata/flow-user-profile.json -mock testdata/mock-user-vip.json
curl "http://localhost:9090/api/user/?userId=42"
```

## 節點類型（IR v1 設計）

下表列出格式可表達的功能。原型在不同目標的執行支援度有差異，詳見[執行規格](docs/runtime-spec.md)。

| 節點 | 用途 | Handle |
|------|------|--------|
| **HTTP Call** | 呼叫上游服務（支援 retry / fallback） | 1 in → 1 out |
| **Condition** | 布林分支（if/else） | 1 in → true/false out |
| **Switch** | 多路分支（switch/case） | 1 in → case:0, case:1, ..., default out |
| **Transform** | JSONata 資料轉換 | 1 in → 1 out |
| **Fork** | 並行分支起點（all/race/allSettled） | 1 in → N out |
| **Join** | 並行分支合併（merge/array/custom） | N in → 1 out |
| **Sub-Flow** | 引用其他流程（codegen 時 inline 展開） | 1 in → 1 out |
| **Response** | 回傳 HTTP response（終端節點） | 1 in → 無 |

## IR Schema

核心合約定義在 `frontend/src/ir/schema.ts`（Zod），Go 對應型別在 `codegen/ir/types.go`。

關鍵設計：
- **upstream** 為 object `{ name, provider, url? }`，支援 kong / k8s-service / url
- **http-call** 支援 retry（maxAttempts / backoff / delay）和 fallback（default-value / skip / error）
- **fork/join** 顯式表達並行語義，Go 用 `errgroup`，Lua 用 `ngx.thread`
- **sub-flow** codegen 時 inline 展開，不做 runtime resolve
- **switch** 支援多路分支，`sourceHandle` 為 `case:N` 或 `default`

## 設計決策

現行決策見 [ADR](docs/adr/)，初期方案保留於[歷史設計文件](docs/history/2016-04-05-init/spec-design.md)。

## License

全專案（含管理服務）預定採用 Apache License 2.0。待完成既有程式與相依套件的授權檢查後再加入正式授權文件。
