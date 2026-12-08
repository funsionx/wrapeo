package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"wrapeo/internal/runlog"

	"github.com/jackc/pgx/v5"
)

var ErrRunConflict = errors.New("run ID or result conflicts with the recorded run")

// Read compact JSON, since JSONB can expand a short exponent into hundreds of digits.
// An expired unfinished run is projected as unknown. Its stored state can still
// accept a result, unlike a recorded terminal outcome.
const runStatusSQL = `CASE WHEN executor_kind = 'server' THEN status ELSE wrapeo_run_status_v1(status, deadline_at) END`
const runErrorSQL = `CASE WHEN executor_kind = 'server' THEN error ELSE wrapeo_run_error_v1(status, deadline_at, error) END`
const runColumns = `id, version_id, executor_kind,
    ` + runStatusSQL + `, input_json, output_json, ` + runErrorSQL + `, started_at, deadline_at, finished_at, queued_at`

func (s Store) VersionManifest(ctx context.Context, versionID string, owner *string) (json.RawMessage, error) {
	var manifest json.RawMessage
	err := s.DB.QueryRow(ctx, `
		SELECT v.manifest FROM procedure_versions v JOIN procedures p ON p.id = v.procedure_id
		WHERE v.id = $1 AND wrapeo_can_read_version_v1(p.protected, v.id, $2)`, versionID, owner).Scan(&manifest)
	return manifest, err
}

func (s Store) RegisterRun(ctx context.Context, request runlog.Registration, owner *string) (runlog.Record, bool, error) {
	row := s.DB.QueryRow(ctx, `
		INSERT INTO runs (id, version_id, executor_kind, status, input_json, started_at, deadline_at, agent_token_id)
		SELECT $1, v.id, $3, 'running', $4, now(), now() + $5::integer * interval '1 millisecond', $6
		FROM procedure_versions v JOIN procedures p ON p.id = v.procedure_id
		WHERE v.id = $2 AND wrapeo_can_read_version_v1(p.protected, v.id, $6)
		  AND NOT v.uses_credentials
          AND $3 = 'local'
		ON CONFLICT (id) DO NOTHING
		RETURNING `+runColumns, request.RunID, request.VersionID, request.ExecutorKind, request.Input, request.TimeoutMS, owner)
	record, err := scanRun(row)
	if !errors.Is(err, pgx.ErrNoRows) {
		return record, err == nil, err
	}
	// A rejected insert or an existing ID can only resolve to an accessible run.
	record, err = s.Run(ctx, request.RunID, owner)
	if err == nil && !record.MatchesRegistration(request) {
		err = ErrRunConflict
	}
	return record, false, err
}

func (s Store) Run(ctx context.Context, id string, owner *string) (runlog.Record, error) {
	return scanRun(s.DB.QueryRow(ctx, `
		SELECT `+runColumns+` FROM runs r WHERE id = $1 AND ($2::uuid IS NULL OR (
			r.agent_token_id = $2 AND EXISTS (
				SELECT 1 FROM procedure_versions v JOIN procedures p ON p.id = v.procedure_id
				WHERE v.id = r.version_id AND wrapeo_can_read_version_v1(p.protected OR r.executor_kind = 'core-http', v.id, $2)
			)
		))`, id, owner))
}

func (s Store) FinishRun(ctx context.Context, id string, result runlog.Result, owner *string) (runlog.Record, error) {
	row := s.DB.QueryRow(ctx, `
		UPDATE runs r SET status = $2, output_json = $3, error = $4, finished_at = now()
		WHERE id = $1 AND status = 'running' AND ($5::uuid IS NULL OR (
			r.agent_token_id = $5 AND EXISTS (
				SELECT 1 FROM procedure_versions v JOIN procedures p ON p.id = v.procedure_id
				WHERE v.id = r.version_id AND wrapeo_can_read_version_v1(p.protected, v.id, $5)
			)
		))
		RETURNING `+runColumns, id, result.Status, result.Output, result.Error, owner)
	record, err := scanRun(row)
	if !errors.Is(err, pgx.ErrNoRows) {
		return record, err
	}
	record, err = s.Run(ctx, id, owner)
	if err == nil && !record.MatchesResult(result) {
		err = ErrRunConflict
	}
	return record, err
}

func scanRun(row pgx.Row) (runlog.Record, error) {
	var record runlog.Record
	var start, deadline *time.Time
	err := row.Scan(&record.RunID, &record.VersionID, &record.ExecutorKind, &record.Status,
		&record.Input, &record.Output, &record.Error, &start, &deadline, &record.FinishedAt, &record.QueuedAt)
	if start != nil {
		record.StartedAt = *start
	}
	if deadline != nil {
		record.DeadlineAt = *deadline
	}
	return record, err
}
