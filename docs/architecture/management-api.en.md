# Managed instances and deployment API

[繁體中文](management-api.md) · [Architecture](overview.en.md) · [Editor](../guides/editor.en.md)

The platform registers targets, source revisions and bindings in PostgreSQL. Each workspace currently has one target. Edits are limited to existing jq programs and response status codes on registered aggregate instances.

Serve the editor over same-origin HTTPS with `?mode=managed`. Sign in through `/api/v1/auth/login` and list workspaces with `GET /api/v2/workspaces`. Cookie clients obtain `X-CSRF-Token` from a v2 GET and include it on same-origin writes. Keep Admin credentials on the server.

## Endpoints

Use `/api/v2/workspaces/{workspaceId}` as the base. Substitute `/flows/{flowId}` for `F` and `/deployments/{deploymentId}` for `D`. Treat identifiers as opaque.

| Operation | Minimum role | Contract |
|---|---|---|
| GET /flows | Viewer | Visible flows and target bindings |
| GET /targets/{targetId}/instances/{id} | Viewer | Verify plugin, UUID, Route, workspace and binding. Return snapshot, strong ETag, capabilities and restrictions. Reading does not claim an instance. |
| GET F/draft | Viewer | `sourceYaml`, `draftVersion`, `baseRevision` and strong ETag, or 404 |
| PUT F/draft | Developer | Send `sourceYaml` and `baseRevision`. Create with `If-None-Match: *` or update with `If-Match` and the draft ETag. Retain the returned version and ETag. |
| POST F/validate | Developer | Send `targetId`, `baseline`, `environmentVersion` and exactly one of `draftVersion` or `revisionId`. Review diagnostics, diff, artifact summary and eligibility. Only eligible previews receive a `previewId`. |
| POST F/deployments | Publisher | Confirm `previewId` and `reason` with `Idempotency-Key`. A 202 returns `deploymentId`, status and a Location pointing to D. |
| GET D | Viewer | Status, revision, per-node observations, expected and actual digests, redacted diagnostics and actions |
| POST D/reconcile | Publisher | Supply a reason and `Idempotency-Key`. A 202 queues readback and probes on the same job without reapplying the change. |
| GET F/revisions | Viewer | Immutable versions, publishers, sources and deployment summaries |

## Handle conflicts and recovery

1. Preserve the instance baseline and environment version separately from the draft ETag. Reload and compare after a conflict.
2. The publisher validates under their own identity. jq requires approval for the exact digest. Traditional targets require current atomic-update evidence and a complete node list. The native Admin API alone lacks the required operation. Use external deployment for DB-less sites.
3. Poll Location until `ACTIVE` confirms effectiveness. Follow the returned actions for `UNKNOWN` or `PARTIAL` and reconcile before further changes.
4. To roll back, validate an earlier `revisionId` against the latest baseline and submit the new preview with a fresh key.

See [authentication](../../server/auth.md) and [server checks](../../server/testing.md) in Chinese for platform integration details.
