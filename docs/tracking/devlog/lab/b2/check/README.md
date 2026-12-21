# R2-02 C001 四目標驗收

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../../../README.md)。

請在同一個乾淨工作樹建置與執行。先依 [B1 瀏覽器準備](../../b1/browser/README.md) 設好 Node 22、Chrome 與 Playwright Core。另需 Python 3.9+、Ruby、Go、Docker 與本機映像 `kong/kong-gateway:3.10.0.0`。從專案根目錄執行，建置完成後可單獨重跑最後一行。

```sh
set -e
mkdir -p lab/b2/check/dist
go -C contracts build -o ../lab/b2/check/dist/boxer ./cmd/boxer
(cd frontend/b1 && npm ci && sh engine/build.sh && npm run build)
python3 lab/b2/check/parity.py lab/b2/check/dist/boxer
```

每次覆寫 `lab/b2/check/dist/c001.json`，請分次保存報告與終端日誌。提交與 SHA-256 供核對來源，工具無法確認外部預建檔的來源。跨版本可用 `jq -S '.targets | map_values({result, verified})' 報告檔` 排除時間與平行抵達順序。

- B2 複製三份範例 YAML，B1 經 Editor 填入同份內容。CLI 與 Editor 分別執行 active-only 及整套斷言。只有整套成功才能從斷言確認方法、路徑、次數與無額外呼叫。CLI 另核對模擬節點紀錄，WASM 無逐次紀錄。
- Go 與 Kong 僅替換服務網址，沿用 B2 實收與平行檢查。原上游零次指 aggregate 無原上游綁定，且收件紀錄無 origin 或原請求路徑。
- `expected` 為 TestSuite 加原上游零次，`actual` 為各目標證據，`verified` 為比對欄位。四者各自通過且一致才回傳 0。失敗或缺環境均回傳非零，缺環境列未驗證，補齊後重跑。本入口只處理 C001 正例。
