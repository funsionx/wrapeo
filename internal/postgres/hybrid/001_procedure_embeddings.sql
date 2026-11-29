CREATE TABLE procedure_embeddings (
    profile_id text NOT NULL,
    version_id uuid NOT NULL REFERENCES procedure_versions (id) ON DELETE CASCADE,
    dimensions integer NOT NULL CHECK (dimensions BETWEEN 1 AND 16000),
    embedding vector,
    attempts integer NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    attempt_token uuid,
    lease_until timestamptz,
    PRIMARY KEY (profile_id, version_id),
    CHECK ((attempt_token IS NULL) = (lease_until IS NULL)),
    CHECK (embedding IS NULL OR (vector_dims(embedding) = dimensions AND attempt_token IS NULL))
);

CREATE INDEX procedure_embeddings_pending
    ON procedure_embeddings (profile_id, next_attempt_at, version_id) WHERE embedding IS NULL;
