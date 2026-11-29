CREATE TABLE procedures (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    slug text NOT NULL UNIQUE,
    active_version_id uuid NOT NULL
);

CREATE TABLE procedure_versions (
    id uuid PRIMARY KEY,
    procedure_id uuid NOT NULL REFERENCES procedures (id),
    parent_version_id uuid,
    manifest jsonb NOT NULL,
    source text NOT NULL,
    content_digest text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (procedure_id, id),
    FOREIGN KEY (procedure_id, parent_version_id) REFERENCES procedure_versions (procedure_id, id)
);

CREATE UNIQUE INDEX procedure_versions_first_version
    ON procedure_versions (procedure_id) WHERE parent_version_id IS NULL;

ALTER TABLE procedures ADD CONSTRAINT procedures_active_version_fk
    FOREIGN KEY (id, active_version_id) REFERENCES procedure_versions (procedure_id, id)
    DEFERRABLE INITIALLY DEFERRED;
