ALTER TABLE procedures ADD COLUMN protected boolean NOT NULL DEFAULT false;

CREATE TABLE procedure_access_grants (
    version_id uuid NOT NULL REFERENCES procedure_versions(id),
    agent_token_id uuid NOT NULL REFERENCES agent_tokens(id),
    PRIMARY KEY (version_id, agent_token_id)
);

CREATE FUNCTION wrapeo_can_read_version_v1(is_protected boolean, version uuid, agent uuid)
RETURNS boolean
LANGUAGE sql STABLE
RETURN agent IS NULL OR NOT is_protected OR EXISTS (
    SELECT 1 FROM procedure_access_grants
    WHERE version_id = version AND agent_token_id = agent
);

CREATE OR REPLACE VIEW analytics_procedures_v1 AS
SELECT id, slug, active_version_id, protected
FROM procedures;
