# R0 產碼一致性重現步驟

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../README.md)。

[開工規格](spec-design.md) · [驗收矩陣](validation.md)

從專案根目錄執行，無須連外或啟動 Gateway。

使用 Go 1.23、Python 3 與已備妥的 contracts 相依套件。以下在暫存目錄產生兩個獨立反例，保留原始 [C001](../../../composition/examples/composition.yaml)。用編譯後的 CLI 取得實際退出碼。先在 `a44b396` 留存失敗證據，再對修正版重跑。

```sh
(
  set -eu
  d=docs/composition/examples
  work=$(mktemp -d)
  work=$(cd "$work" && pwd -P)
  echo "$work"
  go -C contracts build -o "$work/boxer" ./cmd/boxer
  python3 - "$d" "$work" <<'PY'
from pathlib import Path
import sys
src, dst = map(Path, sys.argv[1:])
flow = (src / "composition.yaml").read_text()
for name, anchor, extra in [
    ("recovery", "  mode: aggregate", '  onError: {jq: "{status: 502, body: .error.node}"}'),
    ("body", "        id: request.path.id", "        body: request.body"),
]:
    assert anchor in flow
    (dst / (name + ".yaml")).write_text(flow.replace(anchor, anchor + "\n" + extra, 1))
positive = flow.replace("      path: /customers/{id}\n", "      path: /customers/{body}\n", 1)
positive = positive.replace("        id: request.path.id", "        body: request.path.id", 1)
assert "/customers/{body}" in positive
(dst / "path-key.yaml").write_text(positive)
PY
  for f in "$d/composition.yaml" "$work/path-key.yaml"; do
    "$work/boxer" validate "$f" --target kong --env "$d/environment.yaml"
    "$work/boxer" generate kong "$f" --env "$d/environment.yaml" --out "$work/$(basename "$f" .yaml)"
  done
  failed=0
  for variant in recovery body; do
    f="$work/$variant.yaml"
    "$work/boxer" validate "$f" --target go --env "$d/environment.yaml"
    v=0
    g=0
    "$work/boxer" validate "$f" --target kong --env "$d/environment.yaml" || v=$?
    "$work/boxer" generate kong "$f" --env "$d/environment.yaml" --out "$work/$variant" || g=$?
    echo "$variant validate=$v generate=$g"
    if [ "$v" != 4 ] || [ "$g" != 4 ] || [ -e "$work/$variant" ]; then failed=1; fi
  done
  exit "$failed"
)
```

## 如何判讀

- 原始 C001 與 path-key 均須成功。後者將 customer 路徑改為 `/customers/{body}`，讓 `body` 作為合法路徑參數。兩個反例的 Go 靜態驗證仍須成功。
- 在基線預期兩反例皆顯示 `validate=0 generate=0`，腳本最後以 1 結束。對顯示的暫存目錄執行 `diff -ru composition recovery`，確認有無錯誤處理器的產物相同。另檢查 `body/kong.yaml` 的 customer 輸入含路徑未宣告的 body，對照 [Lua 檢查](../../../../kong/plugins/boxer/graph.lua#L97)。這一步僅確認產碼與程式規則的落差。
- 修正後兩反例須顯示 `validate=4 generate=4`，且 recovery 與 body 輸出目錄都不存在。腳本最後以 0 結束。另依[驗收矩陣](validation.md)核對診斷與其他入口。保留去識別化證據後清理本次暫存目錄。
