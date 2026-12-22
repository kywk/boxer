# Formats and module boundaries

[繁體中文](interfaces.md) · [Documentation](../README.en.md)

Choose the tool that owns your input. Renaming a file cannot convert between these formats.

| Input | Tool | Result |
|---|---|---|
| [Composition YAML](composition.en.md) | [Shared editor](../guides/editor.en.md) or [Boxer CLI](../guides/quickstart.en.md) | Go project or declarative Kong configuration and dependencies |
| Gateway IR v1.0 JSON | [IR prototype](../../frontend/README.md) and [codegen](../../codegen/README.md) | Standalone Go handler or Kong Lua template for the supported subset |
| `config.plan` and `plan_hash` | [boxer-plan](../../contracts/cmd/boxer-plan/) | Check the version and digest against the original JSON string |
| [Body delegation YAML](../guides/jq-delegation.en.md) | `boxer-jq-config` | One plugin configuration for a Route |

## Build the right component

| Module | Go directive | Responsibility |
|---|---|---|
| [contracts](../../contracts/go.mod) | 1.23 | CLI, WASM engine and Composition generators |
| [codegen](../../codegen/go.mod) | 1.26.1 | Gateway IR templates and migration |
| [server](../../server/go.mod) | 1.27 | Authentication, authorization, drafts and deployment jobs |

The standalone editor builds from `frontend/b1` with `npm run build:editor`. To inspect Gateway IR, start `npm run dev` from `frontend` after `npm ci` and open `/?prototype`. Use **Import IR** with the [user profile example](../../codegen/testdata/flow-user-profile.json). The mock panel reads synthetic inputs. The Go and Lua export buttons require the separate codegen service.

The Manager adapter opens a specific instance. The [management service](management-api.en.md) checks its binding and controls writes. On the Gateway, the plugin calls approved services and a local worker evaluates jq. See [architecture](overview.en.md) for the deployment paths.
