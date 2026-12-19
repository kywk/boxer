# B3-02 HTTP 本文委派

依 [ADR 0017](adr/0017-jq-plugin-selection.md) 與[七欄驗收清單](jq-compatibility.md)，每份輸入只描述一個 HTTP Route 的有效設定。未委派時略過此命令。流程中間值、具名輸入及 Go 服務仍由原引擎處理。命令不讀取、搬移或執行 workflow 節點。

將下例存成 contracts/delegation.yaml。範例假設已驗證社群外掛的獨立 HTTP/1.1 Route。部署時須以該環境的實際盤點取代範例。

```yaml
environment:
  target: boxer-jq
  version: 0.1.0
  installed: {boxer-jq: 0.1.0}
  existing: []
  capabilities:
    boxer-jq:
      version: 0.1.0
      verified_bodies: [request, response]
      fields: [request_jq_program, response_jq_program, request_if_media_type,
               response_if_media_type, response_if_status_code,
               request_jq_program_options, response_jq_program_options]
config:
  request_jq_program: '.trace += ["req"]'
  response_jq_program: '.trace += ["res"]'
```

在 contracts 目錄執行以下命令。驗證成功時無輸出，匯出成功時 stdout 只有一個可放入 Route plugins 陣列的物件。錯誤會寫入 stderr 並以非零狀態結束。

```sh
go run ./cmd/boxer-jq-config validate < delegation.yaml
go run ./cmd/boxer-jq-config export < delegation.yaml
```

- 社群指定 `boxer-jq`，企業指定 `jq`。兩者共存仍只選 target。version 必須與 installed 和 capabilities 的選定項完全一致，缺件時停止。不要沿用另一個外掛的能力清單。
- 發布端應先盤點同一路由生效的全域、Service、Route、Consumer 實例及 workflow 本文轉換，將已處理的方向列入 existing，例如 `[request]`。即使不同外掛或條件也保守拒絕同方向委派。確認沒有才填空陣列。命令不查詢 Kong，無法偵測漏報。
- fields 列出已驗證的 config 欄位。列入 options 表示已確認該欄使用的布林選項。verified_bodies 只列出已確認程式語意、預設值、順序、緩衝、資料可見性與轉換次數的方向。變更版本、綁定、協定或外掛組合後重新驗證。
- Go 介面為 `konggen.CompileHTTPDelegation`，輸入 `HTTPDelegation`，config 採 yaml.v3 解碼型別。至少指定一個方向的程式。保留欄位值、陣列順序、明確的 false 和省略欄位，不保留 YAML 排版。gojq 僅預檢語法，另對社群套用 schema 的受限字詞及長度檢查。仍須以目標引擎驗收。

## 驗證範圍

在儲存庫根目錄執行 `sh kong/tests/boxer-jq/run.sh`。主機需有 Go、contracts 模組相依套件、Docker 及本機映像檔 `kong/kong-gateway:3.10.0.0`。

腳本以[雙向委派範例](../kong/tests/boxer-jq/delegation.yaml)執行 `boxer-jq-config export`，將完整 YAML 外掛物件送入無外部網路的容器，直接放進 `dual` 路由的 `plugins` 陣列。測試送出 `{"trace":[]}`，確認上游只收到一次請求，本文為 `{"trace":["req"]}`，且用戶端收到 `{"trace":["req","res"]}`，驗證 boxer-jq 0.1.0 在請求與回應階段各執行一次。

企業 jq、共存與 workflow 排序均未實機驗證。Go 測試中的企業選擇只使用合成資料。
