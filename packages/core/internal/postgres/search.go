package postgres

import (
	"context"
	"strings"

	"wrapeo/internal/procedure"

	"github.com/jackc/pgx/v5"
)

func (s Store) Search(ctx context.Context, query string, agent *string) ([]procedure.SearchResult, error) {
	return lexicalSearch(ctx, s.DB, query, agent)
}

type searchQueryer interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func lexicalSearch(ctx context.Context, db searchQueryer, query string, agent *string) ([]procedure.SearchResult, error) {
	return queryResults(ctx, db, `
		WITH search AS MATERIALIZED (
			SELECT wrapeo_search_terms('simple', replace($1, '-', ' ')) AS literal,
			       wrapeo_search_terms('english', replace($1, '-', ' ')) AS stemmed
		), matches AS (
			SELECT p.slug, left(fields.description, 240) AS description, v.id, fields.slug_words,
			       p.slug = lower($1 COLLATE "C") AS exact,
			       cardinality(search.literal) > 0 AND search.literal <@
			           wrapeo_search_terms('simple', fields.slug_words || ' ' || fields.description) AS literal,
			       cardinality(search.stemmed) > 0 AND search.stemmed <@
			           wrapeo_search_terms('english', fields.slug_words || ' ' || fields.description) AS stemmed
			FROM procedures p
			JOIN procedure_versions v ON v.procedure_id = p.id AND v.id = p.active_version_id
			CROSS JOIN search
			CROSS JOIN LATERAL (
				SELECT replace(p.slug, '-', ' ') AS slug_words, v.manifest ->> 'description' AS description
			) fields
			WHERE wrapeo_can_read_version_v1(p.protected, v.id, $2)
		)
		SELECT m.slug, m.description, m.id
		FROM matches m CROSS JOIN search
		WHERE m.exact OR m.literal OR m.stemmed
		ORDER BY m.exact DESC, m.literal DESC,
		         (SELECT count(*)
		          FROM unnest(wrapeo_search_terms(CASE WHEN m.literal THEN 'simple'::regconfig ELSE 'english'::regconfig END,
		                                          m.slug_words)) AS slug_terms(word)
		          WHERE word = ANY(CASE WHEN m.literal THEN search.literal ELSE search.stemmed END)) DESC,
		         m.slug COLLATE "C"
		LIMIT 50`, query, agent)
}

func (s Store) NeedsQueryEmbedding(ctx context.Context, query, profileID string, dimensions int, agent *string) (bool, error) {
	var needed bool
	err := s.DB.QueryRow(ctx, `
		SELECT NOT EXISTS (
			SELECT 1 FROM procedures p WHERE p.slug = lower($1 COLLATE "C")
			  AND wrapeo_can_read_version_v1(p.protected, p.active_version_id, $4)
		)
		   AND EXISTS (
			SELECT 1 FROM procedure_embeddings e JOIN procedures p ON p.active_version_id = e.version_id
			WHERE e.profile_id = $2 AND e.dimensions = $3 AND e.embedding IS NOT NULL AND p.deleted_at IS NULL AND NOT p.protected AND NOT EXISTS (SELECT 1 FROM procedure_versions credential_version WHERE credential_version.id=p.active_version_id AND credential_version.uses_credentials)
		   )`, query, profileID, dimensions, agent).Scan(&needed)
	return needed, err
}

func (s Store) SearchHybrid(ctx context.Context, query, profileID string, vector []float32, minCosine float64, agent *string) (lexical, semantic []procedure.SearchResult, err error) {
	err = pgx.BeginTxFunc(ctx, s.DB, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var err error
		lexical, err = lexicalSearch(ctx, tx, query, agent)
		if err != nil {
			return err
		}
		// A slug may have been published while the embedding request was in flight.
		if len(lexical) > 0 && len(lexical[0].Slug) == len(query) && strings.EqualFold(lexical[0].Slug, query) {
			return nil
		}
		semantic, err = queryResults(ctx, tx, `
			WITH candidates AS MATERIALIZED (
				SELECT p.slug, v.id, left(v.manifest ->> 'description', 240) AS description, e.embedding
				FROM procedure_embeddings e
				JOIN procedures p ON p.active_version_id = e.version_id
				JOIN procedure_versions v ON v.id = e.version_id AND v.procedure_id = p.id
				WHERE e.profile_id = $1 AND e.dimensions = $2 AND e.embedding IS NOT NULL AND p.deleted_at IS NULL AND NOT p.protected AND NOT EXISTS (SELECT 1 FROM procedure_versions credential_version WHERE credential_version.id=p.active_version_id AND credential_version.uses_credentials)
			)
			SELECT slug, description, id
			FROM candidates
			WHERE 1 - (embedding <=> $3::text::vector) >= $4::double precision
			ORDER BY (embedding <=> $3::text::vector), slug COLLATE "C"
			LIMIT 50`, profileID, len(vector), vectorText(vector), minCosine)
		return err
	})
	return lexical, semantic, err
}

func queryResults(ctx context.Context, db searchQueryer, statement string, args ...any) ([]procedure.SearchResult, error) {
	rows, err := db.Query(ctx, statement, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	results := make([]procedure.SearchResult, 0)
	for rows.Next() {
		var result procedure.SearchResult
		if err := rows.Scan(&result.Slug, &result.Description, &result.VersionID); err != nil {
			return nil, err
		}
		results = append(results, result)
	}
	return results, rows.Err()
}
