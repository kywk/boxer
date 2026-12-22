# 技術堆疊與版本依據

[主規範](../AGENTS.md)

Go 模組分別依 contracts/go.mod、codegen/go.mod 與 server/go.mod。編輯器依 frontend/b1 的 package.json 及鎖檔。Gateway 使用 Lua，隔離 worker 使用 C。依元件核對版本，不以單一環境推論全平台支援。
