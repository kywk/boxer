# Boxer 驗收環境

使用隔離副本及合成資料，將測試產物、快取、資料庫與 Docker 暫存放在 `~/workspace/tests/boxer/` 下。依目的選一個入口。

| 目的 | 操作 | 驗收重點 |
|---|---|---|
| 檢查 YAML | [CLI 與 WASM](../docs/guides/quickstart.md) | 比對預期本文與呼叫次數 |
| 手動驗收 Manager | [oss](oss/README.md) | 修改指定實例，核對實際代理回應並復原 |
| 驗證安裝及跨目標結果 | [distribution](distribution/README.md) | tar、rock、worker 預檢與真實流量 |
| 管理服務 | [伺服器驗證](../server/testing.md) | 獨立 PostgreSQL、授權、並發與部署查證 |

發行判定依[驗收矩陣](../docs/requirements/validation.md)，僅記錄實際執行的環境與結果。

## 工作區模擬

在具備前端相依與管理服務建置環境的隔離副本執行以下命令。等待 Managed lab ready 後，開啟[工作區](http://127.0.0.1:19471/)，選 Overview，輸入 C001 執行模擬。按 Enter 結束。

```sh
(cd frontend && npm ci && npm run build)
BOXER_LAB_PORT=19471 BOXER_LAB_WEB="$PWD/frontend/dist" python3 -B lab/managed.py --hold
```
