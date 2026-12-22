# Composition contract

[繁體中文](composition.md) · [Editor](../guides/editor.en.md) · [Target limits](../requirements/capabilities.en.md)

## Three source files

| File | Responsibility |
|---|---|
| [Composition](../composition/examples/composition.yaml) | `apiVersion: boxer/v1`, `kind: Composition`, `metadata.name` and `spec`. The endpoint defines the method and path. The mode and nodes define behavior. `editor.positions` only affects layout. |
| [Environment](../composition/examples/environment.yaml) | Maps logical service names to deployment origins. Revalidate these mappings when changing environments. |
| [TestSuite](../composition/examples/tests.yaml) | Connects the named flow and environment to requests, mock replies, expected calls and responses. |

Keep all three originals. A deployed graph lacks the information needed to reconstruct the project.

## Follow the data

`GET /customers/{id}/overview` supplies `request.path.id` to both calls. The `compose` node binds `customer.body` and `policies.body` to `customer` and `policies`. Its jq expression produces a single object.

```jq
{
  id: .customer.id,
  name: .customer.name,
  activePolicies: [.policies.items[] | select(.active == true) | .id]
}
```

The response reads `inputs.body: compose`. References determine execution order. A conditional reference activates only the chosen source. A separate direct reference to the other source can still trigger it.

| Node | Behavior |
|---|---|
| `call` | Uses a service, method, path and named inputs. Consumers can read `status` and `body`. |
| `jq` | Evaluates named inputs. `single` requires exactly one result, `first` takes the first and `array` collects results. |
| `branch` | A boolean selects `then` or `else`. |
| `switch` | A string, number or boolean becomes a string key in `cases`. Missing keys select `else`. Use strings for identifiers and high-precision values. |
| `merge` | `named` uses `inputs`. `object`, `array` and `byKey` use `branches`. Supply `key` for `byKey`. |
| `service_request` | In proxy mode, prepares the request for the original upstream. The response phase can read `service_response.body`. |
| `response` | Selects a body source, status and headers. |

See the [branch and merge fixture](../../contracts/composition/testdata/targets/flow-control.yaml) and [generation steps](../guides/quickstart.en.md).

## Kong graph limits

A graph allows 50 nodes. `maxCalls` defaults to 30 and cannot exceed 30, including retries and proxying. `maxConcurrent` defaults to 2 and caps at 10. The default deadline is 3,000 ms, with a 10,000 ms graph maximum and 3,000 ms per GET. Requests, individual upstream responses and jq inputs and outputs each have a 256 KiB limit.

Set ingress and upstream size limits separately. Once Kong starts proxying, the graph deadline cannot interrupt the request. Configure Service connect, read and write timeouts and set retries to zero.
