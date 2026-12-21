# 0023　獨立交付 Boxer 外掛，提供可選的整合映像與管理入口

2026-12-21 採納產品方向。延續 [0016](0016-open-monorepo.md)、[0018](0018-composition-source.md)、[0021](0021-execution-parity.md) 和 [0022](0022-target-capabilities.md)。調整 [0013](0013-manager-and-optional-server.md) 的驗收範圍。

## 背景

平台團隊已維護 Kong 的版本、驗證外掛與部署流程。要求每個團隊替換映像會增加升級成本。只交付 Lua 又無法解決原生相依。實測 Kong OSS 3.9.1 linux/arm64 原始映像缺少 libjq，補齊相依的本機映像才通過 worker 預檢。內嵌 Editor 還依賴特定 Manager 前端建置。

## 決策

1. 以同一份原始碼發行可單獨安裝的 Lua 外掛及相容的隔離 worker。提供 tar、LuaRocks、已組裝的 OCI 映像與企業自建範本。每條路徑共用版本清單、預檢與行為案例。安裝者可沿用符合條件的 Gateway，仍須依節點部署並重載或滾動更新。
2. CLI 與靜態 Editor 可各自操作原始 YAML。需要線上協作與受控寫入才部署 Management API。沿用管理服務的工作區、授權與發布紀錄。Gateway 不依賴這些服務才能完成請求。
3. Manager 轉接程式獨立版本化。缺少它不阻擋外掛或獨立 Editor 發行。宣告 Manager 整合時仍須從指定實例開啟、確認身分與綁定、驗證返回行為。單獨首頁無法通過此項。任何未證明的寫入路徑只提供預覽與匯出。
4. 首版只在通過組合驗收的 Linux 目標提供 worker。獨立 boxer-jq 沿用自身生命週期，不隨 boxer 強制安裝或升級。

## 取捨與重審

維護團隊須分開管理 Lua、原生 ABI、GUI 與控制面相容性。預建映像可降低初次導入成本，卻無法取代既有平台的版本治理。遠端共用 jq 服務會在每次請求增加網路依賴，本輪不採用。若目標平台禁止啟動隔離程序，該組合標為不支援，禁止自動降級為行程內執行。當 Kong 提供合用且穩定的 UI 擴充點，或新的隔離機制通過等價測試，再各自重審。

具體交付與未決項目見[獨立發行規格](../composition/distribution/spec-design.md)及[交付紀錄](../composition/distribution/delivery.md)。
