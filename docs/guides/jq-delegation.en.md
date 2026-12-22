# Delegate an HTTP body transformation

[繁體中文](jq-delegation.md) · [Quickstart](quickstart.en.md) · [Installation](installation.en.md)

Use this separate command for one HTTP Route. The command reads an inventory and explicit body programs. Graph intermediates, named inputs and generated Go logic stay with their original engines.

Save the following as `contracts/delegation.yaml` in an isolated copy. It assumes a verified HTTP/1.1 Route. Replace the sample inventory with observations from your environment before deployment.

```yaml
environment:
  target: boxer-jq
  version: 0.1.0
  installed: {boxer-jq: 0.1.0}
  existing: []
  capabilities:
    boxer-jq:
      version: 0.1.0
      verified_bodies: [request, response]
      fields: [request_jq_program, response_jq_program, request_if_media_type,
               response_if_media_type, response_if_status_code,
               request_jq_program_options, response_jq_program_options]
config:
  request_jq_program: '.trace += ["req"]'
  response_jq_program: '.trace += ["res"]'
```

Run from `contracts/`. Validation is silent on success. Export prints one object for the Route plugins array. Errors go to stderr with a nonzero exit status.

```sh
go run ./cmd/boxer-jq-config validate < delegation.yaml
go run ./cmd/boxer-jq-config export < delegation.yaml
```

- Select `boxer-jq` for the community plugin or `jq` for the enterprise plugin. The selected version must match both `installed` and `capabilities`.
- Inventory effective global, Service, Route, Consumer and workflow transformations. List directions already handled in `existing`, for example `[request]`. Delegation rejects duplicate directions. The command relies entirely on your inventory.
- List only verified fields and directions. Check options, defaults, ordering, buffering, visibility and the number of transformations on the actual engine. Recheck after changes to versions, protocols, bindings or plugin combinations.
- `konggen.CompileHTTPDelegation` accepts `HTTPDelegation` with yaml.v3 values and requires at least one program. It preserves explicit false, omissions and array order. The gojq syntax check and community schema restrictions cannot establish runtime compatibility.
