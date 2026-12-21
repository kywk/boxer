# 發行相依與授權檢查

建立候選版時，從同一份來源和實際工件產生相依清單。下表列出核對起點。

| 工件 | 版本與來源依據 |
|---|---|
| CLI、WASM、產生的 Go 服務 | [contracts](../../contracts/go.mod)、[產碼模板](../../contracts/composition/gogen/go.mod.tmpl)及各自 go.sum |
| 管理服務與 IR 工具 | [server](../../server/go.mod)、[codegen](../../codegen/go.mod) |
| Editor、IR 前端 | [Editor lockfile](../../frontend/b1/package-lock.json)、[前端 lockfile](../../frontend/package-lock.json)、內含字型與圖像 |
| Linux worker | [建置腳本](../../worker/build.sh)及 [NOTICE](../../worker/NOTICE)，核對靜態連結函式庫與對應原始碼 |
| Kong 與 Manager | 每個基底映像摘要、版本、GUI 素材及再散布條件，分開審查 OSS 與企業版 |

[授權決策](../architecture/adr/0016-open-monorepo.md)記錄專案方向。公開散布前須補齊專案授權檔與聲明、各平台 SBOM、掃描與來源證明，依[收件規格](../../scripts/distribution/README.md)核對簽章和測試報告。
