# Release validation matrix

[繁體中文](validation.md) · [Requirements and coverage](scope.en.md) · [Installation](../guides/installation.en.md)

Start from a clean baseline for each artifact, version, topology and native architecture. Run positive, negative and recovery cases. Record PASS only when every required assertion holds. Use FAIL for reproducible mismatches, BLOCKED for missing prerequisites and NOT_RUN for unattempted checks. Documentation checks alone cover V00.

| ID | Required observation |
|---|---|
| V00 | Local links, Mermaid diagrams and requirement mappings check out. |
| V01 | Offline tar and rock installations match file digests. Tampering fails verification. No test secrets or implicit boxer-jq activation. |
| V02 | Reinstallation preserves other plugins. Shadowed modules, missing dependencies, bad digests and unsafe paths fail before traffic. |
| V03 | Both formats load the expected schema and modules, serve traffic and leave unrelated routes intact after removal. |
| V04 | Worker modes cover UTF-8 lengths, zero results, 64/65 results, invalid programs, truncation, limits and redaction. |
| V05 | Read-only workers run on compatible images. Wrong CPU, permissions and missing isolation fail closed. Saturation and timeout tests release resources. |
| V06 | Each image variant runs on its target platform, restarts offline, protects management ports and rolls back. |
| V07 | Import, edit, test, export and reopen offline. CLI results match. Project switches isolate drafts. |
| V08 | Concurrent stale writes return 412 and missing conditions return 428. Unauthorized, stale or cross-workspace operations leave Kong unchanged. |
| V09 | Identical retries share one job. Conflicting reuse returns 409. Recover UNKNOWN and PARTIAL by readback. Verify rollback and traffic during a management outage. |
| V10 | Manager Plugins and Route entries preserve instance identity across tabs, stale responses, forged messages and unsupported builds. |
| V11 | In both chart modes, a failed node blocks readiness and new configuration. Restore all nodes and compare traffic. |
| V12 | Compare WASM, CLI, real Kong and generated Go responses, headers, calls and errors. Unsupported features must be rejected. |
| V13 | Install, upgrade, recover and remove on native hardware. Check complete DB-less sites, Traditional writer ownership and every Hybrid data plane. |
| V14 | Compare throughput, p50/p95/p99, RSS, timeouts and errors against a preregistered baseline. Verify cleanup and alerts. |
| V15 | Verify signatures and recovery offline. Reject revoked, missing or inconsistent evidence. Check SBOM, provenance, scans, licensing and support rows. |

## Traffic probes

Use isolated synthetic services. Reset counters between requests and compare parallel calls by identity and count.

- `GET /customers/C001/overview` returns 200, Alice and only P001. Customer and policies each run once, with no original proxy call.
- `POST /orders/TW` with `{"item":"book"}` returns 201 and total 105 after one proxy call.
- Where supported, `GET /offers/{tier}` selects one service per request. Expect 25%, 15%, 10% and 0% for vip, business, member and guest respectively.
- Reject invalid jq before activation. Inject timeouts, upstream failures and budget exhaustion. Verify retries, zero calls on unselected paths and no synthetic secrets in responses or logs.

Record run ID, UTC time, check ID, source SHA, artifact digests, platform, prerequisites, commands, expected and actual results, node observations, recovery outcome, verdict and reviewer. Retain redacted evidence with the release manifest.
