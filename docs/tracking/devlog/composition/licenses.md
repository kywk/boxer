# B7 授權清單與審查

> 歷史紀錄，僅適用於當時的版本。現行操作請見 [文件首頁](../../../README.md)。

2026-12-20，基準 `3b9b7d0ea471`，對應 [B7-03](validation.md)。依原始碼、鎖定檔、本機相依快取及官方來源盤點，供內部審查。授權審查及候選產物驗收仍有未確認項，本階段無對外發行。

整合後另有[獨立封裝流程](deployment.md)。以下套件及授權審查針對本頁標示的原始基準，正式發行前須重新核對。

## 專案與交付範圍

- [README](../../../../README.md) 與 [ADR 0016](../../../architecture/adr/0016-open-monorepo.md) 選定 Apache-2.0。`git ls-files` 查無 `LICENSE`、`COPYING`、`NOTICE` 等正式授權檔。既有程式、產碼模板、測資及 UI 素材（含 `frontend/public/favicon.svg`）的來源與權利仍待核對。
- 現有 [package.sh](../../../../scripts/package.sh) 建置 `frontend/dist`、server 與 codegen 的 Go 執行檔，複製 `kong/plugins/boxer`。腳本未明列授權聲明彙整，也尚未包含 `boxer-jq` 的獨立封裝。另須審查獨立 Go 產物、離線建置包、Manager 整合及兩個外掛的預建映像。

## Go 相依

版本取自 [contracts](../../../../contracts/go.mod)、[server](../../../../server/go.mod)、[codegen](../../../../codegen/go.mod) 的 `go.mod`／`go.sum` 及 [Go 產碼模板](../../../../contracts/composition/gogen/go.mod.tmpl)。server 以 `replace` 引用本專案 contracts。下表本機檔案位於 `GOMODCACHE`（本機為 `~/go/pkg/mod`）的 `<module>@<version>/`。七個已快取模組的 `.ziphash` 與 `go.sum` 相符。

| 模組與版本 | 使用範圍 | 授權與證據 |
| --- | --- | --- |
| `github.com/itchyny/gojq` v0.12.17 | contracts、Go 模擬及產生的獨立 Go 服務 | MIT，本機 `LICENSE` |
| `github.com/itchyny/timefmt-go` v0.1.6 | gojq 間接相依、產碼模板 | MIT，本機 `LICENSE` |
| `gopkg.in/yaml.v3` v3.0.1 | Composition YAML 解析及 Kong 產碼 | MIT（libyaml 移植檔）及 Apache-2.0（其餘檔案），本機 `LICENSE`、`NOTICE`，[官方 LICENSE](https://github.com/go-yaml/yaml/blob/v3.0.1/LICENSE) |
| `github.com/coreos/go-oidc/v3` v3.22.0 | server OIDC | Apache-2.0，本機 `LICENSE`、`NOTICE` |
| `github.com/go-jose/go-jose/v4` v4.1.8 | OIDC 間接相依及 server 測試 | Apache-2.0，本機 `LICENSE`，內含 Go 標準庫衍生的 `json/LICENSE`（BSD-3-Clause） |
| `github.com/lib/pq` v1.10.9 | server PostgreSQL 驅動程式 | MIT，本機 `LICENSE.md` |
| `golang.org/x/oauth2` v0.36.0 | server OAuth2 | BSD-3-Clause，本機 `LICENSE` |
| `github.com/blues/jsonata-go` v1.5.4 | 舊版 codegen、Go 產碼及 demo | MIT，[官方版本 LICENSE](https://github.com/blues/jsonata-go/blob/v1.5.4/LICENSE)，本機缺模組及 zip |
| `gopkg.in/check.v1` v0.0.0-20161208181325-20d25e280405 | yaml.v3 測試相依，列於 contracts/go.sum | BSD-2-Clause，[官方對應 commit LICENSE](https://raw.githubusercontent.com/go-check/check/20d25e280405/LICENSE)，本機只有 `.mod` 快取 |

gojq 的 `go.mod` 另列 CLI／測試相依。`go-isatty` v0.0.20 的本機 `LICENSE` 為 MIT。其餘本機缺對應模組，但已查官方版本授權。`go-cmp` [v0.5.4（BSD-3-Clause）](https://github.com/google/go-cmp/blob/v0.5.4/LICENSE)、`go-runewidth` [v0.0.15（MIT）](https://github.com/mattn/go-runewidth/blob/v0.0.15/LICENSE)、`uniseg` [v0.4.7（MIT）](https://raw.githubusercontent.com/rivo/uniseg/v0.4.7/LICENSE.txt)、`x/sys` [v0.20.0（BSD-3-Clause）](https://github.com/golang/sys/blob/v0.20.0/LICENSE)。oauth2 的 `google` 子套件另依賴 `cloud.google.com/go/compute/metadata` [v0.3.0（Apache-2.0）](https://github.com/googleapis/google-cloud-go/blob/compute/metadata/v0.3.0/LICENSE)，本機亦缺。這些上游模組的實際連結及離線封裝範圍待驗。

Go 標準庫隨執行檔建置。各模組要求 Go 1.23、1.26.1 或 1.27，本機 Go 1.23.12 與快取 Go 1.27.0 的 `LICENSE`、`PATENTS` 已讀取，授權為 BSD-3-Clause 並附專利授權文字。[Go 官方 LICENSE](https://go.dev/LICENSE)

## 前端及建置工具

依 [主前端鎖定檔](../../../../frontend/package-lock.json) 及 [B1 鎖定檔](../../../../frontend/b1/package-lock.json) 的實際版本。兩處 `node_modules` 均未安裝。唯讀檢查 `~/.npm/_cacache/content-v2`，以鎖定檔 `integrity` 驗證快取套件封存檔，再讀取其 `package.json` 及授權檔。查官方版本原始碼補足主要缺件，發行套件內的聲明仍須核對。

| 範圍 | 直接相依及版本 | 授權與檔案證據 |
| --- | --- | --- |
| 主前端 UI | `@vue-flow/core` 1.48.2、`background` 1.3.2、`controls` 1.1.3、`minimap` 1.5.4 | MIT，已核對同一上游標記下四個 `package.json` 及 [LICENSE](https://github.com/bcakmakoglu/vue-flow/blob/v1.48.2/LICENSE) |
| 主前端 | `vue` 3.5.42、`jsonata` 2.2.1、`nanoid` 5.1.16 | MIT，官方版本授權檔 [Vue](https://github.com/vuejs/core/blob/v3.5.42/LICENSE)、[JSONata](https://github.com/jsonata-js/jsonata/blob/v2.2.1/LICENSE)、[Nano ID](https://github.com/ai/nanoid/blob/5.1.16/LICENSE) |
| 主前端 | `zod` 4.6.7 | MIT，本機封存檔 `package/LICENSE` |
| 主前端建置 | `typescript` 6.0.2 | Apache-2.0，[LICENSE.txt](https://github.com/microsoft/TypeScript/blob/v6.0.2/LICENSE.txt)、[ThirdPartyNoticeText.txt](https://github.com/microsoft/TypeScript/blob/v6.0.2/ThirdPartyNoticeText.txt) |
| 主前端建置 | `vite` 8.1.6、`@vitejs/plugin-vue` 6.0.5、`@vue/tsconfig` 0.9.1、`vue-tsc` 3.2.6 | MIT，官方版本 `LICENSE` [Vite](https://github.com/vitejs/vite/blob/v8.1.6/LICENSE)、[plugin-vue](https://github.com/vitejs/vite-plugin-vue/blob/plugin-vue@6.0.5/LICENSE)、[tsconfig](https://github.com/vuejs/tsconfig/blob/v0.9.1/LICENSE)、[language-tools](https://github.com/vuejs/language-tools/blob/v3.2.6/LICENSE) |
| 主前端建置 | `@types/node` 25.5.2 | 鎖定檔為 MIT，[DefinitelyTyped LICENSE](https://github.com/DefinitelyTyped/DefinitelyTyped/blob/master/LICENSE) 為上游依據，該版原始授權檔未取得 |
| B1 原型 | `vue` 3.5.48、`yaml` 2.9.1 | 分別為 MIT、ISC，本機封存檔 `package/LICENSE` |
| B1 建置 | `vite` 8.4.4、`@vitejs/plugin-vue` 6.1.2 | MIT，本機封存檔各有 `package/LICENSE.md`、`package/LICENSE`。Vite 授權檔另含內嵌相依的聲明 |

鎖定檔涵蓋傳遞相依、建置及各平台選用套件。條目依 `packages` 計數（排除根項），實際進入瀏覽器 bundle 的套件須由候選版核對。

| 鎖定檔 | 條目與宣告的授權 | 本機封存檔證據 |
| --- | --- | --- |
| 主前端 | 102 條。MIT 75、MPL-2.0 12、ISC 9、Apache-2.0 2、BSD-3-Clause 2、BSD-2-Clause 1、0BSD 1 | 18 條通過雜湊核對且有授權檔，84 條缺本機封存檔 |
| B1 | 63 條。MIT 46、MPL-2.0 12、ISC 2、Apache-2.0 1、BSD-2-Clause 1、BSD-3-Clause 1 | 37 條通過雜湊核對，其中 36 條有授權檔，26 條缺本機封存檔 |

- 主前端缺件為除 Zod 外的 13 個直接相依，以及 39 個非選用的傳遞相依。後者涵蓋 `@babel/*`（4）、`@vue` 的 compiler／runtime、reactivity、server-renderer、shared（9）、`@vueuse/{core,metadata,shared}`、`@types/web-bluetooth`、`d3-*`（9），及 `@oxc-project/types`、`@rolldown/pluginutils` 1.0.0-rc.2、`@volar/{language-core,source-map,typescript}`、`@vue/language-core`、`alien-signals`、`lightningcss`、`muggle-string`、`path-browserify`、`rolldown`、`undici-types`、`vscode-uri`。其餘 32 條缺件為除 `fsevents` 外的選用建置套件，詳見鎖定檔 `resolved`、`integrity`。B1 缺件皆為選用套件，已有本機 darwin-arm64 的 Lightning CSS、Rolldown binding 與 `fsevents` 封存檔。
- 傳遞相依的非 MIT 聲明包含已查本機授權檔的 `entities` 7.0.1（BSD-2-Clause）、`source-map-js` 1.3.0（BSD-3-Clause）、`picocolors` 1.1.1（ISC）、`detect-libc` 2.1.2（Apache-2.0）。D3 的 `d3-ease` 3.0.1 為 BSD-3-Clause，其餘八個 D3 模組鎖定為 ISC，`tslib` 2.9.1 鎖定為 0BSD，仍缺本機封存檔。[d3-ease LICENSE](https://github.com/d3/d3-ease/blob/v3.0.1/LICENSE)、[d3-zoom LICENSE](https://github.com/d3/d3-zoom/blob/v3.0.0/LICENSE)
- 建置相依 `lightningcss` 1.32.0／1.33.0 與各平台 binary 為 MPL-2.0，已查 [1.32.0 官方 LICENSE](https://github.com/parcel-bundler/lightningcss/blob/v1.32.0/LICENSE) 及 B1 本機 `package/LICENSE`。`rolldown` 1.1.8／1.5.1 為 MIT，已查 [1.1.8 LICENSE](https://github.com/rolldown/rolldown/blob/v1.1.8/LICENSE) 及 B1 本機 `LICENSE`、`THIRD-PARTY-LICENSE`。B1 的 `@rolldown/binding-darwin-arm64` 1.5.1 封存檔內無獨立授權檔，須核對原生 binary 的完整第三方聲明。
- 測試／部署另使用 Playwright（[Apache-2.0](https://github.com/microsoft/playwright/blob/main/LICENSE)）、yq 4（[MIT](https://github.com/mikefarah/yq/blob/master/LICENSE)），舊版產碼提供 decK 部署用設定（[Apache-2.0](https://github.com/Kong/deck/blob/main/LICENSE)）。工具及瀏覽器未鎖定精確版號，發行工具鏈或測試映像時再盤點。同時確認 Node/npm、Python 及其他基底套件的實際納入範圍。

## Kong 外掛與原生相依

既有 [B1 實測](../../../../lab/b1/gateway/evidence.txt) 與 [P0 環境盤點](../lab/b1/qa/README.md) 指向 `kong/kong-gateway:3.10.0.0` Enterprise 無授權模式。該映像的 Nginx 為 1.27.1、LuaJIT 為 2.1.0-20240815、cjson 為 2.1.0.11。下列上游授權供查對，映像內各實際套件、修改及授權檔仍待核實。

| 實際依賴 | 授權與檔案證據／未確認項 |
| --- | --- |
| `libjq.so.1`（Boxer 的 [jq_single.lua](../../../../kong/plugins/boxer/jq_single.lua)、boxer-jq 的 [worker.lua](../../../../kong/plugins/boxer-jq/worker.lua) 透過 FFI 載入） | B1 實測連結至 `libjq.so.1.0.4`，上游 release／commit、Kong 補丁、建置選項與雜湊未知。jq 上游主體 MIT，`COPYING` 另含 decNumber（ICU）、dtoa/g_fmt、Heimdal、NetBSD 等聲明及文件 CC-BY-3.0。已讀本機 `/opt/homebrew/opt/jq/COPYING`（jq 1.8.2）及 [官方 jq 1.8.2 COPYING](https://github.com/jqlang/jq/blob/jq-1.8.2/COPYING) |
| Oniguruma（jq 正規表示式原生相依） | BSD-2-Clause，本機 `/opt/homebrew/opt/oniguruma/COPYING`（6.9.10）及 [官方 COPYING](https://raw.githubusercontent.com/kkos/oniguruma/v6.9.10/COPYING)。本機 `otool -L` 確認 macOS libjq 連結 libonig，Kong 映像的 Oniguruma 版號、是否內建／動態連結及其他原生相依待查 |
| `libseccomp.so.2`、`/usr/bin/prlimit` | boxer-jq 子程序實際使用。上游 [libseccomp LICENSE](https://github.com/seccomp/libseccomp/blob/main/LICENSE) 為 LGPL-2.1，[prlimit 原始碼](https://github.com/util-linux/util-linux/blob/master/sys-utils/prlimit.c) 標示 GPL-2.0-or-later。映像內版本、授權檔及對應原始碼未取得 |
| LuaJIT、OpenResty、Nginx、cjson | LuaJIT MIT（含 Lua 聲明，[COPYRIGHT](https://github.com/LuaJIT/LuaJIT/blob/v2.1/COPYRIGHT)），Nginx BSD-2-Clause（[LICENSE](https://nginx.org/LICENSE)），cjson MIT（[2.1.0.11 LICENSE](https://github.com/openresty/lua-cjson/blob/2.1.0.11/LICENSE)），OpenResty [COPYRIGHT](https://github.com/openresty/openresty/blob/master/COPYRIGHT) 列各元件授權 |
| `ngx.pipe`、`ngx.ssl`、`resty.http`、`resty.sha256`、`resty.string`、`resty.openssl.hmac` | 上游 lua-resty-core、http、string、openssl 為 BSD-2-Clause。來源 [core](https://github.com/openresty/lua-resty-core/blob/master/README.markdown#copyright-and-license)、[http](https://github.com/ledgetech/lua-resty-http/blob/master/LICENSE)、[string](https://github.com/openresty/lua-resty-string/blob/master/README.markdown#copyright-and-license)、[openssl](https://github.com/fffonion/lua-resty-openssl/blob/master/LICENSE)。版本與映像內原檔未查得 |
| OpenSSL、系統 C 函式庫 | TLS 與 FFI 使用。OpenSSL 自 3.0 起 Apache-2.0，舊版適用 OpenSSL／SSLeay 授權。[官方說明](https://openssl-library.org/source/license/)　映像內精確版本、系統函式庫、其餘 OS 套件及授權聲明未知 |
| `resty.jsonata` | 舊版 [Kong 產碼](../../../../codegen/targets/kong/generator.go) 產物引用。未找到可核對的上游套件、版本及授權檔，列未確認 |
| PostgreSQL | server 外部資料庫及 Lab 基底映像 `postgres:16-alpine`、`16.11-alpine`。資料庫採 [PostgreSQL License](https://www.postgresql.org/about/licence/)，實際映像 digest 與 Alpine 相依清單待核對 |

### Kong 分發條件

- Kong OSS 與 Kong Manager OSS 公開儲存庫根授權為 Apache-2.0（[Gateway LICENSE](https://github.com/Kong/kong/blob/master/LICENSE)、[Manager LICENSE](https://github.com/Kong/kong-manager/blob/main/LICENSE)）。本次未取得 OSS 3.10.0 對應版本的授權檔或映像。`kong/kong-gateway` 的 [官方映像頁](https://hub.docker.com/r/kong/kong-gateway) 標示 Enterprise，另指向軟體授權條款。該頁的授權連結本次讀取失敗。
- [Kong Software License Agreement（2021-04-20）](https://konghq.com/wp-content/uploads/2021/04/Kong-Software-License-Agreement-20-April-2021.pdf) 第 1.2、1.3 節說明開源軟體適用範圍及對專有軟體修改、衍生、轉授權、重新散布的限制與例外。[Enterprise Master Software License Agreement（2019-07-03）](https://konghq.com/legal/enterprise-software-license) 第 3、4 節亦列使用、修改及向第三方分發等限制。適用於實際下載映像的條款版本、訂單、第三方授權例外及分發許可仍待確認。
- [Kong 官方 jq 外掛](https://developer.konghq.com/plugins/jq/) 為 Enterprise 功能，B1 無授權模式曾回傳 enterprise-only 拒絕。無授權模式的實機可執行證據僅涵蓋當次測試。發行 `boxer`／`boxer-jq` 時須確認外部原生相依的安裝來源及可重新散布範圍，特別是以 Enterprise 映像為基底的衍生映像。Manager [install.sh](../../../../frontend/manager-integration/install.sh) 會複製 Enterprise 3.10.0.0 的完整 GUI（指定 build.sha1 `22ddfed3bd5a52dd5f3b65d7dc888e95158685e0`）並注入宿主程式，該 GUI 的修改及重新散布許可亦未取得。

## 待確認與發行前證據

- 補齊專案來源權利及正式 Apache-2.0 `LICENSE`，按各產物彙整第三方 `LICENSE`、`NOTICE`、`COPYING`、內嵌及修改聲明。依實際納入形式審查 MPL／LGPL／GPL 元件的來源提供、替換／連結及通知條件。
- 取得缺少的鎖定版套件封存檔及其中的授權聲明。候選版依 Go 執行檔、前端 bundle、離線原始碼包、各外掛及映像生成相依清單，核對實際包含項目、版本與雜湊。
- 取得 Kong 映像 digest、套件清單、原生庫來源與連結證據（如 `ldd`、`readelf -d` 及 libjq 雜湊）、第三方授權檔及 Enterprise／Manager 適用條款。Kong 公開授權文件與本機 macOS jq 證據已核對，實際 Linux 映像的檔案仍須查證。
- 本次 `docker image inspect` 因沙箱無法存取 Docker socket（permission denied）而失敗，直接讀取 npm registry／Go proxy 的 DNS 亦失敗。已利用本機快取、既有 Lab 紀錄及官方來源完成可行的盤點，未建置、拉取映像或執行安裝。待具備上述證據再完成 B7-03。
