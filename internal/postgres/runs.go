package postgres

import (
	"context"
	"encoding/json"
	"errors"

	"wrapeo/internal/runlog"

	"github.com/jackc/pgx/v5"
)

var ErrRunConflict = errors.New("run ID or result conflicts with the recorded run")

// Read compact JSON, since JSONB can expand a short exponent into hundreds of digits.
// An expired unfinished run is projected as unknown. Its stored state can still
// accept a result, unlike a recorded terminal outcome.
const expiredRun = `status = 'running' AND deadline_at <= statement_timestamp()`
const runStatusSQL = `CASE WHEN ` + expiredRun + ` THEN 'unknown' ELSE status END`
const runErrorSQL = `CASE WHEN ` + expiredRun + ` THEN
    '{"code":"deadline_exceeded","message":"no result received before the run deadline"}'::jsonb ELSE error END`
const runColumns = `id, version_id, executor_kind,
    ` + runStatusSQL + `, input_json, output_json, ` + runErrorSQL + `, started_at, deadline_at, finished_at`

func (s Store) VersionManifest(ctx context.Context, versionID string) (json.RawMessage, error) {
	var manifest json.RawMessage
	err := s.DB.QueryRow(ctx, `SELECT manifest FROM procedure_versions WHERE id = $1`, versionID).Scan(&manifest)
	return manifest, err
}

func (s Store) RegisterRun(ctx context.Context, request runlog.Registration) (runlog.Record, bool, error) {
	row := s.DB.QueryRow(ctx, `
		INSERT INTO runs (id, version_id, executor_kind, status, input_json, started_at, deadline_at)
		VALUES ($1, $2, $3, 'running', $4, now(), now() + $5::integer * interval '1 millisecond')
		ON CONFLICT (id) DO NOTHING
		RETURNING `+runColumns, request.RunID, request.VersionID, request.ExecutorKind, request.Input, request.TimeoutMS)
	record, err := scanRun(row)
	if !errors.Is(err, pgx.ErrNoRows) {
		return record, err == nil, err
	}
	// The conflicting insert has committed by the time ON CONFLICT returns.
	record, err = s.Run(ctx, request.RunID)
	if err == nil && !record.MatchesRegistration(request) {
		err = ErrRunConflict
	}
	return record, false, err
}

func (s Store) Run(ctx context.Context, id string) (runlog.Record, error) {
	return scanRun(s.DB.QueryRow(ctx, `SELECT `+runColumns+` FROM runs WHERE id = $1`, id))
}

func (s Store) FinishRun(ctx context.Context, id string, result runlog.Result) (runlog.Record, error) {
	row := s.DB.QueryRow(ctx, `
		UPDATE runs SET status = $2, output_json = $3, error = $4, finished_at = now()
		WHERE id = $1 AND status = 'running'
		RETURNING `+runColumns, id, result.Status, result.Output, result.Error)
	record, err := scanRun(row)
	if !errors.Is(err, pgx.ErrNoRows) {
		return record, err
	}
	record, err = s.Run(ctx, id)
	if err == nil && !record.MatchesResult(result) {
		err = ErrRunConflict
	}
	return record, err
}

func scanRun(row pgx.Row) (runlog.Record, error) {
	var record runlog.Record
	err := row.Scan(&record.RunID, &record.VersionID, &record.ExecutorKind, &record.Status,
		&record.Input, &record.Output, &record.Error, &record.StartedAt, &record.DeadlineAt, &record.FinishedAt)
	return record, err
}
