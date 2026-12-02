CREATE TABLE agent_tokens (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    token_digest bytea NOT NULL UNIQUE CHECK (octet_length(token_digest) = 32),
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
    scopes text[] NOT NULL CHECK (cardinality(scopes) BETWEEN 1 AND 4),
    created_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    CHECK (expires_at > created_at)
);

CREATE INDEX agent_tokens_created_at ON agent_tokens(created_at DESC, id DESC);
ALTER TABLE runs ADD COLUMN agent_token_id uuid REFERENCES agent_tokens(id);
