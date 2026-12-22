# 目錄結構與元件責任

[主規範](../AGENTS.md)

contracts 定義 DSL、模擬及生成器。frontend 提供畫布與 Manager 入口，server 負責管理端。kong、worker 處理線上請求。scripts、charts、lab 分別負責封裝、部署及驗收。

```text
./
├── .agent-rules/
│   ├── project-structure.md  # 目錄結構與元件責任
│   ├── tech-stack.md  # 技術堆疊與版本依據
│   ├── tracking.md  # 文件維護與工作追蹤
│   └── verification.md  # 驗證原則與結果判讀
├── README.md  # 英文首頁
├── README.zh-TW.md  # 繁體中文首頁
├── docs/
│   ├── README.md  # 繁體中文索引
│   ├── README.en.md  # 英文索引
│   ├── images/  # 操作指南共用的介面截圖
│   ├── architecture/  # 系統架構、契約與流程圖
│   │   └── adr/  # 架構決策與適用範圍
│   ├── composition/  # 程式引用的範例資源
│   │   └── examples/  # CLI、測試與打包共用的 YAML 範例
│   ├── guides/  # 安裝、使用、部署與驗收指南
│   ├── requirements/  # 產品需求與支援範圍
│   ├── research/  # 技術研究與相容性分析
│   └── tracking/  # 專案追蹤主目錄（日誌、交接）
│       ├── devlog/  # 歷次開發與驗證紀錄
│       └── handoff/  # 目前交接及待辦
└── AGENTS.md  # Boxer 專案規範與細則索引
```
