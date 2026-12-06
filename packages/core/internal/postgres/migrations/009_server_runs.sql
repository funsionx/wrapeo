ALTER TABLE runs
    DROP CONSTRAINT runs_executor_kind_check,
    DROP CONSTRAINT runs_check1,
    DROP CONSTRAINT runs_check,
    ALTER COLUMN started_at DROP NOT NULL,
    ALTER COLUMN deadline_at DROP NOT NULL,
    ADD COLUMN queued_at timestamptz,
    ADD CONSTRAINT runs_executor_kind_check CHECK (executor_kind IN ('local', 'core-http', 'server')),
    ADD CONSTRAINT runs_execution_times CHECK (
        (started_at IS NULL AND deadline_at IS NULL)
        OR (started_at IS NOT NULL AND deadline_at IS NOT NULL AND deadline_at > started_at)
    ),
    ADD CONSTRAINT runs_status_check CHECK (
        (status = 'queued' AND executor_kind = 'server' AND started_at IS NULL AND output IS NULL AND error IS NULL AND finished_at IS NULL)
        OR (status = 'running' AND started_at IS NOT NULL AND output IS NULL AND error IS NULL AND finished_at IS NULL)
        OR (status = 'succeeded' AND started_at IS NOT NULL AND output IS NOT NULL AND error IS NULL AND finished_at IS NOT NULL)
        OR (status IN ('failed', 'unknown') AND output IS NULL AND error IS NOT NULL AND finished_at IS NOT NULL)
    ),
    ADD CONSTRAINT runs_queued_at CHECK ((executor_kind = 'server') = (queued_at IS NOT NULL));

CREATE TABLE run_jobs (
    run_id uuid PRIMARY KEY REFERENCES runs (id),
    enqueued_at timestamptz NOT NULL DEFAULT statement_timestamp(),
    queue_deadline timestamptz NOT NULL DEFAULT (statement_timestamp() + interval '10 minutes'),
    version_requested uuid,
    timeout_ms integer NOT NULL CHECK (timeout_ms BETWEEN 1 AND 300000),
    attempt_id uuid,
    request_count integer NOT NULL DEFAULT 0,
    lease_expires_at timestamptz,
    finished_at timestamptz,
    CHECK (lease_expires_at IS NULL OR attempt_id IS NOT NULL)
);
CREATE INDEX run_jobs_pending ON run_jobs (enqueued_at, run_id) WHERE finished_at IS NULL;
CREATE INDEX runs_version_submission_time ON runs (version_id, COALESCE(queued_at, started_at) DESC, id DESC);

CREATE OR REPLACE VIEW analytics_runs_v1 AS
SELECT r.id, r.version_id, v.procedure_id, p.slug, r.executor_kind,
       CASE WHEN r.executor_kind = 'server' THEN r.status ELSE wrapeo_run_status_v1(r.status, r.deadline_at) END AS status,
       r.input_json::text AS input, r.output_json::text AS output,
       (CASE WHEN r.executor_kind = 'server' THEN r.error ELSE wrapeo_run_error_v1(r.status, r.deadline_at, r.error) END)::text AS error,
       r.started_at, r.deadline_at, r.finished_at, r.queued_at
FROM runs r
JOIN procedure_versions v ON v.id = r.version_id
JOIN procedures p ON p.id = v.procedure_id;
