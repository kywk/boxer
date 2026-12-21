# B2 Kong 聚合回歸

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../../../README.md)。

在根目錄執行 `sh lab/b2/gateway/run.sh`，可另傳 sandbox kong.yaml 路徑。需要 yq 4、Docker 與本機 Kong Gateway 3.10.0.0 映像。容器斷網、不發布埠、唯讀掛載。

沿用 B2 客戶與保單資料，將欄位型別與客戶識別碼檢查移到範例 jq。測試先拒絕未核准的 sandbox URL，再以核准的 loopback 綁定載入無 Service 路由。加掛計數用原上游後，驗證越權設定、危險路徑、受限 jq、標頭、兩次 GET 重疊、結果與原上游零次呼叫。見 [證據](../../../../../../lab/b2/gateway/evidence.txt)。

[安裝與安全邊界](../../../../../../kong/plugins/boxer/README.md) 及 [B3 代理流程](../../b3/gateway/README.md)。
