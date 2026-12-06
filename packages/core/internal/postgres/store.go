package postgres

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"wrapeo/internal/procedure"
)

//go:embed migrations/*.sql hybrid/*.sql
var migrations embed.FS

var ErrAlreadyPublished = errors.New("procedure already has a different first version")

func Migrate(ctx context.Context, db *pgxpool.Pool) error {
	return migrate(ctx, db, "migrations")
}

func MigrateHybrid(ctx context.Context, db *pgxpool.Pool) error {
	var database string
	var visible bool
	err := db.QueryRow(ctx, `
		SELECT current_database(), EXISTS (
			SELECT 1 FROM pg_extension e
			JOIN pg_type t ON t.typnamespace = e.extnamespace AND t.typname = 'vector'
			JOIN pg_operator o ON o.oprnamespace = e.extnamespace AND o.oprname = '<=>'
			                 AND o.oprleft = t.oid AND o.oprright = t.oid
			WHERE e.extname = 'vector' AND pg_type_is_visible(t.oid) AND pg_operator_is_visible(o.oid)
		)`).Scan(&database, &visible)
	if err != nil {
		return fmt.Errorf("check pgvector availability")
	}
	if !visible {
		return fmt.Errorf("hybrid search requires pgvector in database %q: ask the DBA to run CREATE EXTENSION IF NOT EXISTS vector and include its schema in the trusted search_path", database)
	}
	return migrate(ctx, db, "hybrid")
}

func migrate(ctx context.Context, db *pgxpool.Pool, directory string) error {
	files, err := fs.ReadDir(migrations, directory)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(8946273501750144)`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version text PRIMARY KEY)`); err != nil {
			return err
		}
		for _, file := range files {
			version := file.Name()
			if directory != "migrations" {
				version = directory + "/" + version
			}
			var applied bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)`, version).Scan(&applied); err != nil {
				return err
			}
			if applied {
				continue
			}
			sql, err := migrations.ReadFile(directory + "/" + file.Name())
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, string(sql)); err != nil {
				return fmt.Errorf("migration %s: %w", version, err)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, version); err != nil {
				return err
			}
		}
		return nil
	})
}

type Store struct {
	DB *pgxpool.Pool
}

func (s Store) PublishFirst(ctx context.Context, slug, digest string, p procedure.Package, managed bool) (procedure.Version, bool, error) {
	var version procedure.Version
	var created bool
	err := pgx.BeginTxFunc(ctx, s.DB, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		var procedureID string
		err := tx.QueryRow(ctx, `
			INSERT INTO procedures (slug, active_version_id) VALUES ($1, gen_random_uuid())
			ON CONFLICT (slug) DO NOTHING
			RETURNING id, active_version_id`, slug).Scan(&procedureID, &version.VersionID)
		if errors.Is(err, pgx.ErrNoRows) {
			// The unique slug makes a competing insert wait. This statement sees the committed version.
			var archived bool
			err = tx.QueryRow(ctx, `
                SELECT id, deleted_at IS NOT NULL FROM procedures
                WHERE slug = $1 AND (deleted_at IS NOT NULL OR NOT protected OR NOT $2)
                FOR SHARE`, slug, managed).Scan(&procedureID, &archived)
			if archived {
				return ErrAlreadyPublished
			}
			if err != nil {
				return err
			}
			err = tx.QueryRow(ctx, `
				SELECT id, content_digest FROM procedure_versions
				WHERE procedure_id = $1 AND parent_version_id IS NULL
				  AND content_digest = $2 AND manifest = $3::jsonb`, procedureID, digest, p.Manifest).
				Scan(&version.VersionID, &version.ContentDigest)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrAlreadyPublished
			}
			return err
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO procedure_versions (id, procedure_id, manifest, source, content_digest, uses_credentials)
			VALUES ($1, $2, $3, $4, $5, ($3::jsonb ? 'operations'))`, version.VersionID, procedureID, p.Manifest, p.Source, digest)
		version.ContentDigest = digest
		created = true
		return err
	})
	return version, created, err
}

// Export resolves an invalid (SQL NULL) UUID to the active version.
func (s Store) Export(ctx context.Context, slug string, id pgtype.UUID, agent *string) (procedure.Export, error) {
	var exported procedure.Export
	err := s.DB.QueryRow(ctx, `
		SELECT v.id, v.content_digest, v.manifest, v.source
		FROM procedures p JOIN procedure_versions v ON v.procedure_id = p.id
		WHERE p.slug = $1 AND v.id = COALESCE($2::uuid, p.active_version_id)
		  AND wrapeo_can_read_version_v1(p.protected, v.id, $3)`, slug, id, agent).
		Scan(&exported.VersionID, &exported.ContentDigest, &exported.Manifest, &exported.Source)
	if err != nil {
		return exported, err
	}
	exported.Manifest, err = procedure.ManifestForExport(exported.Manifest)
	return exported, err
}
