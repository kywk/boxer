# How Boxer runs an API

[繁體中文](overview.md) · [Composition](composition.en.md) · [Installation](../guides/installation.en.md) · [Release scope](../requirements/scope.en.md)

## Authoring and runtime

```mermaid
flowchart TB
  Editor["Low-code editor + WASM"] --> Source["Composition + Environment + TestSuite"]
  Source --> CLI["Validate and generate"]
  CLI --> Go["Go service"]
  CLI --> Files["Kong configuration + dependencies"]
  Files --> Pipeline["Site deployment pipeline"]
  Manager["Manager adapter"] -.-> Editor
  Editor -.-> API["Management API"]
  API --> DB["Drafts, revisions, jobs and audit"]
  API -.-> Writer["Authorized platform writer"]
  Writer --> Config["Active node configuration"]
  Pipeline --> Config
  Config --> Plugin["boxer plugin"]
  Request["Client"] --> Route["Kong Route"] --> Plugin
  Plugin --> Worker["Local isolated jq worker"]
  Worker --> Plugin
  Plugin --> Services["Approved HTTP services"]
  Plugin -->|aggregate| Response["Direct response"]
  Plugin -->|proxy| Upstream["Kong forwards once"]
```

Each target has one configuration writer. A GitOps pipeline can own the complete DB-less site. A managed deployment requires [platform checks](management-api.en.md). The browser holds no Kong Admin credentials. Mocks, drafts and canvas coordinates stay outside the request path.

Gateway nodes serve the loaded configuration during a management outage. New deployments pause. A failed jq worker ends that computation under the error contract. A restart still requires the configuration source for the chosen topology.

## Install before publishing

```mermaid
flowchart LR
  Source["Pinned source"] --> Lua["Lua tar or rock"]
  Source --> Worker["Worker for target CPU"]
  Lua --> Bundle["Verify digests and versions"]
  Worker --> Bundle
  Bundle --> Node["Existing node or derived image"]
  Node --> Check{"Preflight passes?"}
  Check -->|Yes| Canary["Isolated traffic test"]
  Check -->|No| Stop["Hold rollout"]
  Canary --> Match{"All nodes agree?"}
  Match -->|Yes| Enable["Enable new configuration"]
  Match -->|No| Stop
```

Installation puts compatible code and permissions on every node. Publishing changes the configuration. During a mixed-version rollout, use only capabilities supported by every node. Test new semantics on an isolated site when nodes share a database. Check ownership and fingerprints before restoring a previous version.

## From draft to traffic

```mermaid
sequenceDiagram
  actor Author
  participant UI as Editor
  participant API as Management API
  participant Job as Deployment job
  participant Kong as Platform
  Author->>UI: Select a bound instance
  UI->>API: Read baseline and capabilities
  alt Writes unavailable
    API-->>UI: Return restrictions and permitted actions
  else Managed edit allowed
    UI->>API: Save conditionally and validate
    API-->>UI: Return diff and eligible preview
    Author->>UI: Confirm diff and reason
    UI->>API: Submit preview and idempotency key
    API-->>UI: 202 and deployment ID
    Job->>Kong: Recheck baseline and apply guarded update
    Job->>Kong: Read each node and probe traffic
    UI->>API: Poll job
    API-->>UI: Status and evidence
  end
```

Only `ACTIVE` confirms deployment. Keep the job ID after a timeout. Reconcile uncertain results by reading and probing. A rollback uses a new preview and job. Offline YAML editing bypasses this sequence.
