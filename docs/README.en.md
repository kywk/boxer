# Boxer documentation

[English home](../README.md) · [繁體中文文件](README.md) · [Glossary](../GLOSSARY.en.md)

Start with [Customer Overview](guides/quickstart.en.md). The [illustrated editor guide](guides/editor.en.md) shows how to connect two HTTP responses, change a jq filter and verify the result.

## Choose a path

| Task | Read |
|---|---|
| Design an endpoint | [Editor walkthrough](guides/editor.en.md) · [Composition contract](architecture/composition.en.md) · [Example files](composition/examples/) |
| Check a flow before generating code | [CLI quickstart](guides/quickstart.en.md) · [Go and Kong limits](requirements/capabilities.en.md) |
| Install or recover a Gateway | [Installation and recovery](guides/installation.en.md) · [Body delegation](guides/jq-delegation.en.md) |
| Review a managed change | [Architecture diagrams](architecture/overview.en.md) · [Management API](architecture/management-api.en.md) |
| Evaluate a release | [Scope and status](requirements/scope.en.md) · [Validation matrix](requirements/validation.en.md) |

## Formats and component references

Check [formats and Go versions](architecture/interfaces.en.md) before building. The following component references are in Traditional Chinese.

- [Module interfaces](architecture/interfaces.md) distinguish Composition YAML, [Gateway IR JSON](architecture/gateway-ir.md), hashed execution plans and HTTP body delegation. Use the [IR prototype](../frontend/README.md) and [codegen](../codegen/README.md) for IR files.
- [OSS lab](../lab/oss/README.md) and [Manager integration](../frontend/manager-integration/README.md) cover local instance editing.
- [OCI assembly](../kong/distribution/README.md), [Helm](../charts/boxer/README.md), [recovery](../charts/boxer/RECOVERY.md) and [signatures](../scripts/distribution/README.md) cover operations.
- [Decisions](architecture/adr/README.md), [jq compatibility](research/jq.md) and [dependencies](research/dependencies.md) explain design choices. Check the [handoff](tracking/handoff/README.md) for remaining work. The [archive](tracking/devlog/README.md) preserves historical experiments.
