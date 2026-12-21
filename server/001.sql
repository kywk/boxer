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

CREATE TABLE IF NOT EXISTS catalog_services (
    workspace text REFERENCES workspaces, id text, name text NOT NULL,
    mode text NOT NULL CHECK (mode IN ('gateway','direct')),
    root text NOT NULL, credential_ref text NOT NULL,
    PRIMARY KEY (workspace,id)
);
CREATE TABLE IF NOT EXISTS catalog_operations (
    workspace text, service text NOT NULL, id text, path text NOT NULL,
    fields jsonb NOT NULL DEFAULT '[]',
    PRIMARY KEY (workspace,id), UNIQUE (workspace,service,path),
    FOREIGN KEY (workspace,service) REFERENCES catalog_services
);
CREATE TABLE IF NOT EXISTS catalog_grants (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    provider text NOT NULL, operation text NOT NULL, consumer text NOT NULL REFERENCES workspaces,
    status text NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE','REVOKING','REVOKED')),
    created_by text NOT NULL, created_at timestamptz NOT NULL DEFAULT now(),
    revoked_by text, requested_at timestamptz,
    CHECK (provider <> consumer),
    FOREIGN KEY (provider,operation) REFERENCES catalog_operations
);
CREATE UNIQUE INDEX IF NOT EXISTS catalog_shared_name ON catalog_grants(consumer,operation)
    WHERE status <> 'REVOKED';
CREATE TABLE IF NOT EXISTS catalog_dependencies (
    workspace text, flow uuid, revision bigint, operation text,
    provider text NOT NULL, grant_id uuid REFERENCES catalog_grants, credential_ref text NOT NULL,
    PRIMARY KEY (workspace,flow,revision,operation),
    FOREIGN KEY (workspace,flow,revision) REFERENCES revisions,
    FOREIGN KEY (provider,operation) REFERENCES catalog_operations
);
CREATE INDEX IF NOT EXISTS catalog_grant_usage ON catalog_dependencies(grant_id);
CREATE INDEX IF NOT EXISTS catalog_operation_usage ON catalog_dependencies(provider,operation);
CREATE INDEX IF NOT EXISTS catalog_profile_usage ON catalog_dependencies(credential_ref);

-- Seed both upgraded D2 installations and demo workspaces created after migration.
CREATE OR REPLACE FUNCTION catalog_seed_demo() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO catalog_services VALUES ('demo','customers','Customers','gateway','','') ON CONFLICT DO NOTHING;
    INSERT INTO catalog_operations(workspace,service,id,path) VALUES
        ('demo','customers','customer','/customers/{id}'),
        ('demo','customers','policies','/customers/{id}/policies') ON CONFLICT DO NOTHING;
    RETURN NEW;
END $$;
CREATE OR REPLACE TRIGGER catalog_demo AFTER INSERT OR UPDATE OF id ON workspaces
    FOR EACH ROW WHEN (NEW.id='demo') EXECUTE FUNCTION catalog_seed_demo();
UPDATE workspaces SET id=id WHERE id='demo' AND NOT EXISTS
    (SELECT FROM catalog_services WHERE workspace='demo' AND id='customers');

CREATE OR REPLACE VIEW catalog_visible AS
SELECT s.workspace AS provider, s.id AS service, s.name, s.mode, s.root, s.credential_ref,
       o.id, o.path, o.fields, s.workspace AS consumer, NULL::uuid AS grant_id
FROM catalog_services s LEFT JOIN catalog_operations o ON (s.workspace,s.id)=(o.workspace,o.service)
UNION ALL
SELECT s.workspace, s.id, s.name, s.mode, s.root, s.credential_ref,
       o.id, o.path, o.fields, g.consumer, g.id
FROM catalog_grants g JOIN catalog_operations o ON (g.provider,g.operation)=(o.workspace,o.id)
JOIN catalog_services s ON (s.workspace,s.id)=(o.workspace,o.service)
WHERE g.status='ACTIVE';

CREATE TABLE IF NOT EXISTS test_cases (
    workspace text, flow uuid, id uuid DEFAULT gen_random_uuid(),
    data jsonb NOT NULL, editor text NOT NULL,
    PRIMARY KEY (workspace,flow,id),
    FOREIGN KEY (workspace,flow) REFERENCES flows ON DELETE CASCADE
);

ALTER TABLE flows ADD COLUMN IF NOT EXISTS disabled_revision bigint;
ALTER TABLE deployments ADD COLUMN IF NOT EXISTS operation text NOT NULL DEFAULT 'PUBLISH';
ALTER TABLE deployments ADD COLUMN IF NOT EXISTS observations jsonb NOT NULL DEFAULT '[]';
ALTER TABLE deployment_events ADD COLUMN IF NOT EXISTS event_id bigint GENERATED ALWAYS AS IDENTITY;
ALTER TABLE deployment_events ADD COLUMN IF NOT EXISTS observations jsonb NOT NULL DEFAULT '[]';
CREATE UNIQUE INDEX IF NOT EXISTS deployment_event_cursor ON deployment_events(workspace,event_id);

-- Composition snapshots never enter the legacy plan worker.
CREATE TABLE IF NOT EXISTS composition_flows (
    workspace text REFERENCES workspaces, id uuid DEFAULT gen_random_uuid(),
    yaml text NOT NULL, version bigint NOT NULL DEFAULT 1, editor text NOT NULL,
    PRIMARY KEY (workspace,id)
);
CREATE TABLE IF NOT EXISTS composition_exports (
    workspace text, flow uuid, revision bigint, source bigint,
    id uuid NOT NULL DEFAULT gen_random_uuid(), actor text NOT NULL, idem text NOT NULL,
    preview uuid NOT NULL, yaml text NOT NULL, version bigint NOT NULL,
    environment text NOT NULL, artifact jsonb NOT NULL, hash text NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    event_id bigint GENERATED ALWAYS AS IDENTITY,
    PRIMARY KEY (workspace,flow,revision), UNIQUE (workspace,id),
    UNIQUE (workspace,flow,actor,idem),
    FOREIGN KEY (workspace,flow) REFERENCES composition_flows,
    FOREIGN KEY (workspace,flow,source) REFERENCES composition_exports
);
CREATE TABLE IF NOT EXISTS composition_previews (
    workspace text, flow uuid, id uuid DEFAULT gen_random_uuid(),
    version bigint NOT NULL, revision bigint NOT NULL, source bigint,
    environment text NOT NULL, hash text NOT NULL,
    expires_at timestamptz NOT NULL DEFAULT now()+interval '10 minutes',
    PRIMARY KEY (workspace,flow,id),
    FOREIGN KEY (workspace,flow) REFERENCES composition_flows,
    FOREIGN KEY (workspace,flow,source) REFERENCES composition_exports
);

ALTER TABLE composition_previews ADD COLUMN IF NOT EXISTS target text NOT NULL DEFAULT 'kong-export';
ALTER TABLE composition_exports ADD COLUMN IF NOT EXISTS target text NOT NULL DEFAULT 'kong-export';
ALTER TABLE composition_exports ADD COLUMN IF NOT EXISTS status text NOT NULL DEFAULT 'EXPORTED';
ALTER TABLE composition_exports ADD COLUMN IF NOT EXISTS observations jsonb NOT NULL DEFAULT '[]';
ALTER TABLE composition_exports ADD COLUMN IF NOT EXISTS route_id text;
ALTER TABLE composition_exports ADD COLUMN IF NOT EXISTS plugin_id text;
ALTER TABLE composition_exports ADD COLUMN IF NOT EXISTS graph jsonb;
ALTER TABLE composition_exports ADD COLUMN IF NOT EXISTS destination text;

-- F4 registrations are provisioned by the platform, never inferred from v1
-- or earlier composition exports. One isolated Admin root per workspace.
CREATE TABLE IF NOT EXISTS managed_targets (
    workspace text PRIMARY KEY REFERENCES workspaces, target text NOT NULL,
    admin_root text UNIQUE NOT NULL, topology text NOT NULL,
    runtime_version text NOT NULL DEFAULT '', write_proof text NOT NULL DEFAULT '',
    proof_until timestamptz NOT NULL DEFAULT '-infinity',
    UNIQUE(workspace,target)
);
CREATE TABLE IF NOT EXISTS managed_revisions (
    workspace text REFERENCES workspaces, flow text, revision text,
    source_yaml text NOT NULL, actor text NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(workspace,flow,revision)
);
CREATE TABLE IF NOT EXISTS managed_bindings (
    workspace text, flow text, target text NOT NULL, instance uuid NOT NULL, route uuid NOT NULL,
    current_revision text NOT NULL, environment_version text NOT NULL,
    policy_version text NOT NULL, suite_yaml text NOT NULL DEFAULT '',
    approved_artifacts jsonb NOT NULL DEFAULT '[]',
    PRIMARY KEY(workspace,flow,target), UNIQUE(workspace,target,instance), UNIQUE(workspace,target,route),
    FOREIGN KEY(workspace,target) REFERENCES managed_targets(workspace,target),
    FOREIGN KEY(workspace,flow,current_revision) REFERENCES managed_revisions
);
CREATE TABLE IF NOT EXISTS managed_drafts (
    workspace text, flow text, version text NOT NULL, base_revision text NOT NULL,
    source_yaml text NOT NULL, editor text NOT NULL, PRIMARY KEY(workspace,flow),
    FOREIGN KEY(workspace,flow,base_revision) REFERENCES managed_revisions
);
CREATE TABLE IF NOT EXISTS managed_previews (
    id text PRIMARY KEY, workspace text NOT NULL, flow text NOT NULL, target text NOT NULL,
    actor text NOT NULL, evidence jsonb NOT NULL, candidate jsonb NOT NULL,
    expires_at timestamptz NOT NULL,
    FOREIGN KEY(workspace,flow,target) REFERENCES managed_bindings
);

-- Nonempty inventory explicitly opts into the atomic platform protocol.
ALTER TABLE managed_targets ADD COLUMN IF NOT EXISTS expected_nodes jsonb NOT NULL DEFAULT '[]';
CREATE TABLE IF NOT EXISTS managed_jobs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace text NOT NULL, flow text NOT NULL, target text NOT NULL,
    instance uuid NOT NULL, route uuid NOT NULL, admin_root text NOT NULL,
    expected_nodes jsonb NOT NULL, preview text NOT NULL REFERENCES managed_previews,
    revision text NOT NULL, previous text NOT NULL, actor text NOT NULL,
    status text NOT NULL, checking boolean NOT NULL DEFAULT false,
    actual text NOT NULL DEFAULT '', observations jsonb NOT NULL DEFAULT '[]',
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY(workspace,flow,target) REFERENCES managed_bindings,
    FOREIGN KEY(workspace,flow,revision) REFERENCES managed_revisions,
    UNIQUE(workspace,flow,revision)
);
CREATE UNIQUE INDEX IF NOT EXISTS managed_one_instance ON managed_jobs(workspace,target,instance)
 WHERE status NOT IN ('ACTIVE','FAILED');
CREATE UNIQUE INDEX IF NOT EXISTS managed_one_route ON managed_jobs(workspace,target,route)
 WHERE status NOT IN ('ACTIVE','FAILED');
CREATE TABLE IF NOT EXISTS managed_requests (
    request_id bigint GENERATED ALWAYS AS IDENTITY,
    workspace text, target text, flow text, operation text, actor text, key_hash text,
    request_hash text NOT NULL, deployment uuid NOT NULL REFERENCES managed_jobs,
    reason text NOT NULL, recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(workspace,target,flow,operation,actor,key_hash)
);
CREATE TABLE IF NOT EXISTS managed_events (
    event_id bigint PRIMARY KEY DEFAULT nextval(pg_get_serial_sequence('composition_exports','event_id')),
    deployment uuid NOT NULL REFERENCES managed_jobs, actor text NOT NULL,
    operation text NOT NULL, reason text NOT NULL, status text NOT NULL,
    actual text NOT NULL, observations jsonb NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX IF NOT EXISTS managed_request_history ON managed_requests(deployment,request_id DESC);
CREATE INDEX IF NOT EXISTS managed_pending ON managed_jobs(created_at)
 WHERE checking OR status IN ('QUEUED','APPLYING','CP_ACCEPTED','SYNCING');
