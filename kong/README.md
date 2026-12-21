# Boxer Kong 外掛

`boxer` 在 Gateway 執行 aggregate 或 proxy 圖。`boxer-jq` 是選配的 HTTP 本文轉換外掛，另行安裝與設定。

1. 核對目標 Kong 版本、Linux 架構與套件摘要。選擇 tar 或 LuaRock 安裝至獨立目錄，保留現有 Lua 搜尋路徑及已啟用外掛，加入 boxer。
2. 唯讀掛載相容的 worker。設定 `BOXER_JQ_WORKER` 絕對路徑及 `BOXER_AGGREGATE_SERVICES` 服務對照，讓 Nginx 主程序保留兩個變數。
3. 以 Gateway 身分執行套件的 `check-kong.sh`，確認協定 1。DB-less 另以 `check-config.lua` 檢查將載入的 JSON。
4. 先在隔離節點核對 `GET /schemas/plugins/boxer`、Route 綁定與實際流量，再逐節點啟用。若預檢失敗請保留現役版本。

原始碼目錄的 `plugins/boxer/README.md` 說明圖設定。使用套件時請查閱隨附的外掛說明與版本資訊。
