# Go and Kong target limits

[繁體中文](capabilities.md) · [CLI commands](../guides/quickstart.en.md) · [Release scope](scope.en.md)

Run `boxer validate` once per target. A mock pass checks the fixture. Static validation checks whether the generator can preserve the workflow. Verify the deployed service separately.

| Feature | Go | Kong boxer |
|---|---|---|
| Customer Overview, jq, branch, switch, merge, response | Service | Aggregate graph |
| Call inputs | Can include a body | GET only, no custom request headers, every input maps to a whole path segment |
| Repeated parameter in one path | Rejected | Rejected |
| Output | Go package and `cmd/server` | `kong.yaml` and `dependencies.yaml` |

Kong aggregate requires a GET Route and skips its original upstream. Proxy can bind to a Route or Service and supports GET, POST, PUT, PATCH and DELETE. Its graph calls still use GET. The [Kong validator](../../contracts/composition/konggen/capabilities.go) also checks jq size, response headers and supported fields.

## Diagnose a rejected generation

Start each change independently from [Customer Overview](../composition/examples/composition.yaml) and the [sample environment](../composition/examples/environment.yaml).

| Change | Shared checks | Kong |
|---|---|---|
| Add valid `spec.onError.jq` | Pass | Reject. The graph cannot retain this handler. |
| Use invalid jq such as `[` there | Reject | Skipped |
| Add `body: request.body` to customer inputs | Pass | Reject. The path has no `{body}` segment. |
| Replace `{id}` in the customer call with `{body}` and set its only input to `body: request.path.id` | Pass | Pass. The key names a path parameter. |
| Keep the original response `inputs.body` | Pass | Pass. The restriction applies to calls. |
| Combine a supported and unsupported flow with distinct names and routes | Pass for valid shared semantics | Reject the whole batch |

Both generators reject repeated complete parameters in a single [endpoint](../../contracts/composition/testdata/targets/repeated.yaml) or [call](../../contracts/composition/testdata/targets/repeated-call.yaml) even when shared checks pass. Names are case-sensitive and scoped to each path. A Kong target rejection exits with code 4. Fix the source and regenerate the full batch.
