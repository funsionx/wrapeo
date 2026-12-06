package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"wrapeo/internal/procedure"
)

const activeCredentials = `EXISTS (SELECT 1 FROM procedure_versions active WHERE active.id=p.active_version_id AND active.uses_credentials)`

var ErrActiveVersionChanged = errors.New("active version differs from expected_version_id")

func (s Store) Activate(ctx context.Context, slug string, activation procedure.Activation, managed bool) (procedure.Version, error) {
	var version procedure.Version
	err := s.DB.QueryRow(ctx, `
		UPDATE procedures p SET active_version_id = target.id,
          access_revision = p.access_revision + CASE WHEN target.id <> p.active_version_id THEN 1 ELSE 0 END
		FROM procedure_versions target
		WHERE p.slug = $1 AND p.deleted_at IS NULL AND p.active_version_id = $3
		  AND target.procedure_id = p.id AND target.id = $2
		  AND (NOT (p.protected OR target.uses_credentials OR `+activeCredentials+`) OR NOT $4)
		RETURNING target.id, target.content_digest`, slug, activation.VersionID, activation.ExpectedVersionID, managed).
		Scan(&version.VersionID, &version.ContentDigest)
	if !errors.Is(err, pgx.ErrNoRows) {
		return version, err
	}
	var belongs bool
	err = s.DB.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM procedure_versions v JOIN procedures p ON p.id = v.procedure_id
		WHERE p.slug = $1 AND p.deleted_at IS NULL AND v.id = $2 AND (NOT (p.protected OR v.uses_credentials OR `+activeCredentials+`) OR NOT $3))`, slug, activation.VersionID, managed).Scan(&belongs)
	if err == nil {
		err = pgx.ErrNoRows
		if belongs {
			err = ErrActiveVersionChanged
		}
	}
	return version, err
}

func (s Store) PublishCandidate(ctx context.Context, slug, parent, digest string, p procedure.Package, managed bool) (procedure.Version, bool, error) {
	var version procedure.Version
	err := s.DB.QueryRow(ctx, `
		INSERT INTO procedure_versions (id, procedure_id, parent_version_id, manifest, source, content_digest, uses_credentials)
        SELECT gen_random_uuid(), v.procedure_id, v.id, $3, $4, $5, ($3::jsonb ? 'operations')
		FROM procedures p JOIN procedure_versions v ON v.procedure_id = p.id
		WHERE p.slug = $1 AND p.deleted_at IS NULL AND v.id = $2 AND (NOT (p.protected OR v.uses_credentials OR `+activeCredentials+`) OR NOT $6)
		FOR SHARE OF p
		ON CONFLICT (procedure_id, parent_version_id, content_digest) DO NOTHING
		RETURNING id, content_digest`, slug, parent, p.Manifest, p.Source, digest, managed).
		Scan(&version.VersionID, &version.ContentDigest)
	if !errors.Is(err, pgx.ErrNoRows) {
		return version, err == nil, err
	}
	// A fresh statement sees the winner of a concurrent insert.
	err = s.DB.QueryRow(ctx, `
		SELECT v.id, v.content_digest FROM procedure_versions v
		JOIN procedures p ON p.id = v.procedure_id
  JOIN procedure_versions parent ON parent.id=v.parent_version_id
		WHERE p.slug = $1 AND p.deleted_at IS NULL AND v.parent_version_id = $2 AND v.content_digest = $3
		  AND (NOT (p.protected OR parent.uses_credentials OR `+activeCredentials+`) OR NOT $4)`, slug, parent, digest, managed).
		Scan(&version.VersionID, &version.ContentDigest)
	return version, false, err
}
