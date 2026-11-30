CREATE FUNCTION wrapeo_run_status_v1(run_status text, deadline timestamptz)
RETURNS text
LANGUAGE sql STABLE
RETURN CASE
    WHEN run_status = 'running' AND deadline <= statement_timestamp() THEN 'unknown'
    ELSE run_status
END;

CREATE FUNCTION wrapeo_run_error_v1(run_status text, deadline timestamptz, run_error jsonb)
RETURNS jsonb
LANGUAGE sql STABLE
RETURN CASE
    WHEN run_status = 'running' AND wrapeo_run_status_v1(run_status, deadline) = 'unknown'
        THEN '{"code":"deadline_exceeded","message":"no result received before the run deadline"}'::jsonb
    ELSE run_error
END;

CREATE VIEW analytics_procedures_v1 AS
SELECT id, slug, active_version_id
FROM procedures;

CREATE VIEW analytics_versions_v1 AS
SELECT v.id, v.procedure_id, p.slug, v.parent_version_id, v.manifest::text AS manifest,
       v.source, v.content_digest, v.created_at, p.active_version_id = v.id AS is_active
FROM procedure_versions v
JOIN procedures p ON p.id = v.procedure_id;

CREATE VIEW analytics_runs_v1 AS
SELECT r.id, r.version_id, v.procedure_id, p.slug, r.executor_kind,
       wrapeo_run_status_v1(r.status, r.deadline_at) AS status,
       r.input_json::text AS input, r.output_json::text AS output,
       wrapeo_run_error_v1(r.status, r.deadline_at, r.error)::text AS error,
       r.started_at, r.deadline_at, r.finished_at
FROM runs r
JOIN procedure_versions v ON v.id = r.version_id
JOIN procedures p ON p.id = v.procedure_id;

CREATE INDEX IF NOT EXISTS runs_started_at ON runs (started_at DESC, id DESC);
