package integration_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

type searchResult struct {
	Slug        string `json:"slug"`
	Description string `json:"description"`
	VersionID   string `json:"version_id"`
}

func TestStage2(t *testing.T) {
	databaseURL := os.Getenv("WRAPEO_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set WRAPEO_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	bins := build(t)
	t.Run("find and pull a procedure from an empty directory", func(t *testing.T) {
		baseURL, _ := bins.startCore(t, testSchema(t, databaseURL))
		const publishedSlug = "deploy-config"
		const description = "Verify release health across a region."
		packageManifest := catalogManifest(t, publishedSlug, description)
		published := decode[receipt](t, bins.cliOutput(t, baseURL, writePackage(t, packageManifest, source), "publish", "."))

		dir := t.TempDir()
		results := decode[[]searchResult](t, bins.cliOutput(t, baseURL, dir, "find", "release region", "--json"))
		want := searchResult{Slug: publishedSlug, Description: description, VersionID: published.VersionID}
		if len(results) != 1 || results[0] != want {
			t.Fatalf("find returned %+v, want [%+v]", results, want)
		}
		pulled := decode[receipt](t, bins.cliOutput(t, baseURL, dir, "pull", results[0].Slug))
		if pulled != published || !bytes.Equal(readFile(t, dir, "main.mjs"), []byte(source)) {
			t.Fatalf("pull returned %+v or changed the source, want %+v and original source", pulled, published)
		}
		t.Logf("found %s by description and pulled the published version %s", results[0].Slug, pulled.VersionID)
	})
	t.Run("orders exact slugs and ranks deterministically", func(t *testing.T) {
		baseURL, _ := bins.startCore(t, testSchema(t, databaseURL))
		for _, entry := range []catalogEntry{
			{"beta-release", "Build artifacts."},
			{"aardvark", "Check a release."},
			{"alpha-release", "Build artifacts."},
			{"release", "Build artifacts."},
		} {
			publishCatalogPackage(t, baseURL, entry)
		}
		url := searchURL(baseURL, "RELEASE")
		first := requireResponse(t, http.MethodGet, url, token, nil, http.StatusOK)
		got := resultSlugs(decode[[]searchResult](t, first))
		want := []string{"release", "alpha-release", "beta-release", "aardvark"}
		if !slices.Equal(got, want) {
			t.Fatalf("ranked slugs %v, want %v", got, want)
		}
		second := requireResponse(t, http.MethodGet, url, token, nil, http.StatusOK)
		if !bytes.Equal(first, second) {
			t.Fatalf("search order changed across identical requests: %s then %s", first, second)
		}
	})
	t.Run("ranks literal matches before English word forms", func(t *testing.T) {
		baseURL, _ := bins.startCore(t, testSchema(t, databaseURL))
		publishCatalogPackage(t, baseURL, catalogEntry{"backup-verify", "Verify the checksum of a database backup."})
		publishCatalogPackage(t, baseURL, catalogEntry{"schedule", "Maintain the schedule for database backups."})
		output := bins.cliOutput(t, baseURL, t.TempDir(), "find", "database backups")
		got := resultSlugs(decode[[]searchResult](t, output))
		if want := []string{"schedule", "backup-verify"}; !slices.Equal(got, want) {
			t.Fatalf("ranked slugs %v, want %v", got, want)
		}
	})
	t.Run("searches the active version description", func(t *testing.T) {
		dsn := testSchema(t, databaseURL)
		baseURL, _ := bins.startCore(t, dsn)
		// Match a term after the returned description excerpt.
		entry := catalogEntry{"database-maintenance", strings.Repeat("α", 240) + " vacuum"}
		published := publishCatalogPackage(t, baseURL, entry)
		db, err := pgx.Connect(t.Context(), dsn)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close(t.Context())
		// Fixture for the future candidate publication API.
		var candidateID string
		err = db.QueryRow(t.Context(), `INSERT INTO procedure_versions
			(id, procedure_id, parent_version_id, manifest, source, content_digest)
			SELECT gen_random_uuid(), procedure_id, id, jsonb_set(manifest, '{description}', '"quasar"'), source, content_digest
			FROM procedure_versions WHERE id = $1 RETURNING id`, published.VersionID).Scan(&candidateID)
		if err != nil {
			t.Fatal(err)
		}
		results := decode[[]searchResult](t, requireResponse(t, http.MethodGet, searchURL(baseURL, "vacuum"), token, nil, http.StatusOK))
		want := searchResult{Slug: entry.slug, Description: strings.Repeat("α", 240), VersionID: published.VersionID}
		if len(results) != 1 || results[0] != want {
			t.Fatalf("active version search returned %+v, want [%+v]", results, want)
		}
		onlyCandidate := requireResponse(t, http.MethodGet, searchURL(baseURL, "quasar"), token, nil, http.StatusOK)
		if string(bytes.TrimSpace(onlyCandidate)) != "[]" {
			t.Fatalf("search for inactive description returned %s, want []", onlyCandidate)
		}

		if _, err := db.Exec(t.Context(), `UPDATE procedures SET active_version_id = $1 WHERE slug = $2`, candidateID, entry.slug); err != nil {
			t.Fatal(err)
		}
		updated := requireResponse(t, http.MethodGet, searchURL(baseURL, "quasar"), token, nil, http.StatusOK)
		want = searchResult{Slug: entry.slug, Description: "quasar", VersionID: candidateID}
		if results := decode[[]searchResult](t, updated); len(results) != 1 || results[0] != want {
			t.Fatalf("search after switching the active version returned %+v, want [%+v]", results, want)
		}
		old := requireResponse(t, http.MethodGet, searchURL(baseURL, "vacuum"), token, nil, http.StatusOK)
		if string(bytes.TrimSpace(old)) != "[]" {
			t.Fatalf("search for the old active description returned %s, want []", old)
		}
	})
	t.Run("searches the full text of large descriptions", func(t *testing.T) {
		baseURL, _ := bins.startCore(t, testSchema(t, databaseURL))
		var description strings.Builder
		for word := 1; word <= 110_000; word++ {
			fmt.Fprintf(&description, "w%06d ", word)
		}
		description.WriteString("quasar")
		publishCatalogPackage(t, baseURL, catalogEntry{"large-description", description.String()})
		results := bins.cliOutput(t, baseURL, t.TempDir(), "find", "w000001 quasar", "--json")
		got := resultSlugs(decode[[]searchResult](t, results))
		if !slices.Equal(got, []string{"large-description"}) {
			t.Fatalf("search across a large description returned %v", got)
		}
	})
	t.Run("returns an empty array or an error as appropriate", func(t *testing.T) {
		baseURL, _ := bins.startCore(t, testSchema(t, databaseURL))
		publishCatalogPackage(t, baseURL, catalogEntry{"backup", "Verify a database backup."})
		dir := t.TempDir()
		output := bins.cliOutput(t, baseURL, dir, "find", "rotate api keys", "--json")
		if string(bytes.TrimSpace(output)) != "[]" {
			t.Fatalf("search with no matches returned %s, want []", output)
		}
		bins.requireCLIFailure(t, baseURL, dir, "q must contain", "find", "  ", "--json")
		bins.requireCLIFailure(t, baseURL, dir, "Usage:", "find", "--json")
		requireResponse(t, http.MethodGet, searchURL(baseURL, "backup"), "wrong-token", nil, http.StatusUnauthorized)
		for _, query := range []string{"", "?q=+", "?q=%00", "?q=%FF", "?q=a&q=b", "?q=" + strings.Repeat("x", 257)} {
			requireResponse(t, http.MethodGet, baseURL+"/v1/procedures"+query, token, nil, http.StatusBadRequest)
		}
	})
	t.Run("fixed catalog search quality", func(t *testing.T) {
		baseURL, _ := bins.startCore(t, testSchema(t, databaseURL))
		dir := t.TempDir()
		for _, entry := range qualityCatalog {
			publishCatalogPackage(t, baseURL, entry)
		}

		var relevant, hits, unmatched, falseMatches int
		for _, query := range qualityQueries {
			results := decode[[]searchResult](t, bins.cliOutput(t, baseURL, dir, "find", query.text, "--json"))
			if results == nil {
				t.Fatalf("search for %q returned null", query.text)
			}
			top := resultSlugs(results[:min(3, len(results))])
			if query.wantSlug == "" {
				unmatched++
				if len(results) != 0 {
					falseMatches++
					t.Logf("false match for %q: %v", query.text, top)
				}
				continue
			}
			relevant++
			if slices.Contains(top, query.wantSlug) {
				hits++
			} else {
				t.Logf("top-3 miss for %q: want %s, got %v", query.text, query.wantSlug, top)
			}
		}
		t.Logf("fixed catalog (%d procedures): top-3 hits %d/%d (%.1f%%), false matches %d/%d (%.1f%%)",
			len(qualityCatalog), hits, relevant, 100*float64(hits)/float64(relevant),
			falseMatches, unmatched, 100*float64(falseMatches)/float64(unmatched))
	})
}

type catalogEntry struct {
	slug, description string
}

var qualityCatalog = []catalogEntry{
	{"release-region", "Deploy a release to the selected region and verify rollout."},
	{"rollback-release", "Revert the rollout after failed health checks."},
	{"release-notes", "Generate release notes from Git tags and merged pull requests."},
	{"release-rollout", "Report rollout progress for every release region."},
	{"inventory-reconcile", "Conciliación de existencias del almacén y corrección de discrepancias."},
	{"billing-reconcile", "Reconcile Stripe invoices with bank transactions."},
	{"stripe-refund", "Refund a Stripe charge and record the result."},
	{"s3-audit-logs", "Archive IAM audit logs in S3 for retention. Never delete source logs."},
	{"sentry-summary", "Summarize Sentry errors by project and release."},
	{"uptime-check", "Check public endpoint uptime and response latency."},
	{"database-backup", "Verify the checksum of a database backup."},
	{"incident-timeline", "Build a timeline of incident events."},
	{"pagerduty-alert", "Create a PagerDuty incident from a monitoring alert."},
}

var qualityQueries = []struct {
	text, wantSlug string
}{
	{"release region", "release-region"},
	{"RELEASE-NOTES", "release-notes"},
	{"rollout health checks", "rollback-release"},
	{"bank transactions", "billing-reconcile"},
	{"stripe refund", "stripe-refund"},
	{"IAM & S3", "s3-audit-logs"},
	{"conciliación almacén", "inventory-reconcile"},
	{"sentry errors", "sentry-summary"},
	{"backup checksum", "database-backup"},
	{"incident timeline", "incident-timeline"},
	{"database backups", "database-backup"},
	{"regional deployment", "release-region"},
	{"rotate Stripe API keys", ""},
	{"send payroll", ""},
	{"delete S3 logs", ""},
	{"terraform plan prod", ""},
	{"pronóstico del tiempo", ""},
	{"migrate database", ""},
}

func catalogManifest(t *testing.T, procedureSlug, description string) string {
	t.Helper()
	doc := decode[map[string]any](t, []byte(manifest))
	doc["slug"] = procedureSlug
	doc["description"] = description
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func publishCatalogPackage(t *testing.T, baseURL string, entry catalogEntry) receipt {
	t.Helper()
	body := packageJSON(t, catalogManifest(t, entry.slug, entry.description), source)
	path := baseURL + "/v1/procedures/" + entry.slug + "/versions"
	return decode[receipt](t, requireResponse(t, http.MethodPost, path, token, body, http.StatusCreated))
}

func searchURL(baseURL, query string) string {
	return baseURL + "/v1/procedures?q=" + url.QueryEscape(query)
}

func resultSlugs(results []searchResult) []string {
	slugs := make([]string, 0, len(results))
	for _, result := range results {
		slugs = append(slugs, result.Slug)
	}
	return slugs
}
