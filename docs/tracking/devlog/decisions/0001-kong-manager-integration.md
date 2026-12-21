# 地端 Kong Manager 搭配獨立 Boxer Editor

> 歷史設計。現行架構見 [系統架構](../../../architecture/overview.md)。

首版支援地端 Kong Gateway Enterprise 的 Traditional 與 Hybrid 模式，以 Kong Manager、Workspace 及 RBAC 管理資源與權限，排除 Konnect SaaS 與 DB-less 管理模式。為降低升級時維護客製版 Kong Manager 的成本，Boxer Editor 採獨立頁面，整合登入及工作區權限，優先從管理介面導入指定外掛實例。

## 待驗證

目標版本能否從實例頁直接開啟編輯器仍待實測。Kong Manager 的頁首與頁尾文字設定不足以證明可加入動態連結。
