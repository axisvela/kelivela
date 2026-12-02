CREATE SCHEMA IF NOT EXISTS kelivela;

CREATE TABLE IF NOT EXISTS kelivela.sandboxes (
    id text PRIMARY KEY,
    tenant_id text NOT NULL,
    subject_id text NOT NULL,
    state text NOT NULL,
    revision bigint NOT NULL,
    template_id text NOT NULL,
    template_version text NOT NULL,
    created_at timestamptz NOT NULL,
    expires_at timestamptz,
    closed_at timestamptz,
    capabilities jsonb NOT NULL,
    limits jsonb NOT NULL,
    controls jsonb,
    error jsonb,
    provider_id text NOT NULL DEFAULT '',
    creation_token text NOT NULL,
    ttl_seconds bigint NOT NULL,
    required_controls jsonb NOT NULL
);

CREATE TABLE IF NOT EXISTS kelivela.operations (
    id text PRIMARY KEY,
    sandbox_id text NOT NULL REFERENCES kelivela.sandboxes(id),
    tenant_id text NOT NULL,
    subject_id text NOT NULL,
    kind text NOT NULL,
    state text NOT NULL,
    revision bigint NOT NULL,
    stop_evidence text NOT NULL DEFAULT '',
    exit_code integer,
    stdout text NOT NULL DEFAULT '',
    stderr text NOT NULL DEFAULT '',
    truncated boolean NOT NULL DEFAULT false,
    error jsonb,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    execution_token text NOT NULL,
    request jsonb NOT NULL
);

CREATE INDEX IF NOT EXISTS operations_sandbox_idx
    ON kelivela.operations (sandbox_id, state);

CREATE TABLE IF NOT EXISTS kelivela.idempotency (
    tenant_id text NOT NULL,
    subject_id text NOT NULL,
    action text NOT NULL,
    key text NOT NULL,
    digest text NOT NULL,
    resource_kind text NOT NULL,
    resource_id text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, subject_id, action, key)
);
