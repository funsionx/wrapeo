package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"wrapeo/internal/runlog"
)

func (s Store) ListRuns(ctx context.Context, slug string, cursor *runlog.Cursor, count int, owner *string) ([]runlog.Summary, error) {
	var procedureID string
	if err := s.DB.QueryRow(ctx, `SELECT id FROM procedures WHERE slug = $1`, slug).Scan(&procedureID); err != nil {
		return nil, err
	}
	var afterTime *time.Time
	var afterID *string
	if cursor != nil {
		afterTime, afterID = &cursor.StartedAt, &cursor.RunID
	}
	rows, err := s.DB.Query(ctx, `
		SELECT r.id, version_id, executor_kind, `+runStatusSQL+`, `+runErrorSQL+`, started_at, deadline_at, finished_at
		FROM procedure_versions v
		JOIN runs r ON r.version_id = v.id
		WHERE v.procedure_id = $1 AND ($2::timestamptz IS NULL OR (r.started_at, r.id) < ($2, $3::uuid))
		    AND ($5::uuid IS NULL OR r.agent_token_id = $5)
		ORDER BY r.started_at DESC, r.id DESC
		LIMIT $4`, procedureID, afterTime, afterID, count, owner)
	if err != nil {
		return nil, err
	}
	return pgx.AppendRows(make([]runlog.Summary, 0, count), rows, func(row pgx.CollectableRow) (runlog.Summary, error) {
		var run runlog.Summary
		err := row.Scan(&run.RunID, &run.VersionID, &run.ExecutorKind, &run.Status, &run.Error,
			&run.StartedAt, &run.DeadlineAt, &run.FinishedAt)
		return run, err
	})
}
