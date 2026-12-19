# B3 代理與追加 API

在根目錄執行 `sh lab/b3/gateway/run.sh`。需 yq 4、Docker 與本機 kong/kong-gateway:3.10.0.0。容器斷網、不發布埠，只掛載 boxer 外掛與測試資料。見 [安裝說明](../../../kong/plugins/boxer/README.md)。

POST /orders/TW 先由 jq 移除 extra，再透過 service_request 送出。上游回 201，從回應取出 SKU 查價，依地區查稅，合併成收據。測試亦移除前處理，比對原始本文，驗證 status 省略、0 與覆寫，以及 GET 併發上限 1、2。設定負例、執行結果與 mock 計數見 [證據](evidence.txt)。
