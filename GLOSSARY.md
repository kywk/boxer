# Boxer 名詞表

[English](GLOSSARY.en.md)

| 名稱 | 在 Boxer 中的意思 |
|---|---|
| Composition | 描述端點、節點及資料相依的 YAML 來源 |
| Environment | 將流程中的邏輯服務名稱對應到部署環境 |
| TestSuite | 一組請求、模擬上游與預期回應 |
| aggregate | 由 Boxer 組合結果並直接回應，略過 Route 原上游 |
| proxy | 加工代理請求或回應，保留原上游轉送 |
| worker | 在 Gateway 節點隔離執行 jq 的子程序。Editor 的 Web Worker 在瀏覽器執行 WASM |
| 實例 | 已套用到特定範圍的 Kong 外掛設定，以 UUID 識別 |
| 草稿與修訂版 | 草稿可依 ETag 更新，修訂版保留不可變的來源快照 |
| 部署作業 | 追蹤一份已確認的預覽從送出到逐節點查證的過程 |

參閱[格式與模組](docs/architecture/interfaces.md)及[編輯操作](docs/guides/editor.md)。
