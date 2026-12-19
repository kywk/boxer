# B3 代理與追加 API

在根目錄執行 `sh lab/b3/gateway/run.sh`。需 yq 4、Docker 與本機 kong/kong-gateway:3.10.0.0。容器斷網、不發布埠，只掛載 boxer 外掛與測試資料。見 [安裝說明](../../../kong/plugins/boxer/README.md)。

POST /orders/TW 先由 jq 移除 extra，再透過 service_request 送出。上游回 201，從回應取出 SKU 查價，依地區查稅，合併成收據。測試亦移除前處理，比對原始本文，驗證 status 省略、0 與覆寫，以及 GET 併發上限 1、2。設定負例、執行結果與 mock 計數見 [證據](evidence.txt)。

## 原生代理驗證

本次以 Kong Enterprise 3.10.0.0 DB-less 執行。mock 要求原上游收到
`?native=1` 與 X-Forwarded-For，並拒收 Authorization、Cookie、X-API-Key。
兩筆 wrong binding 依序將 orders 改綁 catalog 的埠、將 Route 改成 GET 與 POST，
皆要求 500 BOXER_INVALID_CONFIG。再將外掛移至 Service，確認 POST /other 與
GET /orders/TW 原樣通過、POST /orders/TW 仍可合併，最後確認直接聚合設定回 400。

此映像的 response 階段可用 ngx.pipe。取 SKU 和合併收據均使用 jq_single 與
worker.lua。若其他映像無法啟動隔離程序，會回 502 BOXER_MAPPING，應阻止該映像
上線，改用已通過本測試的映像。原上游此時可能已寫入，請勿自動重送 POST。

## CLI 核對

`project/` 為測試輸入，`kong.yaml` 與 `dependencies.yaml` 為相鄰 cli 的
`generate kong` 實際輸出。原始 cli 缺少 Flow.Upstream、TimeoutMS、MaxCalls、
MaxConcurrent 與 gogen.WriteProject。本次以 Go overlay 讀取 gateway 契約與
Go 產生器，保留 cli 的 cmd/boxer 和 konggen。未修改相鄰 worktree。
產出的 kong.yaml 以 yq 轉 JSON、jq -S 排序後與原 fixture 無差異，實測使用產出檔。

在 gateway 根目錄以 zsh 重現，generated 須為尚未建立的輸出目錄。

```sh
d=$PWD/lab/b3/gateway
go -C ../cli/contracts run -mod=readonly -overlay=<(python3 -c '
import json, pathlib
src = pathlib.Path("contracts/composition")
files = [*src.glob("*.go"), src / "gogen/generate.go"]
print(json.dumps({"Replace": {
    str((pathlib.Path("../cli") / f).resolve()): str(f.resolve())
    for f in files if not f.name.endswith("_test.go")
}}))') ./cmd/boxer generate kong "$d/project" --out "$d/generated"
diff "$d/kong.yaml" "$d/generated/kong.yaml"
diff "$d/dependencies.yaml" "$d/generated/dependencies.yaml"
```
