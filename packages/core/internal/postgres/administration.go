package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
)

func (s Store) DeleteProcedure(ctx context.Context, slug string) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := lockEmbedding(ctx, tx, slug); err != nil {
			return err
		}
		var id string
		err := tx.QueryRow(ctx, `
   UPDATE procedures SET deleted_at=COALESCE(deleted_at,statement_timestamp())
   WHERE slug=$1 RETURNING id`, slug).Scan(&id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
   DELETE FROM procedure_access_grants g USING procedure_versions v
   WHERE v.id=g.version_id AND v.procedure_id=$1`, id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM procedure_secrets WHERE procedure_id=$1`, id)
		return err
	})
}

func (s Store) ArchiveRevokedAgentTokens(ctx context.Context) (int64, error) {
	tag, err := s.DB.Exec(ctx, `UPDATE agent_tokens SET archived_at=statement_timestamp()
  WHERE revoked_at IS NOT NULL AND archived_at IS NULL`)
	return tag.RowsAffected(), err
}
