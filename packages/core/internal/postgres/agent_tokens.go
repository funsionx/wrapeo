package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

type AgentToken struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Scopes    []string   `json:"scopes"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
}

const agentTokenColumns = `id, name, scopes, created_at, expires_at, revoked_at`

func (s Store) CreateAgentToken(ctx context.Context, digest []byte, name string, scopes []string, days int) (AgentToken, error) {
	return scanAgentToken(s.DB.QueryRow(ctx, `
		INSERT INTO agent_tokens (token_digest, name, scopes, expires_at)
		VALUES ($1, $2, $3, statement_timestamp() + $4::integer * interval '24 hours')
		RETURNING `+agentTokenColumns, digest, name, scopes, days))
}

func (s Store) ValidAgentToken(ctx context.Context, digest []byte) (AgentToken, error) {
	return scanAgentToken(s.DB.QueryRow(ctx, `
		SELECT `+agentTokenColumns+` FROM agent_tokens
		WHERE token_digest = $1 AND revoked_at IS NULL AND expires_at > statement_timestamp()`, digest))
}

func (s Store) ListAgentTokens(ctx context.Context, cursor *string, count int) ([]AgentToken, error) {
	rows, err := s.DB.Query(ctx, `
		SELECT `+agentTokenColumns+` FROM agent_tokens
		WHERE archived_at IS NULL AND ($1::uuid IS NULL OR (created_at, id) < (
			SELECT created_at, id FROM agent_tokens WHERE id = $1
		))
		ORDER BY created_at DESC, id DESC LIMIT $2`, cursor, count)
	if err != nil {
		return nil, err
	}
	return pgx.AppendRows(make([]AgentToken, 0, count), rows, func(row pgx.CollectableRow) (AgentToken, error) {
		return scanAgentToken(row)
	})
}

func (s Store) RevokeAgentToken(ctx context.Context, id string) (time.Time, error) {
	var revokedAt time.Time
	err := s.DB.QueryRow(ctx, `
		UPDATE agent_tokens SET revoked_at = COALESCE(revoked_at, statement_timestamp())
		WHERE id = $1 RETURNING revoked_at`, id).Scan(&revokedAt)
	return revokedAt, err
}

func scanAgentToken(row pgx.Row) (AgentToken, error) {
	var token AgentToken
	err := row.Scan(&token.ID, &token.Name, &token.Scopes, &token.CreatedAt, &token.ExpiresAt, &token.RevokedAt)
	return token, err
}
