CREATE TABLE runs (
    id uuid PRIMARY KEY,
    version_id uuid NOT NULL REFERENCES procedure_versions (id),
    executor_kind text NOT NULL CHECK (executor_kind = 'local'),
    status text NOT NULL,
    input_json json NOT NULL CHECK (octet_length(input_json::text) <= 1048576),
    output_json json CHECK (octet_length(output_json::text) <= 1048576),
    input jsonb GENERATED ALWAYS AS (input_json::jsonb) STORED NOT NULL,
    output jsonb GENERATED ALWAYS AS (output_json::jsonb) STORED,
    error jsonb,
    started_at timestamptz NOT NULL,
    deadline_at timestamptz NOT NULL,
    finished_at timestamptz,
    CHECK (deadline_at > started_at),
    CHECK (
        (status = 'running' AND output IS NULL AND error IS NULL AND finished_at IS NULL)
        OR (status = 'succeeded' AND output IS NOT NULL AND error IS NULL AND finished_at IS NOT NULL)
        OR (status IN ('failed', 'unknown') AND output IS NULL AND error IS NOT NULL AND finished_at IS NOT NULL)
    )
);

CREATE INDEX runs_version_time ON runs (version_id, started_at DESC, id DESC);
