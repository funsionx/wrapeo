package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"wrapeo/internal/runlog"
)

func (s Store) ListRuns(ctx context.Context, slug string, cursor *runlog.Cursor, count int, owner *string) ([]runlog.Summary, error) {
	var procedureID string
	err := s.DB.QueryRow(ctx, `
		SELECT p.id FROM procedures p WHERE p.slug = $1 AND (p.deleted_at IS NULL OR $2::uuid IS NULL)
		  AND (NOT p.protected OR $2::uuid IS NULL OR EXISTS (
			SELECT 1 FROM procedure_versions v JOIN procedure_access_grants g ON g.version_id = v.id
			WHERE v.procedure_id = p.id AND g.agent_token_id = $2
		  ))`, slug, owner).Scan(&procedureID)
	if err != nil {
		return nil, err
	}
	var afterTime *time.Time
	var afterID *string
	if cursor != nil {
		afterTime, afterID = &cursor.StartedAt, &cursor.RunID
	}
	rows, err := s.DB.Query(ctx, `
		SELECT r.id, version_id, executor_kind, `+runStatusSQL+`, `+runErrorSQL+`, started_at, deadline_at, finished_at, queued_at
		FROM procedure_versions v
		JOIN runs r ON r.version_id = v.id
		JOIN procedures p ON p.id = v.procedure_id
		WHERE v.procedure_id = $1 AND ($2::timestamptz IS NULL OR (COALESCE(r.queued_at,r.started_at), r.id) < ($2, $3::uuid))
		    AND ($5::uuid IS NULL OR r.agent_token_id = $5)
		    AND ($5::uuid IS NULL OR wrapeo_can_read_version_v1(p.protected OR r.executor_kind = 'core-http', v.id, $5))
		ORDER BY COALESCE(r.queued_at,r.started_at) DESC, r.id DESC
		LIMIT $4`, procedureID, afterTime, afterID, count, owner)
	if err != nil {
		return nil, err
	}
	return pgx.AppendRows(make([]runlog.Summary, 0, count), rows, func(row pgx.CollectableRow) (runlog.Summary, error) {
		var run runlog.Summary
		var start, deadline *time.Time
		err := row.Scan(&run.RunID, &run.VersionID, &run.ExecutorKind, &run.Status, &run.Error,
			&start, &deadline, &run.FinishedAt, &run.QueuedAt)
		if start != nil {
			run.StartedAt = *start
		}
		if deadline != nil {
			run.DeadlineAt = *deadline
		}
		return run, err
	})
}
