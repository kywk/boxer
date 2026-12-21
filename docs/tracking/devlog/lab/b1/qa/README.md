# B1 P0 隔離部署基線

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../../../README.md)。

2026-12-20（台灣時間 04:04），B0 基線 `43d3968`。P0 實機基線通過，企業授權及其他 Gateway 版本待驗。

## 重跑與啟停

在儲存庫根目錄執行，需 Python 3、本機 Docker 及已下載的映像。

```sh
python3 -B lab/b1/qa/deploy.py
python3 -B lab/b1/qa/deploy.py --hold
```

預設 `kong/kong-gateway:3.10.0.0`、`postgres:16.11-alpine`。可用 `--kong-image`、`--postgres-image` 指定其他本機映像。映像一律使用 `--pull=never`。若已有 `KONG_LICENSE_DATA`，可透過環境變數注入此次新 Kong 節點。

每次建立專用 bridge、資料庫、migration、Gateway 及上游容器，所有主機連接埠均綁定 loopback，資料庫無發布埠。bridge 具備向外連線能力，Lab 使用合成服務 DNS 並停用 Kong 匿名回報。終端的 `container` 事件提供當次埠及 ID，`instances` 提供工作區、Route 與外掛實例識別碼。Manager 與 Admin API 使用動態配置的對應埠。見 `ready` 後即可使用測試環境。

一般執行完成即清理。`--hold` 在驗證後保留此次環境，按 Enter 或 Ctrl+C 結束。失敗時亦依建立時取得的完整 ID 清理。若強制終止造成殘留，先以本次 `org.boxer.b1.qa` 標籤及完整 ID 核對所有權，再清理該次資源。

## 共用合成服務

三個業務端點由一個 OpenResty 容器提供，各自計數。資料對應 [B0 範例](../../../../../composition/examples/tests.yaml)。

| 容器內服務 | Gateway 路徑 | 行為 |
| --- | --- | --- |
| `customer-api:8080` | `/customers/C001` | Alice，約 40 ms 延遲 |
| `policy-api:8081` | `/customers/C001/policies` | P001 有效、P002 無效，約 10 ms 延遲 |
| `policy-api:8081` | `/retry` | 兩次 503、之後 200，回傳同一保單資料 |
| `original-upstream:8082` | `/b1/original` | 回傳客戶 ID、實收 method、URI、本文及 `X-B1-Marker` |
| `upstreams:8083` | 控制端直接呼叫 `GET /counts`、`POST /reset` | 分別取得、清空四個計數及重設 503 序列 |

`retry` 是 `policies` 呼叫的子計數。重設僅在流量停止時執行。Gateway 的三個 Service 均設 `retries=0`，以便逐次觀察 503。`/b1/a`、`/b1/b` 為兩個無 Service 的 `request-termination` 實例，使用不同固定回應供 P1～P5 接續實驗。

## 環境盤點

| 項目 | 結果 |
| --- | --- |
| Docker / Compose | OrbStack，CLI/daemon 29.8.2，daemon linux/arm64，Compose 5.5.0 |
| Kong 3.10 | 本機 Enterprise `kong/kong-gateway:3.10.0.0`（arm64）可啟動 Traditional；獨立 OSS 映像未取得 |
| Kong 3.11、3.13 或更新版本 | 本機未取得 OSS／Enterprise 映像，未驗證 |
| PostgreSQL | `16.11-alpine`（arm64）可啟動，Kong bootstrap 成功；原 Lab 的 `16-alpine` 標籤未取得 |
| 授權及 Manager | `KONG_LICENSE_DATA`、`KONG_LICENSE_PATH` 未設；Manager 根頁 HTTP 200 HTML |
| 工具鏈 | Python 3.13.14、curl 8.14.1、jq 1.8.2、Bash 5.3.20、OpenSSL 4.1.1 |
| Go / 前端 | 預設 Go 1.23.12，另有 Homebrew Go 1.27.5；Node 22.23.1、npm 10.9.8、pnpm 11.25.0，frontend 相依未安裝 |
| Lua / 其他 | 主機 LuaJIT 2.1.1795877850，容器 nginx 1.27.1、LuaJIT 2.1.0-20240815、cjson 2.1.0.11，主機 PATH 未找到 decK、Kong CLI、resty、luarocks |

## 2026-12-20 實測摘要

| 驗證 | 實際觀測 | 結果 |
| --- | --- | --- |
| 新 Kong 與專用 DB | Migration 成功，Admin HTTP 200，Kong 3.10.0.0、traditional_compatible | 通過 |
| Enterprise 能力 | `GET /licenses` 200，0 筆；`GET /workspaces` 200，新增工作區 403（授權），使用 default；jq schema 200 | 授權功能未驗證 |
| Manager 可達性 | HTTP 200，`text/html`，GUI 設定與本次 Admin API 對應 | 通過 |
| 兩個固定回應實例 | 寫入與讀回一致，具有不同 ID，各回 200（fixture a、b），四項計數均維持 0 | 通過 |
| 原上游、合成服務 | POST 200，method、URI、本文及標頭符合，原上游恰好 1 次；客戶、保單各 1 次，回應與 B0 測資一致 | 通過 |
| 503 序列 | `503,503,200,200`，policies=4、retry=4、original=0、customer=0 | 通過 |
| 503 重設 | 重設後首筆 503、attempt=1；最後四個計數為 0 | 通過 |
| 清理 | 四個新建容器與專用網路均成功清理；退出碼 0 | 通過 |

首次使用 `--internal` 網路時無法發布埠，改為專用 bridge。第二次直接探測遇到路由尚未就緒，改為等候無 Service 的實例回應。成功批次在實例 A 就緒前有 9 次 503（約 4 秒），期間上游計數皆為 0。兩次失敗的資源也已清理。

未驗證項目為 OSS 與其他版本、有效授權下的工作區隔離、Manager 實例編輯及儲存、正式 jq 委派、Boxer 新版生命週期。這些由 P1～P5 依各卡實驗補齊。
