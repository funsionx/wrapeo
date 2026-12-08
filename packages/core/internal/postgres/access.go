package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

var (
	ErrProcedurePublic     = errors.New("enable protection before granting access")
	ErrEmbeddingInProgress = errors.New("procedure indexing is in progress; retry shortly")
	ErrAccessChanged       = errors.New("procedure access changed; refresh and review the current grants")
)

// Keep protection changes and outbound embedding requests for one slug mutually exclusive.
const tryEmbeddingLock = `SELECT pg_try_advisory_xact_lock(hashtextextended(current_schema() || ':' || $1, 320917714))`

type ProcedureGrant struct {
	AgentTokenID string `json:"agent_token_id"`
	AgentName    string `json:"agent_name"`
	VersionID    string `json:"version_id"`
}

type ProcedureAccess struct {
	ProtectionEnabled bool             `json:"protection_enabled"`
	Protected         bool             `json:"protected"`
	Grants            []ProcedureGrant `json:"grants"`
	Revision          int64            `json:"revision"`
}

type GrantCursor struct {
	VersionID string
	AgentID   string
	Revision  int64
}

func (s Store) ProcedureAccess(ctx context.Context, slug string, cursor *GrantCursor, count int) (ProcedureAccess, error) {
	var access ProcedureAccess
	var version, agent *string
	if cursor != nil {
		version, agent = &cursor.VersionID, &cursor.AgentID
	}
	err := s.DB.QueryRow(ctx, `
  SELECT p.protected OR EXISTS (
    SELECT 1 FROM procedure_versions v WHERE v.id=p.active_version_id AND v.uses_credentials
  ), p.protected, p.access_revision, COALESCE((
    SELECT jsonb_agg(page ORDER BY page.version_id, page.agent_token_id)
    FROM (
      SELECT a.id AS agent_token_id, a.name AS agent_name, v.id AS version_id
      FROM procedure_versions v JOIN procedure_access_grants g ON g.version_id=v.id
      JOIN agent_tokens a ON a.id=g.agent_token_id
      WHERE v.procedure_id=p.id AND a.revoked_at IS NULL AND a.expires_at>statement_timestamp()
        AND ($2::uuid IS NULL OR (v.id,g.agent_token_id)>($2,$3::uuid))
      ORDER BY v.id,g.agent_token_id LIMIT $4
    ) page
  ), '[]'::jsonb)
  FROM procedures p WHERE p.slug=$1 AND p.deleted_at IS NULL`, slug, version, agent, count).
		Scan(&access.Protected, &access.ProtectionEnabled, &access.Revision, &access.Grants)
	if err == nil && cursor != nil && cursor.Revision != access.Revision {
		return ProcedureAccess{}, ErrAccessChanged
	}
	return access, err
}

func (s Store) SetProcedureProtection(ctx context.Context, slug string, protected bool, expected *int64) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if protected {
			if err := lockEmbedding(ctx, tx, slug); err != nil {
				return err
			}
		}
		var id string
		var revision int64
		var current bool
		err := tx.QueryRow(ctx, `
   SELECT id, protected, access_revision FROM procedures
   WHERE slug=$1 AND deleted_at IS NULL FOR UPDATE`, slug).Scan(&id, &current, &revision)
		if err != nil {
			return err
		}
		if expected != nil && revision != *expected {
			return ErrAccessChanged
		}
		if current == protected {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE procedures SET protected=$2,access_revision=access_revision+1 WHERE id=$1`, id, protected); err != nil || protected {
			return err
		}
		_, err = tx.Exec(ctx, `
   DELETE FROM procedure_access_grants g USING procedure_versions v
   WHERE g.version_id=v.id AND v.procedure_id=$1 AND NOT v.uses_credentials`, id)
		return err
	})
}

func lockEmbedding(ctx context.Context, tx pgx.Tx, slug string) error {
	var locked bool
	if err := tx.QueryRow(ctx, tryEmbeddingLock, slug).Scan(&locked); err != nil {
		return err
	}
	if !locked {
		return ErrEmbeddingInProgress
	}
	return nil
}

func (s Store) GrantProcedureAccess(ctx context.Context, slug, version, agent string) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var procedureID string
		var protected bool
		err := tx.QueryRow(ctx, `
   SELECT p.id,p.protected OR v.uses_credentials
   FROM procedures p JOIN procedure_versions v ON v.procedure_id=p.id
   WHERE p.slug=$1 AND p.deleted_at IS NULL AND v.id=$2 FOR UPDATE OF p`, slug, version).Scan(&procedureID, &protected)
		if err != nil {
			return err
		}
		if !protected {
			return ErrProcedurePublic
		}
		// Distinguish an unavailable token from a retry of an existing grant.
		var agentID string
		err = tx.QueryRow(ctx, `
   SELECT id FROM agent_tokens
   WHERE id=$1 AND revoked_at IS NULL AND expires_at>statement_timestamp()
      AND scopes && ARRAY['catalog:read','runs:execute']`, agent).Scan(&agentID)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
   INSERT INTO procedure_access_grants(version_id,agent_token_id)
   VALUES($1,$2) ON CONFLICT DO NOTHING`, version, agentID)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return advanceAccessRevision(ctx, tx, procedureID)
	})
}

func (s Store) RevokeProcedureAccess(ctx context.Context, slug, version, agent string) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var procedureID string
		err := tx.QueryRow(ctx, `
   SELECT p.id FROM procedures p JOIN procedure_versions v ON v.procedure_id=p.id
   WHERE p.slug=$1 AND p.deleted_at IS NULL AND v.id=$2 FOR UPDATE OF p`, slug, version).Scan(&procedureID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM procedure_access_grants WHERE version_id=$1 AND agent_token_id=$2`, version, agent)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return advanceAccessRevision(ctx, tx, procedureID)
	})
}

func advanceAccessRevision(ctx context.Context, tx pgx.Tx, procedureID string) error {
	_, err := tx.Exec(ctx, `UPDATE procedures SET access_revision=access_revision+1 WHERE id=$1`, procedureID)
	return err
}
