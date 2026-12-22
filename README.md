# Boxer

**English** · [繁體中文](README.zh-TW.md) · [Documentation](docs/README.en.md)

Boxer combines several HTTP APIs into one endpoint. Connect calls in the low-code editor, use jq to shape the response, and test the flow with mock data. The same `boxer/v1` YAML can generate a Go service or a Kong configuration, subject to [target limits](docs/requirements/capabilities.en.md).

## One request, two services

For `GET /customers/C001/overview`, the customer service returns Alice and the policy service returns two policies. Select `compose` to see how the two response bodies map to jq inputs. The filter keeps only the active policy. The `result` node sends the combined response.

![Boxer Flow view with customer and policies feeding compose, then result. The inspector shows both input mappings.](docs/images/flow.png)

```json
{"activePolicies":["P001"],"id":"C001","name":"Alice"}
```

[Start the editor](docs/guides/quickstart.en.md#start-the-editor) · [Follow the illustrated walkthrough](docs/guides/editor.en.md) · [Try conditional branches](docs/guides/editor.en.md#choose-a-branch)

## Run the same example from a terminal

Start at the root of a working copy with Go 1.23 and access to the Go modules on the first run. All upstream calls use mocks.

```sh
cd contracts
d=../docs/composition/examples
go run ./cmd/boxer simulate "$d/composition.yaml" --env "$d/environment.yaml" --suite "$d/tests.yaml" --case active-only
```

Expect HTTP 200 and the body above. The [CLI quickstart](docs/guides/quickstart.en.md#validate-and-test) also checks call counts and generates both targets.

## Where to go next

| Goal | Guide |
|---|---|
| Understand references, branches and merges | [Composition](docs/architecture/composition.en.md) |
| Choose a runtime or deployment path | [Architecture](docs/architecture/overview.en.md) |
| Install the Kong plugin and its jq worker | [Installation and recovery](docs/guides/installation.en.md) |
| Review and publish a shared draft | [Management API](docs/architecture/management-api.en.md) |

**Release status** — Internal candidate builds are available from source. Public distribution is pending. See [scope and verification](docs/requirements/scope.en.md) for tested configurations and remaining work.
