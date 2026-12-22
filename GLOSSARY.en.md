# Boxer glossary

[繁體中文](GLOSSARY.md) · [Documentation](docs/README.en.md)

| Term | Meaning |
|---|---|
| Composition | YAML source defining an endpoint, nodes and data dependencies |
| Environment | Mapping from logical services to deployment origins |
| TestSuite | Requests, mock upstream replies and assertions |
| aggregate | Boxer returns the combined result directly, skipping the Route’s original upstream |
| proxy | Kong forwards the original upstream request with optional request or response processing |
| worker | An isolated jq process on a Gateway node. The browser uses a separate Web Worker for WASM. |
| Instance | A Kong plugin configuration identified by UUID and bound to a scope |
| Draft and revision | A draft accepts conditional updates using an ETag. A revision preserves an immutable source snapshot. |
| Deployment job | Tracks a confirmed preview through submission and per-node verification |
