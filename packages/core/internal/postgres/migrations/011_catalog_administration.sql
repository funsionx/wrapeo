ALTER TABLE procedures
    ADD COLUMN deleted_at timestamptz,
    ADD COLUMN access_revision bigint NOT NULL DEFAULT 0;

ALTER TABLE agent_tokens
    ADD COLUMN archived_at timestamptz,
    ADD CONSTRAINT agent_token_archive_requires_revocation
        CHECK (archived_at IS NULL OR revoked_at IS NOT NULL);

CREATE OR REPLACE FUNCTION wrapeo_can_read_version_v1(is_protected boolean, version uuid, agent uuid)
RETURNS boolean
LANGUAGE sql STABLE
RETURN NOT EXISTS (
    SELECT 1 FROM procedure_versions v JOIN procedures p ON p.id = v.procedure_id
    WHERE v.id = version AND p.deleted_at IS NOT NULL
) AND (
    agent IS NULL OR (
        NOT is_protected AND NOT EXISTS (
            SELECT 1 FROM procedure_versions v WHERE v.id = version AND v.uses_credentials
        )
    ) OR EXISTS (
        SELECT 1 FROM procedure_access_grants WHERE version_id = version AND agent_token_id = agent
    )
);

CREATE OR REPLACE VIEW analytics_procedures_v1 AS
SELECT p.id, p.slug, p.active_version_id, p.protected OR EXISTS (
    SELECT 1 FROM procedure_versions v WHERE v.id = p.active_version_id AND v.uses_credentials
) AS protected, p.protected AS protection_enabled
FROM procedures p
WHERE p.deleted_at IS NULL;
