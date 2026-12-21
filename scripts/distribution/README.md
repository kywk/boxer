# F8 離線候選收件

此工具依 [發行清單契約](../../docs/composition/distribution/packaging.md#發行清單與相容矩陣) 實作本機清單、SHA-256、獨立簽章與收件拒絕流程。執行環境需 Python 3.9 以上與 OpenSSL。正式簽署身分、信任根、撤銷更新方式與對外發行仍待發行負責人定案。

## 準備收件

複製 [receipt.example.json](receipt.example.json) 至候選目錄外，依實際交付的 F1–F7 工件填入欄位。範本的待填值與 `NOT_RUN` 須以真實來源、平台、驗收與審查結果替換。候選目錄由收件者控制，驗證期間及交接時保持檔案固定。

- `release` 使用獨立候選識別碼，`sourceCommit` 填入乾淨建置來源的完整 Git SHA，`signerId` 填入預先核准的簽署身分。
- 每個工件須有唯一路徑及 id。格式可使用 `tar.gz`、`tar`、`rockspec`、`rock`、`oci-archive`、`dockerfile`、`helm-chart`、`zip`、`binary`、`json` 或 `yaml`。平台使用 `os/arch`、跨平台的 `any` 或多架構映像的 `multi`。相依項目以 `dependencies` 列出工件 id。
- 每個工件都須附 SBOM、來源證明、授權聲明、建置工具版本、機密掃描、漏洞掃描、測試報告、文件及散布審查紀錄。散布審查完成並核准後填入 `reviewResult: "PASS"`。共用報告可重複引用同一個檔案。
- `filename` 一律使用候選目錄下的相對路徑。工件與證據皆可在收件資料先填入上游提供的 `sha256`、`size`，工具會核對提供的值，並補齊未填入的值。輸出清單中的各檔案欄位均含小寫十六進位 SHA-256 與位元組數量。
- OCI 以 `format: "oci-archive"` 附上實際的離線匯出檔，`ociRef` 使用 `repository@sha256:<digest>` 固定映像或索引摘要。檔案的 `sha256` 與 `size` 對應整份匯出檔的位元組。只有 registry 參照的收件視為缺件。OCI 內部索引、layer、各平台與基底映像摘要的對照由 F3 證據負責。
- `compatibility` 每列須含 `result: "PASS"` 與驗收證據，`artifactIds` 列出該組合驗證過的工件及其相依 id。納入候選的每個工件都須有對應 PASS 列。F7 的其他結果保留於原始驗收報告。協定 1 使用 Linux 對應架構的 `boxer-jq-worker`。既有相容組合可用 `protocol: "legacy"` 與 `workerId: null`。Manager 整合工件（`manager-adapter`、`manager-integration`、`manager-ui`）的相容列另填入 `manager` 的 `build`、`adapterId` 及 `managementApiVersion`。

發行人員須核對證據內容確實對應工件摘要、來源 SHA、平台及審查結果。證據的 SHA-256 保護交付檔案的完整性，內容的真實性與審查結論由 F7、F8 負責人確認。

## 設定離線信任

發行端與收件端使用各自預先核准的信任設定檔，並將設定保存在候選目錄外。以下是單一簽署身分的前置設定格式，公鑰指紋為經獨立管道確認的 PEM 檔案原始位元組 SHA-256，可用 `openssl dgst -sha256 "$public_key"` 取得。

```json
{
  "schemaVersion": 1,
  "signerId": "REPLACE_WITH_CONFIGURED_SIGNER",
  "publicKeySha256": "REPLACE_WITH_APPROVED_PEM_SHA256",
  "revoked": false,
  "revokedReleases": []
}
```

收件端負責提供最新的離線撤銷資訊。撤銷簽署身分時設定 `revoked: true`，撤銷個別候選時在 `revokedReleases` 加入發行識別碼。所有信任欄位均為必要欄位。

## 產生清單與獨立簽章

以下使用待交接的候選路徑及既有的簽署材料。將變數值填入實際位置後執行，各步成功後再繼續。

```sh
tool=scripts/distribution/release_manifest.py
intake="$HOME/workspace/tests/boxer/dist-waves/supply"
bundle="$intake/incoming/boxer-candidate-001"
receipt="$intake/receipt.json"
trust="$intake/sender-trust.json"
public_key="$intake/approved-signer.pub.pem"
private_key=/path/to/existing-authorized-signing-key.pem

python3 -B "$tool" create --bundle "$bundle" --receipt "$receipt"
python3 -B "$tool" sign --bundle "$bundle" --trust "$trust" \
    --public-key "$public_key" --private-key "$private_key"
```

`create` 產生唯一的 `release-manifest.json`。清單內記錄工件與證據的摘要，使用原始 UTF-8 位元組（含空白與換行）產生 `release-manifest.json.sig`。簽署採 OpenSSL `dgst -sha256`，並以核准公鑰完成驗簽後才寫入簽章。私鑰由簽署者提供並存放於候選目錄外。

既有清單與簽章拒絕覆寫。修正內容時以新候選識別碼、工件摘要及目錄重建，識別碼全域唯一性由發行紀錄管控。

## 後續收件驗證

移轉時附上清單、獨立簽章、所有列入清單的工件與證據，公鑰可一併提供為驗證材料。收件端採用自己預先設定的信任設定與核准公鑰，並從交接紀錄取得預期發行識別碼與來源 SHA。

```sh
python3 -B "$tool" verify --bundle "$bundle" \
    --trust "$intake/receiver-trust.json" --public-key "$public_key" \
    --expected-release "$expected_release" \
    --expected-source-commit "$expected_source_commit"
```

驗證器回傳 JSON 及退出碼。只有退出碼 0 且 `status: "PASS"` 時，才交接清單內已驗證的原始檔案。缺件、空檔、摘要或大小錯誤、不安全路徑、未知格式、相依或相容列缺失、審查未通過、簽章錯誤、未受信任或已撤銷，一律以非零碼拒絕並提供錯誤類別。

此階段涵蓋離線檔案完整性、簽章及必要資料檢查。解包、安裝、回復、實機相容性、證據實質審查及正式放行依後續驗收與發行程序執行。

## 最小測試

預先建立並核對專用測試目錄的實體路徑。以下測試使用合成檔案與一次性 RSA 測試金鑰，單次執行涵蓋完整收件以及缺件、竄改、撤銷與未知格式拒絕，結束時清除本次資料。

```sh
test_dir="$HOME/workspace/tests/boxer/dist-waves/supply"
TMPDIR="$test_dir" PYTHONDONTWRITEBYTECODE=1 \
    python3 -B scripts/distribution/test_release_manifest.py --work-dir "$test_dir"
```
