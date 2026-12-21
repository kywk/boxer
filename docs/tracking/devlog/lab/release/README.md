# B7 前置相容性 smoke

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../../README.md)。

2026-12-20 04:14（台灣時間），兩項實機 smoke 通過，退出碼 0。[完整證據](../../../../../lab/release/evidence.txt)

## 重現

在儲存庫根目錄執行，需 Python 3、Git、Docker 與本機已下載的 Kong、PostgreSQL 映像。

```sh
python3 -B lab/release/verify.py --ref e9911017e1eeadaac8bf739aa115f87e2b9bd1af
```

省略 `--ref` 時取執行當下的 `feature/composition` 提交。工具在此目錄暫存該提交的 Kong 原始碼及 B01 測資，沿用 `B01_ONLY=1 sh kong/tests/smoke.sh` 與 [B1 QA 部署工具](../../../../../lab/b1/qa/deploy.py)。使用既有映像、唯讀掛載、新建容器與專用 bridge；主機發布埠皆綁定 127.0.0.1。執行結束即清理本次資源與來源快照。

本次 QA worktree 基線為 `a11232f`，測試來源為 `e9911017`。完成時 feature 已前進至 `5f65fde`，比對 `kong/`、B01 測資及 `lab/b1/qa/` 皆無差異。

## 實測摘要

環境為 OrbStack Docker 29.8.2、linux/arm64、Kong Gateway Enterprise 3.10.0.0、Boxer 0.6.0、PostgreSQL 16.11 Alpine。本次映像 ID 與 Route、Plugin、Node ID 見證據檔。

| 驗證 | 結果 |
| --- | --- |
| 舊 v1 B01（DB-less） | 通過。既有計畫摘要、路徑擷取、映射、標頭、憑證隔離及 502／504 均符合預期 |
| 真實 Boxer Schema（Traditional） | HTTP 200，保留 `plan`、`plan_hash` 字串欄位 |
| `/b1/a`、`/b1/b` | 兩個 Route、兩個 Boxer 實例 ID 各自獨立，設定讀回、HTTP 200、JSON 及 `X-Boxer-Plan-Hash` 相符 |
| 錯誤摘要 | PATCH A 回 HTTP 400 `plan hash mismatch`，原設定讀回一致 |
| 實例隔離 | A 更新為 revision 2、`{"fixture":"a","revision":2}`，B 完整 config 維持 revision 1、`{"fixture":"b"}` |
| 執行證據 | `boxer_applied` 日誌含兩個實際 Plugin ID、revision 與計畫摘要 |
| 上游計數 | 兩個 Boxer 入口所有探測皆為零呼叫，`/b1/original` HTTP 200、原上游恰好一次 |
| 清理 | 舊 smoke 使用 `--rm`，另四個新容器、專用 bridge 均清理成功，唯讀標籤查詢無殘留 |

| 實例 | 第一版摘要（前 12 碼） | 更新 A 後 |
| --- | --- | --- |
| A | `60bf32171461` | `2f67422a68e4` |
| B | `a9d9e2142bde` | `a9d9e2142bde` |

## 待驗證

本機 Enterprise 授權筆數為 0，建立工作區回 HTTP 403，因此使用 default。同一工作區的兩實例隔離及 Manager 根頁 HTTP 200 已驗證。有效授權下的跨工作區、OSS 與其他 Gateway 版本、Manager 編輯器往返與寫入、完整受管發布流程待對應環境驗證。後續實機失敗交由 Astra 修正。
