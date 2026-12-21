# 原始外掛相依分析

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../README.md)。

## 開工時的觀察與缺口

下表是開工依據，正式支援清單須用同一候選版重新產生。版本 `0.7.0` 是提議值，尚未發布。既有 `0.6.0` 曾對應多個工作樹，不能只比對版號。

| 本機組合 | 已觀察結果 | 不能推論的範圍 |
|---|---|---|
| Linux arm64、原始 `kong:3.9.1`、掛載 Boxer tar 安裝目錄 | 封裝、校驗與解包成功。預檢缺 `/usr/local/kong/lib/libjq.so.1` | 單裝 Lua 套件仍無法交付完整 jq 能力 |
| 同版衍生映像、現行 LuaJIT worker | 本機 libjq 1.7.1 在隔離條件下編譯中斷。改用 1.6 並補 libonig 後預檢通過 | 未證明其他發行版的 1.7.1 都有問題，亦未證明 1.6 適合公開散布 |
| [OSS 驗收環境](../../../../lab/oss/README.md)、PostgreSQL | 流程分支、代理與受限回寫曾在本機運作 | 此映像包含整合程式，不能當成獨立套件通過的證據 |
| [舊版 3.10.0.0 紀錄](../composition/deployment.md)、Linux arm64、DB-less | 舊建置有單節點及回環流量驗證 | 未重驗本次來源、正式授權環境與 Hybrid |

現有 [release.sh](../../../../scripts/composition/release.sh) 能封裝外掛、CLI 和 UI。其外掛範本預設以 `kong/kong-gateway` 為基底，`KONG_EXPECTED_VERSION` 僅改版號。切換 OSS 時須另外指定基底並處理原生相依，參考 [Dockerfile.oss](../../../../kong/Dockerfile.oss)。下列 F1–F8 內容為目標契約，實作範圍及尚未通過的組合見[交付紀錄](delivery.md)。
