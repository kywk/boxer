# 穩定化工作卡與交接

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../README.md)。

[批次計畫](implementation-plan.md) · [驗收矩陣](validation.md) · [角色定義](../composition/tasks.md)

## 派工方式

TL 依 R0 → R1 → R2 → R3 → R4 放行。每卡只有一位主責，先讀本卡、[規格](spec-design.md)對應條款和同號驗收案例。表中的路徑從專案根目錄起算。僅修改指定範圍及對應測試，跨區改動先交 TL 排序。各卡均由 QA 依同號案例複驗，QA 主責的卡由 TL 複驗。

- 同批可並行，列出前置卡者須等該卡整合。並行卡從同一基線開始，整合後重跑整批案例。
- 缺陷先以失敗測試重現，再修正。純重構先鎖定既有行為，每步保持測試通過。另發現的行為差異附最小反例交 TL 分案。
- 模組共用測資由 IR 維護。其他角色新增變體時先在自己的測試內重現，交由 IR 收斂，勿各自修改 [C001](../../../composition/examples/composition.yaml)。

## R0　阻止 Kong 接受無法忠實執行的設定

| 卡號／主責 | 前置與讀寫範圍 | 交付條件 |
|---|---|---|
| R0-01 IR | 讀 `contracts/composition/execute.go` 與 Kong Schema，改 `contracts/composition/konggen/write.go` | 針對合法的流程層 `spec.onError.jq` 建立反例，在寫出設定前拒絕。區分節點層 `onError`，保留 Go 行為 |
| R0-02 IR | 等 R0-01。讀 `kong/plugins/boxer/graph.lua` 與共用驗證器，改同一產碼器 | 比對 call 路徑參數與輸入鍵。拒絕額外的 `inputs.body`，保留 `{body}` 作為路徑參數的正例 |
| R0-03 QA | 等 R0-02。讀 `contracts/cmd/boxer/build.go`、`server/composition_export.go` 與 `konggen/write.go`，僅改這三個套件的測試 | 重放 CLI、產碼器與 server 預覽。多流程末筆失敗須無部分產物、預覽或外部寫入。以 C001 和合法代理圖排除誤拒 |

## R1　隔離三個高頻修改區

| 卡號／主責 | 讀寫範圍 | 交付條件 |
|---|---|---|
| R1-01 IR | 讀 `parse.go`，改 `contracts/composition/validate.go` 及其拆出檔 | 分離流程、節點、依賴圖檢查。以同時包含多個錯誤的測資鎖定首錯、定位與警告順序 |
| R1-02 GO | 改 `contracts/composition/gogen/` 的專案建構與輸出，讀模板 | 分開操作規劃、衝突檢查、渲染與寫檔。核對簡易及完整執行路徑的產物，建置並執行多端點案例 |
| R1-03 GO | 改 `contracts/cmd/boxer/main.go` 及其拆出檔，讀 `project.go`、`build.go` | 分離旗標解析、參數檢查與指令分派。比對專案與檔案兩種入口的結束碼、標準輸出及錯誤輸出 |

## R2　統一目標能力判定與證據

| 卡號／主責 | 前置與讀寫範圍 | 交付條件 |
|---|---|---|
| R2-01 IR | 讀 Go 與 Lua 規則，改 `contracts/composition/` 內的目標檢查、產碼器與共用測資 | 將每條能力限制對應到目標、欄位、判定位置及正反例。兩個產碼器沿用共同語意檢查，R0 反例必須保留 |
| R2-02 QA | 等 R2-01。讀 [ADR 0021](../../../architecture/adr/0021-execution-parity.md) 與 `lab/b2/check/`，改 `lab/` 驗收工具 | 以同份測資跑編輯器、CLI、Gateway、產碼 Go，保存逐目標預期與實收。拒絕案例驗到拒絕點即止，缺環境標未驗證 |
| R2-03 IR | 獨立缺陷。對照 `kong/plugins/boxer/graph.lua` 的 `parameters`，限改 `contracts/composition/konggen/` 與對應目標測試、測資 | 修正 `konggen.Write` 接受重複路徑參數的問題。endpoint 與每個 Call 各自檢查，僅新增拒絕同一路徑內重複的完整 `{key}` 分段。保留大小寫區別，不改 Go 目標、共用語意驗證、Lua 或其他行為 |

## R3　分離執行與編輯狀態

| 卡號／主責 | 讀寫範圍 | 交付條件 |
|---|---|---|
| R3-01 IR | 讀 `call.go`、`recovery.go`，改 `contracts/composition/execute.go` 及其拆出檔 | 從 `eval` 抽出輸入解析、呼叫復原與 jq。對照取消、額度耗盡、備援與遮罩，核對上游實收次數 |
| R3-02 UX | 讀 `useHistory.ts`、Manager 宿主，改 `frontend/b1/prototype/` 與 `frontend/b1/check.mjs` | 先分離檔案與草稿，再隔離選取及模擬狀態。驗證匯入競爭、錯誤原文復原、切換實例與未儲存提示 |

## R4　補安全網後再決定拆分範圍

先交特徵測試及實測紀錄。TL 依效益、風險、成本與安全網重新評分，記錄是否進入純重構。缺環境或基線失敗時保留測試成果，暫緩對應實作。

| 卡號／主責 | 讀寫範圍 | 交付條件 |
|---|---|---|
| R4-01 GW | 先改 `lab/b3/gateway/` 測試，通過評估後才改 `kong/plugins/boxer/graph.lua` | 直送合法與非法設定，覆蓋未使用的循環、代理階段與呼叫上限。拆分後保留 Lua 獨立防線 |
| R4-02 API | 先改 `server/` 與 `server/kongadmin/` 測試，通過評估後才改 `composition_export.go` 與 `kongadmin/graph.go` | 隔離 PostgreSQL 搭配可注入失敗的 Kong 替身，核對重送、撤權、漂移與補償。拆分時維持鎖定、提交與外部套用順序 |

## 交接模板

每卡交付以下內容，TL 彙整到[交付追蹤](delivery.md)。附件依[驗收矩陣](validation.md)去識別化。

```text
卡號／主責／複驗者：
基線與候選版本／前置卡：
修改檔案與保留的行為：
案例、變體、命令、執行環境與證據位置：
預期與實際差異／通過、未通過或未驗證：
回復方式／未解項目、解除條件與下一位主責：
```
