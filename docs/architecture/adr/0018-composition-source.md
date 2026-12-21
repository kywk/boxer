# 以版本化 YAML 定義組合流程，Kong 使用執行所需的欄位

以一份 Boxer YAML 作為使用者維護的流程來源，採用 apiVersion、kind、metadata 與 spec，沿用 Datakit 的節點名稱及具名引用概念。選配的 editor 區塊隨檔保存畫布配置，部署時移除。內部模型由工具產生，Kong 設定保留可讀的執行欄位，讓使用者能直接撰寫，實際多型節點結構須經 Kong Schema 驗證。

每份 Composition 描述一項 API 操作。CLI 必須能獨立完成驗證、測試、模擬與產生 Kong 設定或 Go 程式，並支援專案建置、啟動服務及開啟編輯器。多份 Composition 可合併產生一個 Go Server。
