ALTER TABLE runs DROP CONSTRAINT runs_executor_kind_check,
    ADD CONSTRAINT runs_executor_kind_check CHECK (executor_kind IN ('local', 'core-http'));
