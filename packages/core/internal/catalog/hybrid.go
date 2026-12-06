package catalog

import (
	"cmp"
	"context"
	"log"
	"slices"
	"time"

	"wrapeo/internal/procedure"
	"wrapeo/packages/core/internal/embedding"
	"wrapeo/packages/core/internal/postgres"
)

type Hybrid struct {
	store     postgres.Store
	config    embedding.Config
	client    *embedding.Client
	profileID string
}

func NewHybrid(store postgres.Store, config embedding.Config) *Hybrid {
	return &Hybrid{store: store, config: config, client: embedding.NewClient(config), profileID: config.ProfileID()}
}

func (h *Hybrid) Search(ctx context.Context, query string, agent *string) ([]procedure.SearchResult, error) {
	needed, err := h.store.NeedsQueryEmbedding(ctx, query, h.profileID, h.config.Dimensions, agent)
	if err != nil {
		return nil, err
	}
	if !needed {
		return h.store.Search(ctx, query, agent)
	}

	start := time.Now()
	lookup, cancel := context.WithTimeout(ctx, h.config.QueryTimeout)
	vector, err := h.client.Embed(lookup, h.config.QueryPrefix+query)
	cancel()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		log.Printf("embedding query failed kind=%s duration=%s", err, time.Since(start))
		return h.store.Search(ctx, query, agent)
	}

	lexical, semantic, err := h.store.SearchHybrid(ctx, query, h.profileID, vector, h.config.MinCosine, agent)
	if err != nil {
		return nil, err
	}
	return fuse(lexical, semantic), nil
}

func fuse(lexical, semantic []procedure.SearchResult) []procedure.SearchResult {
	type hit struct {
		result  procedure.SearchResult
		lexRank int
		semRank int
	}
	byID := make(map[string]hit, len(lexical)+len(semantic))
	for i, result := range lexical {
		byID[result.VersionID] = hit{result: result, lexRank: i + 1}
	}
	for i, result := range semantic {
		candidate := byID[result.VersionID]
		candidate.result = result
		candidate.semRank = i + 1
		byID[result.VersionID] = candidate
	}
	hits := make([]hit, 0, len(byID))
	for _, candidate := range byID {
		hits = append(hits, candidate)
	}
	slices.SortFunc(hits, func(a, b hit) int {
		aNum, aDenom := fusionScore(a.lexRank, a.semRank)
		bNum, bDenom := fusionScore(b.lexRank, b.semRank)
		if order := cmp.Compare(bNum*aDenom, aNum*bDenom); order != 0 {
			return order
		}
		if order := cmp.Compare(lexicalPosition(a.lexRank), lexicalPosition(b.lexRank)); order != 0 {
			return order
		}
		return cmp.Compare(a.result.Slug, b.result.Slug)
	})
	results := make([]procedure.SearchResult, 0, min(len(hits), 50))
	for _, candidate := range hits[:min(len(hits), 50)] {
		results = append(results, candidate.result)
	}
	return results
}

func lexicalPosition(rank int) int {
	if rank == 0 {
		return 51
	}
	return rank
}

// Small fractions preserve exact ties across the two bounded top-50 lists.
func fusionScore(lexRank, semRank int) (numerator, denominator int) {
	denominator = 1
	for _, rank := range []int{lexRank, semRank} {
		if rank != 0 {
			numerator = numerator*(60+rank) + denominator
			denominator *= 60 + rank
		}
	}
	return numerator, denominator
}
