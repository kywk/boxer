# Boxer

[English](README.md) · **繁體中文** · [文件索引](docs/README.md)
Boxer 讓你用 YAML 或視覺化編輯器定義一支 API，串接多個服務、依條件選擇資料，再用 jq 組成回應。同一份 `boxer/v1` 流程可產生 Go 服務或 Kong 設定。兩個目標的支援範圍見[能力表](docs/requirements/capabilities.md)。

## 在畫布組合兩支 API

收到 `GET /customers/C001/overview` 時，`customer` 和 `policies` 分別查詢客戶與保單。選取紫色的 `compose`，右側就能看到兩個輸入來源。用 jq 篩出有效保單，再把結果交給綠色的 `result` 回傳。

![Boxer 畫布上兩個 HTTP 節點接入 compose，再由 result 回應](docs/images/flow.png)

[跟著截圖操作](docs/guides/editor.md) · [啟動離線 Editor](docs/guides/quickstart.md#共用-editor)

## 用 CLI 重現同一個結果

在隔離副本的專案根目錄使用 Go 1.23 執行下列命令。首次執行需取得 Go 相依套件。範例使用 Mock，不會連到客戶或保單服務。

```sh
cd contracts
d=../docs/composition/examples
go run ./cmd/boxer simulate "$d/composition.yaml" --env "$d/environment.yaml" --suite "$d/tests.yaml" --case active-only
```

預期 HTTP 200，客戶 Alice 的兩張保單只留下有效的 P001。接著可在[快速入門](docs/guides/quickstart.md)驗證呼叫次數、調整條件並產生部署檔。

## 選擇使用方式

| 需求 | 從這裡開始 |
|---|---|
| 在畫布編輯 If / Else、Switch 和 Merge | [Editor 操作](docs/guides/editor.md) |
| 在本機 Kong Manager 修改實例並測試流量 | [Docker 驗收環境](lab/oss/README.md) |
| 在既有 Kong 安裝外掛 | [tar、LuaRocks 與 worker](docs/guides/installation.md) |
| 建立固定版本映像或部署 Kubernetes | [OCI 組裝](kong/distribution/README.md) · [Helm](charts/boxer/README.md) |
| 管理共用草稿、預覽與發布 | [管理 API](docs/architecture/management-api.md) |

`boxer` 可獨立打包。相容的 Kong 節點可沿用原映像，需提供 Lua 模組、符合平台的 jq worker 與執行權限。只轉換 HTTP 本文可另外選用 `boxer-jq`。目前提供內部候選建置，尚未公開發行。

[文件索引](docs/README.md) · [架構圖](docs/architecture/overview.md) · [名詞表](GLOSSARY.md) · [開發規範](AGENTS.md)
