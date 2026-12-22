# Boxer 文件索引

[English](README.en.md) · [繁體中文首頁](../README.zh-TW.md)

初次使用請從[客戶概覽](guides/quickstart.md)開始。要判斷某項設定能否部署，先查[目標能力](requirements/capabilities.md)，再查[已驗證環境](tracking/handoff/README.md)。

## 先看手上的檔案

| 手上的資料 | 操作入口 | 下一步 |
|---|---|---|
| `boxer/v1` YAML | [Low-code 圖解](guides/editor.md) | [CLI 驗證與產碼](guides/quickstart.md) |
| 既有 Kong 外掛實例 | [Manager 轉接程式](../frontend/manager-integration/README.md) | [確認可寫範圍](architecture/management-api.md) |
| Gateway IR v1.0 JSON | [IR 畫布](../frontend/README.md) | [獨立模板與遷移限制](../codegen/README.md) |

## 操作指南

- [建立與測試流程](guides/quickstart.md) · [使用 Editor](guides/editor.md) · [本機 Manager 驗收](../lab/oss/README.md)
- [安裝、升級與移除](guides/installation.md) · [HTTP 本文委派](guides/jq-delegation.md)
- [離線映像](../kong/distribution/README.md) · [Helm 部署](../charts/boxer/README.md) · [故障復原](../charts/boxer/RECOVERY.md)
- [驗收工具](../lab/README.md) · [候選工件與簽章](../scripts/distribution/README.md)

## 需求與架構

| 主題 | 文件 |
|---|---|
| 產品與品質 | [範圍與需求](requirements/scope.md) · [驗收矩陣](requirements/validation.md) |
| 流程設計 | [系統架構圖](architecture/overview.md) · [Composition 契約](architecture/composition.md) · [範例](composition/examples/) |
| 程式介面 | [模組、Go 版本與格式](architecture/interfaces.md) · [Gateway IR](architecture/gateway-ir.md) · [管理 API](architecture/management-api.md) |
| 技術選擇 | [架構決策](architecture/adr/README.md) · [jq 相容性](research/jq.md) · [相依與授權](research/dependencies.md) |

[回到專案](../README.zh-TW.md) · [名詞表](../GLOSSARY.md) · [交接與待辦](tracking/handoff/README.md) · [歷史紀錄](tracking/devlog/README.md)
