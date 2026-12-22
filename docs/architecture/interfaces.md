# 模組與資料格式

[English](interfaces.en.md)

先依輸入格式選擇工具。每種格式有自己的驗證器，不能直接更換副檔名匯入。

| 輸入 | 編輯與驗證 | 輸出與用途 |
|---|---|---|
| [Composition YAML](composition.md) | [frontend/b1](../../frontend/b1/README.md)、[contracts](../../contracts/README.md) | Go 專案或 Kong 宣告式設定與相依清單 |
| [Gateway IR JSON](gateway-ir.md) | [frontend/src](../../frontend/README.md)、[codegen](../../codegen/README.md) | 依 IR 產生程式碼 |
| `config.plan` 與 `plan_hash` | [執行計畫](../../contracts/README.md)、[伺服器測試](../../server/testing.md) | 以原始 JSON 字串核對摘要與版本 |
| HTTP 本文委派 YAML | [boxer-jq-config](../guides/jq-delegation.md) | Route 的單一外掛設定 |

## 依模組選擇 Go 版本

| 模組 | go.mod 宣告 | 工作範圍 |
|---|---|---|
| [contracts](../../contracts/go.mod) | 1.23 | CLI、WASM 引擎與 Composition 產生器 |
| [codegen](../../codegen/go.mod) | 1.26.1 | Gateway IR 產碼與遷移 |
| [server](../../server/go.mod) | 1.27 | 身分驗證、授權、草稿與部署作業 |

## 服務邊界

- [Manager 轉接程式](../../frontend/manager-integration/README.md)提供指定實例入口。管理服務負責[身分驗證](../../server/auth.md)、工作區授權、草稿與[受管發布](management-api.md)。
- [Kong 外掛](../../kong/README.md)載入已產生的設定，依服務白名單呼叫上游。[worker](../../worker/README.md)負責受限的 jq 計算。兩者在同一節點執行。
- [發行腳本](../../scripts/composition/release.sh)封裝產物。[映像組裝](../../kong/distribution/README.md)與 [Chart](../../charts/boxer/README.md)負責部署。[lab](../../lab/README.md)提供驗收工具。
