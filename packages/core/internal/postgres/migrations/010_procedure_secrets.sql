ALTER TABLE procedure_versions ADD COLUMN uses_credentials boolean NOT NULL DEFAULT false;

CREATE OR REPLACE FUNCTION wrapeo_can_read_version_v1(is_protected boolean, version uuid, agent uuid)
RETURNS boolean
LANGUAGE sql STABLE
RETURN agent IS NULL OR (
    NOT is_protected AND NOT EXISTS (
        SELECT 1 FROM procedure_versions v WHERE v.id = version AND v.uses_credentials
    )
) OR EXISTS (
    SELECT 1 FROM procedure_access_grants WHERE version_id = version AND agent_token_id = agent
);

CREATE OR REPLACE VIEW analytics_procedures_v1 AS
SELECT p.id, p.slug, p.active_version_id, p.protected OR EXISTS (
    SELECT 1 FROM procedure_versions v WHERE v.id = p.active_version_id AND v.uses_credentials
) AS protected, p.protected AS protection_enabled
FROM procedures p;

CREATE OR REPLACE VIEW analytics_versions_v1 AS
SELECT v.id, v.procedure_id, p.slug, v.parent_version_id, v.manifest::text AS manifest,
       v.source, v.content_digest, v.created_at, p.active_version_id = v.id AS is_active,
       v.uses_credentials
FROM procedure_versions v JOIN procedures p ON p.id = v.procedure_id;

CREATE TABLE secret_principals (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid()
);
ALTER TABLE agent_tokens ADD COLUMN secret_principal_id uuid REFERENCES secret_principals(id);

CREATE TABLE secret_invitations (
    digest bytea PRIMARY KEY CHECK (octet_length(digest) = 32),
    agent_token_id uuid NOT NULL REFERENCES agent_tokens(id),
    expires_at timestamptz NOT NULL
);
CREATE TABLE secret_sessions (
    digest bytea PRIMARY KEY CHECK (octet_length(digest) = 32),
    agent_token_id uuid NOT NULL REFERENCES agent_tokens(id),
    expires_at timestamptz NOT NULL
);
CREATE TABLE procedure_secret_approvals (
    version_id uuid PRIMARY KEY REFERENCES procedure_versions(id),
    approved_at timestamptz NOT NULL DEFAULT statement_timestamp()
);
CREATE TABLE procedure_secrets (
    procedure_id uuid NOT NULL REFERENCES procedures(id),
    principal_id uuid NOT NULL REFERENCES secret_principals(id),
    name text NOT NULL CHECK (name ~ '^[A-Z_][A-Z0-9_]{0,63}$'),
    binding text NOT NULL,
    key_id text NOT NULL,
    ciphertext bytea NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    PRIMARY KEY (procedure_id, principal_id, name, binding)
);
CREATE TABLE procedure_secret_events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    procedure_id uuid NOT NULL REFERENCES procedures(id),
    principal_id uuid NOT NULL REFERENCES secret_principals(id),
    agent_token_id uuid NOT NULL REFERENCES agent_tokens(id),
    name text NOT NULL,
    action text NOT NULL CHECK (action IN ('set','delete')),
    created_at timestamptz NOT NULL DEFAULT statement_timestamp()
);
