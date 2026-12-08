package postgres

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

type EmbeddingJob struct {
	VersionID    string
	AttemptToken string
	Slug         string
	Description  string
	Attempt      int
}

func (s Store) EnqueueEmbeddings(ctx context.Context, profileID string, dimensions int) (int64, error) {
	result, err := s.DB.Exec(ctx, `
		INSERT INTO procedure_embeddings (profile_id, version_id, dimensions)
		SELECT $1, active_version_id, $2 FROM procedures p WHERE p.deleted_at IS NULL AND NOT p.protected AND NOT EXISTS (SELECT 1 FROM procedure_versions v WHERE v.id=p.active_version_id AND v.uses_credentials)
		ON CONFLICT DO NOTHING`, profileID, dimensions)
	return result.RowsAffected(), err
}

func (s Store) ClaimEmbedding(ctx context.Context, profileID string, lease time.Duration) (*EmbeddingJob, error) {
	var job EmbeddingJob
	err := s.DB.QueryRow(ctx, `
		WITH pending AS (
			SELECT e.version_id, p.slug
			FROM procedure_embeddings e JOIN procedures p ON p.active_version_id = e.version_id
			WHERE e.profile_id = $1 AND p.deleted_at IS NULL AND NOT p.protected AND NOT EXISTS (SELECT 1 FROM procedure_versions v WHERE v.id=p.active_version_id AND v.uses_credentials) AND e.embedding IS NULL AND e.next_attempt_at <= now()
			  AND (e.lease_until IS NULL OR e.lease_until <= now())
			ORDER BY e.next_attempt_at, e.version_id
			LIMIT 1 FOR UPDATE OF e SKIP LOCKED
		)
		UPDATE procedure_embeddings e
		SET attempts = e.attempts + 1, attempt_token = gen_random_uuid(),
		    lease_until = now() + $2::double precision * interval '1 second'
		FROM pending p JOIN procedure_versions v ON v.id = p.version_id
		WHERE e.profile_id = $1 AND e.version_id = p.version_id
		RETURNING e.version_id, e.attempt_token, p.slug, left(v.manifest ->> 'description', 2048), e.attempts
		`, profileID, lease.Seconds()).Scan(&job.VersionID, &job.AttemptToken, &job.Slug, &job.Description, &job.Attempt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &job, err
}

func (s Store) WithPublicEmbedding(ctx context.Context, job EmbeddingJob, dispatch func()) (bool, error) {
	var sent bool
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var locked bool
		err := tx.QueryRow(ctx, tryEmbeddingLock, job.Slug).Scan(&locked)
		if err != nil || !locked {
			return err
		}
		var public bool
		err = tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM procedures WHERE slug = $1 AND active_version_id = $2 AND deleted_at IS NULL AND NOT protected AND NOT EXISTS (SELECT 1 FROM procedure_versions v WHERE v.id=$2 AND v.uses_credentials))
		`, job.Slug, job.VersionID).Scan(&public)
		if err != nil || !public {
			return err
		}
		dispatch()
		sent = true
		return nil
	})
	return sent, err
}

func (s Store) CompleteEmbedding(ctx context.Context, profileID string, job EmbeddingJob, vector []float32) (bool, error) {
	result, err := s.DB.Exec(ctx, `
		UPDATE procedure_embeddings SET embedding = $4::text::vector, attempt_token = NULL, lease_until = NULL
		WHERE profile_id = $1 AND version_id = $2 AND attempt_token = $3
		  AND EXISTS (SELECT 1 FROM procedures WHERE active_version_id = $2 AND deleted_at IS NULL AND NOT protected AND NOT EXISTS (SELECT 1 FROM procedure_versions v WHERE v.id=$2 AND v.uses_credentials))
		`, profileID, job.VersionID, job.AttemptToken, vectorText(vector))
	return result.RowsAffected() == 1, err
}

func (s Store) RetryEmbedding(ctx context.Context, profileID string, job EmbeddingJob, delay time.Duration) error {
	_, err := s.DB.Exec(ctx, `
		UPDATE procedure_embeddings
		SET next_attempt_at = now() + $4::double precision * interval '1 second', attempt_token = NULL, lease_until = NULL
		WHERE profile_id = $1 AND version_id = $2 AND attempt_token = $3
		`, profileID, job.VersionID, job.AttemptToken, delay.Seconds())
	return err
}

func vectorText(values []float32) string {
	buffer := make([]byte, 0, len(values)*12+2)
	buffer = append(buffer, '[')
	for index, value := range values {
		if index != 0 {
			buffer = append(buffer, ',')
		}
		buffer = strconv.AppendFloat(buffer, float64(value), 'g', -1, 32)
	}
	return string(append(buffer, ']'))
}
