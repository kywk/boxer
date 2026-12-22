# Product scope and release status

[繁體中文](scope.md) · [Validation matrix](validation.en.md) · [Architecture](../architecture/overview.en.md)

Boxer can be built internally. Public release is pending. The [recorded baseline](../tracking/devlog/lab/distribution/BASELINE.md) covers specific Linux arm64 DB-less artifacts for OSS 3.9.1 and Enterprise 3.10.0.0, with 101/101 checks reported for each. The Enterprise rock installation used OSS separately. Native amd64, multi-node hardware and licensed Hybrid verification remain open. See the [handoff](../tracking/handoff/README.md) for current gaps.

## Choose a deployment

| Goal | Required components |
|---|---|
| Design or CI | Static editor with WASM or CLI, original YAML and fixtures |
| Generate a Go service | CLI, Go toolchain and approved upstream mappings |
| Extend an existing Kong | Compatible Lua plugin, worker, execution permissions, node configuration and preflight |
| Build a new or offline site | Pinned integrated image or derived image assembled from verified artifacts. Qualify each new combination separately. |
| Collaborate on registered instances | Same-origin editor, authorized management service and platform bindings. Manager entry also requires a compatible adapter. |

Git or local projects retain standalone sources. The management service owns managed revisions and deployment snapshots. Keep one writer per target. A Gateway snapshot cannot recover author comments, layout, tests or missing secret references.

## Requirements and evidence

| Requirement | Release criterion | Checks |
|---|---|---|
| FR-01 Installation | Equivalent tar and rock modules, repeatable installation, unrelated plugins intact | V01–03 |
| FR-02 Isolation | Verified native worker, limits and redacted failures | V04–05, V14 |
| FR-03 Reproducibility | Pinned inputs, offline restart and rollback | V06 |
| FR-04 Independent editing | CLI and browser reproduction, existing traffic survives management outage | V07, V09 |
| FR-05 Instance isolation | Correct binding, permissions, concurrency and uncertain-write handling | V08–10 |
| FR-06 Cluster consistency | All nodes verified, partial rollout can stop and recover | V11, V13–14 |
| FR-07 Traceability | Support claims tied to exact artifacts and platform evidence | V12–13, V15 |

The platform owns service origins, worker paths, egress and limits. Use synthetic data in the lab. Record artifact versions, anonymized identifiers, duration, call counts and errors. Audit management actions separately and exclude credentials, raw payloads and full configuration.
