CREATE TABLE IF NOT EXISTS workspaces (
    id text PRIMARY KEY, name text NOT NULL
);
CREATE TABLE IF NOT EXISTS sessions (
    digest text PRIMARY KEY, actor text NOT NULL, expires_at timestamptz NOT NULL
);
CREATE TABLE IF NOT EXISTS memberships (
    workspace text REFERENCES workspaces, actor text,
    role text NOT NULL CHECK (role IN ('Viewer','Developer','Publisher','Admin')),
    PRIMARY KEY (workspace, actor)
);
CREATE TABLE IF NOT EXISTS flows (
    workspace text REFERENCES workspaces, id uuid DEFAULT gen_random_uuid(),
    draft jsonb NOT NULL, editor text NOT NULL,
    active bigint, route_id text, plugin_id text,
    PRIMARY KEY (workspace,id),
    UNIQUE (workspace,route_id), UNIQUE (workspace,plugin_id)
);
CREATE TABLE IF NOT EXISTS revisions (
    workspace text, flow uuid, revision bigint, source bigint,
    snapshot jsonb NOT NULL, plan text NOT NULL, hash text NOT NULL,
    PRIMARY KEY (workspace,flow,revision),
    FOREIGN KEY (workspace,flow) REFERENCES flows,
    FOREIGN KEY (workspace,flow,source) REFERENCES revisions
);
CREATE TABLE IF NOT EXISTS deployments (
    workspace text, id uuid DEFAULT gen_random_uuid(), flow uuid NOT NULL,
    revision bigint NOT NULL, previous bigint, actor text NOT NULL,
    idem text NOT NULL, request_hash text NOT NULL,
    status text NOT NULL DEFAULT 'QUEUED', lease_until timestamptz, attempt int NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace,id),
    FOREIGN KEY (workspace,flow,revision) REFERENCES revisions,
    FOREIGN KEY (workspace,flow,previous) REFERENCES revisions,
    UNIQUE (workspace,actor,flow,idem)
);
CREATE UNIQUE INDEX IF NOT EXISTS one_pending ON deployments(workspace,flow)
    WHERE status NOT IN ('ACTIVE','FAILED');
CREATE TABLE IF NOT EXISTS deployment_events (
    workspace text, deployment uuid, actor text NOT NULL, status text NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY (workspace,deployment) REFERENCES deployments
);
