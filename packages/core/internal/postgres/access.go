package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

var ErrProcedurePublic = errors.New("enable protection before granting access")
var ErrEmbeddingInProgress = errors.New("procedure indexing is in progress; retry shortly")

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
}

func (s Store) ProcedureAccess(ctx context.Context, slug string) (ProcedureAccess, error) {
	var access ProcedureAccess
	err := s.DB.QueryRow(ctx, `
		SELECT (p.protected OR EXISTS (SELECT 1 FROM procedure_versions v WHERE v.id=p.active_version_id AND v.uses_credentials)), COALESCE((
			SELECT jsonb_agg(jsonb_build_object(
				'agent_token_id', a.id, 'agent_name', a.name, 'version_id', v.id
			) ORDER BY a.name, v.created_at DESC, v.id, a.id)
			FROM procedure_versions v
			JOIN procedure_access_grants g ON g.version_id = v.id
			JOIN agent_tokens a ON a.id = g.agent_token_id
			WHERE v.procedure_id = p.id AND a.revoked_at IS NULL
			  AND a.expires_at > statement_timestamp()
		), '[]'::jsonb), p.protected
		FROM procedures p WHERE p.slug = $1`, slug).Scan(&access.Protected, &access.Grants, &access.ProtectionEnabled)
	return access, err
}

func (s Store) SetProcedureProtection(ctx context.Context, slug string, protected bool) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if protected {
			var locked bool
			if err := tx.QueryRow(ctx, tryEmbeddingLock, slug).Scan(&locked); err != nil {
				return err
			}
			if !locked {
				return ErrEmbeddingInProgress
			}
		}
		var id string
		err := tx.QueryRow(ctx, `UPDATE procedures SET protected = $2 WHERE slug = $1 RETURNING id`,
			slug, protected).Scan(&id)
		if err != nil || protected {
			return err
		}
		_, err = tx.Exec(ctx, `
			DELETE FROM procedure_access_grants g USING procedure_versions v
			WHERE g.version_id = v.id AND v.procedure_id = $1 AND NOT v.uses_credentials`, id)
		return err
	})
}

func (s Store) GrantProcedureAccess(ctx context.Context, slug, version, agent string) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var protected bool
		err := tx.QueryRow(ctx, `
			SELECT p.protected OR v.uses_credentials
			FROM procedures p JOIN procedure_versions v ON v.procedure_id = p.id
			WHERE p.slug = $1 AND v.id = $2 FOR UPDATE OF p`, slug, version).Scan(&protected)
		if err != nil {
			return err
		}
		if !protected {
			return ErrProcedurePublic
		}
		// The SELECT distinguishes an unavailable token from a retry of an existing grant.
		var agentID string
		err = tx.QueryRow(ctx, `
			SELECT id FROM agent_tokens
			WHERE id = $1 AND revoked_at IS NULL AND expires_at > statement_timestamp()
			  AND scopes && ARRAY['catalog:read', 'runs:execute']`, agent).Scan(&agentID)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO procedure_access_grants (version_id, agent_token_id)
			VALUES ($1, $2) ON CONFLICT DO NOTHING`, version, agentID)
		return err
	})
}

func (s Store) RevokeProcedureAccess(ctx context.Context, slug, version, agent string) error {
	_, err := s.DB.Exec(ctx, `
		DELETE FROM procedure_access_grants g USING procedure_versions v, procedures p
		WHERE p.slug = $1 AND v.procedure_id = p.id AND v.id = $2
		  AND g.version_id = v.id AND g.agent_token_id = $3`, slug, version, agent)
	return err
}
