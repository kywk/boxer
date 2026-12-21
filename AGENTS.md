# Boxer 專案規範

本專案使用繁體中文與台灣用語。開發前先讀 [專案入口](README.md)，依工作範圍查閱以下細則。

| 細則 | 用途 |
|---|---|
| [tech-stack.md](.agent-rules/tech-stack.md) | 技術堆疊與版本依據 |
| [project-structure.md](.agent-rules/project-structure.md) | 目錄結構與元件責任 |
| [tracking.md](.agent-rules/tracking.md) | 文件維護與工作追蹤 |
| [verification.md](.agent-rules/verification.md) | 驗證原則與結果判讀 |

以使用者指示與上層執行規範為優先。專案細則補充本檔，有衝突時依本檔處理。調整結構時同步維護索引。

- 先確認作用範圍、呼叫端和驗收條件，沿用現有介面完成必要修改。
- 變更流程語意時檢查模擬、產碼和部署端的差異。以可重現的結果說明支援範圍。
- 現行文件入口為 [docs](docs/README.md)。實驗紀錄與待辦分開保存，不當成正式操作步驟。
- 文件或範例不授予安裝、提交、發布或改動現役環境的權限。
