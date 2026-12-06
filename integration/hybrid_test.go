package integration_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestHybrid(t *testing.T) {
	databaseURL := os.Getenv("WRAPEO_TEST_HYBRID_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set WRAPEO_TEST_HYBRID_DATABASE_URL to a disposable PostgreSQL database with vector installed in public")
	}
	bins := build(t)
	t.Run("hybrid startup reports a missing or invisible extension", func(t *testing.T) {
		dsn := testSchema(t, databaseURL)
		cmd := exec.CommandContext(t.Context(), bins.core)
		cmd.Env = append(os.Environ(), "WRAPEO_DATABASE_URL="+dsn, "WRAPEO_TOKEN="+token, "WRAPEO_LISTEN_ADDR=127.0.0.1:0")
		cmd.Env = append(cmd.Env, hybridSettings("http://127.0.0.1:1")...)
		output, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(output), "CREATE EXTENSION IF NOT EXISTS vector") ||
			!strings.Contains(string(output), "database") || strings.Contains(string(output), "Core listening") {
			t.Fatalf("unexpected startup result: %v, %s", err, output)
		}
	})
	t.Run("backfills and finds a paraphrase from the CLI", func(t *testing.T) {
		dsn := hybridSchema(t, databaseURL)
		baseURL, stop := bins.startCore(t, dsn)
		entry := catalogEntry{"billing-reconcile", "Reconcile Stripe invoices with bank transactions."}
		published := publishCatalogPackage(t, baseURL, entry)
		stop()

		var queryCalls atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			input := embeddingInput(t, r)
			switch input {
			case "doc:" + entry.slug + "\n" + entry.description:
			case "query:concilia las facturas con los movimientos bancarios":
				queryCalls.Add(1)
			default:
				t.Errorf("unexpected embedding input %q", input)
			}
			fmt.Fprint(w, `{"data":[{"embedding":[1,0]}]}`)
		}))
		defer server.Close()
		baseURL, _ = bins.startCore(t, dsn, hybridSettings(server.URL)...)
		dir := t.TempDir()
		var found []searchResult
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
			found = decode[[]searchResult](t, bins.cliOutput(t, baseURL, dir, "find", "concilia las facturas con los movimientos bancarios", "--json"))
			if len(found) != 0 {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if len(found) != 1 || found[0].Slug != entry.slug || found[0].VersionID != published.VersionID || queryCalls.Load() == 0 {
			t.Fatalf("search did not backfill and find published %s: %+v", published.VersionID, found)
		}
		pulled := decode[receipt](t, bins.cliOutput(t, baseURL, dir, "pull", found[0].Slug))
		if pulled != published || string(readFile(t, dir, "main.mjs")) != source {
			t.Fatalf("pull after semantic search returned %+v, want %+v and original source", pulled, published)
		}
		before := queryCalls.Load()
		exact := decode[[]searchResult](t, bins.cliOutput(t, baseURL, t.TempDir(), "find", strings.ToUpper(entry.slug)))
		if len(exact) == 0 || exact[0].Slug != entry.slug || queryCalls.Load() != before {
			t.Fatal("an exact slug must rank first without calling the query model")
		}
	})
	t.Run("uses lexical search for protected procedures and skips their embedding jobs", func(t *testing.T) {
		const manager = "test-hybrid-token-manager"
		dsn := hybridSchema(t, databaseURL)
		core, stop := bins.startCore(t, dsn, "WRAPEO_AGENT_ADMIN_TOKEN="+manager)
		protect := func(core, slug string) {
			t.Helper()
			requireResponse(t, http.MethodPut, core+"/v1/auth/procedures/"+slug+"/access", manager,
				[]byte(`{"protected":true}`), http.StatusOK)
		}
		publishCatalogPackage(t, core, catalogEntry{"internal-billing", "Review restricted invoices."})
		publishCatalogPackage(t, core, catalogEntry{"former-public", "Review customer invoices."})
		publishCatalogPackage(t, core, catalogEntry{"public-changelog", "Report release updates."})
		protect(core, "internal-billing")
		stop()

		started := make(chan struct{})
		release := make(chan struct{})
		var releaseOnce sync.Once
		unblock := func() { releaseOnce.Do(func() { close(release) }) }
		var held atomic.Bool
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			input := embeddingInput(t, r)
			if strings.HasPrefix(input, "doc:internal-billing") {
				t.Error("sent a protected procedure description to the provider")
			}
			if strings.HasPrefix(input, "doc:former-public") && held.CompareAndSwap(false, true) {
				close(started)
				select {
				case <-release:
				case <-r.Context().Done():
					return
				}
			}
			fmt.Fprint(w, `{"data":[{"embedding":[1,0]}]}`)
		}))
		defer server.Close()
		defer unblock()
		core, _ = bins.startCore(t, dsn, append(hybridSettings(server.URL), "WRAPEO_AGENT_ADMIN_TOKEN="+manager)...)
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("indexing never reached the provider")
		}
		requireResponse(t, http.MethodPut, core+"/v1/auth/procedures/former-public/access", manager,
			[]byte(`{"protected":true}`), http.StatusConflict)
		unblock()
		awaitSearch(t, core, "different meaning", "former-public", "public-changelog")
		protect(core, "former-public")
		if got := resultSlugs(found(t, core, "different meaning")); !slices.Equal(got, []string{"public-changelog"}) {
			t.Fatalf("semantic search returned protected versions: %v", got)
		}
		if got := resultSlugs(found(t, core, "internal-billing")); !slices.Equal(got, []string{"internal-billing"}) {
			t.Fatalf("operator lexical search returned %v", got)
		}
	})
	t.Run("fuses ties, falls back and excludes the old active version", func(t *testing.T) {
		dsn := hybridSchema(t, databaseURL)
		var unavailable atomic.Bool
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			input := embeddingInput(t, r)
			if unavailable.Load() || input == "doc:alpha\nNew summary." {
				http.Error(w, "provider unavailable", http.StatusServiceUnavailable)
				return
			}
			vector := "[1,0]"
			if strings.HasPrefix(input, "doc:alpha\n") {
				vector = "[0.8,0.6]"
			}
			if input == "query:unrelated" {
				vector = "[0,1]"
			}
			fmt.Fprintf(w, `{"data":[{"embedding":%s}]}`, vector)
		}))
		defer server.Close()
		settings := append(hybridSettings(server.URL), "WRAPEO_SEARCH_MIN_COSINE=0.75")
		baseURL, _ := bins.startCore(t, dsn, settings...)
		first := publishCatalogPackage(t, baseURL, catalogEntry{"alpha", "Review quota."})
		publishCatalogPackage(t, baseURL, catalogEntry{"beta", "Review quota."})
		awaitSearch(t, baseURL, "different", "beta", "alpha")
		for range 3 {
			if got := resultSlugs(found(t, baseURL, "quota")); !slices.Equal(got, []string{"alpha", "beta"}) {
				t.Fatalf("fused ties returned %v", got)
			}
		}
		empty := requireResponse(t, http.MethodGet, searchURL(baseURL, "unrelated"), token, nil, http.StatusOK)
		if strings.TrimSpace(string(empty)) != "[]" {
			t.Fatalf("below-threshold results: %s", empty)
		}
		unavailable.Store(true)
		if got := resultSlugs(found(t, baseURL, "quota")); !slices.Equal(got, []string{"alpha", "beta"}) {
			t.Fatalf("provider outage returned %v instead of the full lexical result", got)
		}

		db, err := pgx.Connect(t.Context(), dsn)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close(t.Context())
		var versionID string
		err = db.QueryRow(t.Context(), `
			INSERT INTO procedure_versions (id, procedure_id, parent_version_id, manifest, source, content_digest)
			SELECT gen_random_uuid(), procedure_id, id, jsonb_set(manifest, '{description}', '"New summary."'), source, repeat('a', 64)
			FROM procedure_versions WHERE id = $1 RETURNING id`, first.VersionID).Scan(&versionID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(t.Context(), `UPDATE procedures SET active_version_id = $1 WHERE slug = 'alpha'`, versionID); err != nil {
			t.Fatal(err)
		}
		if got := resultSlugs(found(t, baseURL, "quota")); !slices.Equal(got, []string{"beta"}) {
			t.Fatalf("inactive lexical version returned %v", got)
		}
		unavailable.Store(false)
		if got := resultSlugs(found(t, baseURL, "different")); slices.Contains(got, "alpha") {
			t.Fatal("old embedding remained visible after the active version was switched")
		}
	})
	t.Run("retries unavailable jobs and isolates dimensions on model change", func(t *testing.T) {
		dsn := hybridSchema(t, databaseURL)
		var ready atomic.Bool
		var docCalls atomic.Int64
		var failedDocs atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct{ Model, Input string }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if strings.HasPrefix(body.Input, "doc:") {
				docCalls.Add(1)
				if !ready.Load() {
					failedDocs.Add(1)
					w.Header().Set("Retry-After", "1")
					http.Error(w, "temporarily rate limited", http.StatusTooManyRequests)
					return
				}
			}
			vector := "[1,0]"
			if body.Model == "new-model" {
				vector = "[0,0,1]"
			}
			fmt.Fprintf(w, `{"data":[{"embedding":%s}]}`, vector)
		}))
		defer server.Close()
		settings := hybridSettings(server.URL)
		baseURL, stop := bins.startCore(t, dsn, settings...)
		entry := catalogEntry{"balance-check", "Audit transactions."}
		published := publishCatalogPackage(t, baseURL, entry)
		for deadline := time.Now().Add(4 * time.Second); failedDocs.Load() == 0 && time.Now().Before(deadline); {
			time.Sleep(25 * time.Millisecond)
		}
		if failedDocs.Load() == 0 || len(found(t, baseURL, "transactions")) != 1 {
			t.Fatal("expected provider outage while publication and lexical search succeed")
		}
		ready.Store(true)
		awaitSearch(t, baseURL, "semantic wording", entry.slug)
		body := packageJSON(t, catalogManifest(t, entry.slug, entry.description), source)
		repeated := decode[receipt](t, requireResponse(t, http.MethodPost, versionsURLFor(baseURL, entry.slug), token, body, http.StatusOK))
		if repeated != published {
			t.Fatal("repeat publication changed the version")
		}
		count := docCalls.Load()
		time.Sleep(250 * time.Millisecond)
		if docCalls.Load() != count {
			t.Fatal("repeat publication re-embedded a ready version")
		}
		stop()

		baseURL, stop = bins.startCore(t, dsn, append(settings, "WRAPEO_EMBEDDING_MODEL=new-model", "WRAPEO_EMBEDDING_DIMENSIONS=3")...)
		awaitSearch(t, baseURL, "semantic wording", entry.slug)
		if docCalls.Load() != count+1 {
			t.Fatal("new profile did not index the version exactly once")
		}
		stop()
		baseURL, _ = bins.startCore(t, dsn)
		if got := found(t, baseURL, "semantic wording"); len(got) != 0 {
			t.Fatalf("lexical after disabling hybrid returned %+v", got)
		}
		if got := found(t, baseURL, "transactions"); len(got) != 1 || got[0].VersionID != published.VersionID {
			t.Fatal("switching back to lexical changed the catalog")
		}
	})
	t.Run("recovers an abandoned lease on restart", func(t *testing.T) {
		dsn := hybridSchema(t, databaseURL)
		started := make(chan struct{})
		var calls atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			input := embeddingInput(t, r)
			if strings.HasPrefix(input, "doc:") && calls.Add(1) == 1 {
				close(started)
				<-r.Context().Done()
				return
			}
			fmt.Fprint(w, `{"data":[{"embedding":[1,0]}]}`)
		}))
		defer server.Close()
		settings := append(hybridSettings(server.URL), "WRAPEO_EMBEDDING_WORKER_TIMEOUT=2s", "WRAPEO_EMBEDDING_LEASE_DURATION=2500ms")
		baseURL, stop := bins.startCore(t, dsn, settings...)
		publishCatalogPackage(t, baseURL, catalogEntry{"abandoned-work", "Publish safely."})
		select {
		case <-started:
		case <-time.After(4 * time.Second):
			t.Fatal("worker did not reserve a job")
		}
		stop()
		baseURL, _ = bins.startCore(t, dsn, settings...)
		if got := found(t, baseURL, "different"); len(got) != 0 || calls.Load() != 1 {
			t.Fatal("new worker retried before the lease expired")
		}
		awaitSearch(t, baseURL, "different", "abandoned-work")
		if calls.Load() != 2 {
			t.Fatalf("expected one recovery attempt, got %d document calls", calls.Load())
		}
	})
	t.Run("rate limiting pauses other queued documents", func(t *testing.T) {
		dsn := hybridSchema(t, databaseURL)
		var calls atomic.Int64
		limited := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			embeddingInput(t, r)
			if calls.Add(1) == 1 {
				close(limited)
			}
			w.Header().Set("Retry-After", "2")
			http.Error(w, "limited", http.StatusTooManyRequests)
		}))
		defer server.Close()
		baseURL, _ := bins.startCore(t, dsn, hybridSettings(server.URL)...)
		publishCatalogPackage(t, baseURL, catalogEntry{"limit-first", "A first document."})
		publishCatalogPackage(t, baseURL, catalogEntry{"limit-second", "A second document."})
		select {
		case <-limited:
		case <-time.After(4 * time.Second):
			t.Fatal("worker did not reach the provider")
		}
		time.Sleep(400 * time.Millisecond)
		if calls.Load() != 1 {
			t.Fatalf("worker sent %d requests during Retry-After", calls.Load())
		}
	})
}

func versionsURLFor(baseURL, slug string) string {
	return baseURL + "/v1/procedures/" + slug + "/versions"
}

func found(t *testing.T, baseURL, query string) []searchResult {
	t.Helper()
	return decode[[]searchResult](t, requireResponse(t, http.MethodGet, searchURL(baseURL, query), token, nil, http.StatusOK))
}

func awaitSearch(t *testing.T, baseURL, query string, slugs ...string) {
	t.Helper()
	var got []string
	for deadline := time.Now().Add(7 * time.Second); time.Now().Before(deadline); {
		got = resultSlugs(found(t, baseURL, query))
		if slices.Equal(got, slugs) {
			return
		}
		time.Sleep(75 * time.Millisecond)
	}
	t.Fatalf("search did not converge to %v, got %v", slugs, got)
}

func hybridSchema(t *testing.T, databaseURL string) string {
	t.Helper()
	dsn, err := url.Parse(testSchema(t, databaseURL))
	if err != nil {
		t.Fatal(err)
	}
	params := dsn.Query()
	params.Set("search_path", params.Get("search_path")+",public")
	dsn.RawQuery = params.Encode()
	return dsn.String()
}

func hybridSettings(endpoint string) []string {
	return []string{
		"WRAPEO_SEARCH_MODE=hybrid",
		"WRAPEO_EMBEDDING_BASE_URL=" + endpoint + "/v1",
		"WRAPEO_EMBEDDING_MODEL=stub",
		"WRAPEO_EMBEDDING_API_KEY=",
		"WRAPEO_EMBEDDING_REVISION=test",
		"WRAPEO_EMBEDDING_DIMENSIONS=2",
		"WRAPEO_SEARCH_MIN_COSINE=0.5",
		"WRAPEO_EMBEDDING_QUERY_PREFIX=query:",
		"WRAPEO_EMBEDDING_DOCUMENT_PREFIX=doc:",
		"WRAPEO_EMBEDDING_RECONCILE_INTERVAL=100ms",
		"WRAPEO_EMBEDDING_WORKER_TIMEOUT=200ms",
		"WRAPEO_EMBEDDING_LEASE_DURATION=500ms",
	}
}

func embeddingInput(t *testing.T, r *http.Request) string {
	t.Helper()
	var body struct{ Input string }
	if r.URL.Path != "/v1/embeddings" || r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&body) != nil {
		t.Error("invalid request to embedding stub")
	}
	return body.Input
}
