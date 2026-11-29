package procedure

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

type SearchResult struct {
	Slug        string `json:"slug"`
	Description string `json:"description"`
	VersionID   string `json:"version_id"`
}

func ParseSearchQuery(raw string) (string, error) {
	query := strings.TrimSpace(raw)
	const maxQueryRunes = 256
	if query == "" || !utf8.ValidString(query) || strings.ContainsRune(query, 0) || utf8.RuneCountInString(query) > maxQueryRunes {
		return "", fmt.Errorf("q must contain 1 to %d UTF-8 characters after trimming, without NUL", maxQueryRunes)
	}
	return query, nil
}
