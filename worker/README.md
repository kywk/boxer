# Boxer jq worker（F2-01，內部驗證）

依 [協定 1](../docs/composition/distribution/packaging.md) 每次啟動一個 Linux 程序。
獨立版本暫用 0.1.0-dev。使用靜態 musl、libjq、Oniguruma、libseccomp，
無需安裝系統函式庫。各架構以 dependencies.txt 記錄實際版本。
Linux 4.14+ 為候選基線，須允許 no_new_privs 與額外的 seccomp filter。
公開發行前須完成 NOTICE 所列授權工作、固定建置來源與原生平台驗收。

## Gateway 串接

唯讀掛載解包後的版本目錄，以 Gateway 身分執行目錄內的 self-test.sh。
每次呼叫都會檢查 seccomp 已拒絕 getpid。自檢需 POSIX sh 與 dirname。
BOXER_JQ_WORKER 指向同目錄 boxer-jq-worker 的絕對路徑。
以 ngx.pipe 直接執行，僅傳 LANG=C，依序提供下列參數。

    --protocol 1 --mode <check|single|first|array> --program-bytes <N>

寫入 N 個程式位元組及單一 JSON 後關閉 stdin。check 只寫程式。
僅採用退出 0 的完整 LF 分隔 JSON，check 無輸出，array 由宿主組裝並再驗大小。
2 為編譯或禁用語法，3 為輸入，4 為求值或筆數不符，5 為超額。
1、其他退出碼與訊號均視為環境失敗。宿主負責核准路徑、每個 Nginx worker
最多四個程序、流程剩餘期限、終止回收與禁止降級。不得記錄輸入或輸出。

## 隔離建置與驗證

在 repo 根目錄用本機 Docker 執行。兩架構可分別在對應原生主機建置，
模擬建置僅供產物檢查。測試自動選取本機 Linux 架構。

```sh
set -eu
base="$HOME/workspace/tests/boxer/dist-waves/worker/docker"
mkdir -p "$base"
test "$(realpath "$base")" = "$base"
run=$(mktemp -d "$base/run.XXXXXX")
echo "$run"
cp -R worker "$run/src"
for arch in arm64 amd64; do
  docker run --rm --platform "linux/$arch" \
    -v "$run/src:/src:ro" -v "$run:/out" \
    alpine:3.22 sh /src/build.sh "$arch" 0.1.0-dev
done
docker run --rm --network none --read-only --user 65534:65534 --cap-drop ALL \
  -v "$run:/test:ro" node:22-bookworm-slim sh -ec '
    for dir in /test/boxer-*/; do (cd "$dir"; sha256sum -c SHA256SUMS); done
    case $(uname -m) in aarch64) arch=arm64;; x86_64) arch=amd64;; *) exit 1;; esac
    cd /test/boxer-*-"$arch"
    sh self-test.sh
    node /test/src/test.mjs ./boxer-jq-worker'
```
