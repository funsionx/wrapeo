package integration_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestScopedAgentTokens(t *testing.T) {
	databaseURL := os.Getenv("WRAPEO_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set WRAPEO_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	const management = "test-agent-token-management-credential"
	bins := build(t)
	dsn := testSchema(t, databaseURL)
	core, _ := bins.startCore(t, dsn, "WRAPEO_AGENT_ADMIN_TOKEN="+management)
	const slug = "agent-workflow"
	publication := core + "/v1/procedures/" + slug + "/versions"
	manifest := runManifest(slug, "true", "true", "[]")
	packageBody := packageJSON(t, manifest, `export function run(input) { return input }`)
	version := decode[receipt](t, requireResponse(t, http.MethodPost, publication, token, packageBody, http.StatusCreated))
	registry := core + "/v1/auth/agent-tokens"
	who := core + "/v1/auth/whoami"
	search := core + "/v1/procedures?q=" + slug
	requireResponse(t, http.MethodGet, who, "", nil, http.StatusUnauthorized)
	requireResponse(t, http.MethodGet, who, token, nil, http.StatusOK)
	requireResponse(t, http.MethodGet, registry, token, nil, http.StatusForbidden)
	requireResponse(t, http.MethodGet, search, management, nil, http.StatusForbidden)
	requireResponse(t, http.MethodPost, registry, management, []byte(`{"name":"bad","scopes":["admin"],"ttl_days":7}`), http.StatusBadRequest)
	requireResponse(t, http.MethodPost, registry, management, []byte(`{"name":"bad","scopes":["catalog:read"],"ttl_days":91}`), http.StatusBadRequest)

	type issued struct {
		Token      string
		Credential struct {
			ID string
		}
	}
	issue := func(name, scopes string) issued {
		t.Helper()
		body := fmt.Appendf(nil, `{"name":%q,"scopes":%s,"ttl_days":7}`, name, scopes)
		result := decode[issued](t, requireResponse(t, http.MethodPost, registry, management, body, http.StatusCreated))
		if result.Token == "" || result.Credential.ID == "" {
			t.Fatal("issuance returned no credential")
		}
		return result
	}
	first := issue("First agent", `["catalog:read","runs:execute"]`)
	second := issue("Second agent", `["catalog:read","runs:execute"]`)
	writer := issue("Publisher", `["versions:publish"]`)
	activator := issue("Activator", `["versions:activate"]`)
	for _, request := range []struct{ url, bearer, secret string }{
		{registry, management, first.Token}, {registry, management, second.Token}, {who, first.Token, first.Token},
	} {
		response := requireResponse(t, http.MethodGet, request.url, request.bearer, nil, http.StatusOK)
		if bytes.Contains(response, []byte(request.secret)) {
			t.Fatal("GET exposed a bearer secret")
		}
	}
	info := requireResponse(t, http.MethodGet, who, first.Token, nil, http.StatusOK)
	if !bytes.Contains(info, []byte(first.Credential.ID)) || !bytes.Contains(info, []byte("runs:execute")) {
		t.Fatalf("unexpected token identity %s", info)
	}
	requireResponse(t, http.MethodGet, search, first.Token, nil, http.StatusOK)
	requireResponse(t, http.MethodGet, publication+"/active", first.Token, nil, http.StatusOK)
	requireResponse(t, http.MethodGet, registry, first.Token, nil, http.StatusForbidden)
	requireResponse(t, http.MethodPost, publication, first.Token, packageBody, http.StatusForbidden)
	requireResponse(t, http.MethodGet, search, writer.Token, nil, http.StatusForbidden)
	newPackage := writePackage(t, runManifest("scoped-publish", "true", "true", "[]"), `export function run(input) { return input }`)
	status := decode[receipt](t, bins.cliOutput(t, core, newPackage, "publish", "."))
	activate := core + "/v1/procedures/scoped-publish/active"
	activation := fmt.Appendf(nil, `{"version_id":%q,"expected_version_id":%q}`, status.VersionID, status.VersionID)
	requireResponse(t, http.MethodPost, publication, writer.Token, packageBody, http.StatusOK)
	requireResponse(t, http.MethodPut, activate, writer.Token, activation, http.StatusForbidden)
	requireResponse(t, http.MethodPut, activate, activator.Token, activation, http.StatusOK)

	const runID = "0c51df0e-98d7-447a-b777-f19990ed1792"
	const installationRunID = "d59d85a7-b51e-476a-ac6b-3ca4e87728c7"
	runs := core + "/v1/runs"
	run := runs + "/" + runID
	registration := registrationBody(runID, version.VersionID, `42`, 30000)
	requireResponse(t, http.MethodPost, runs, token, registrationBody(installationRunID, version.VersionID, `1`, 30000), http.StatusCreated)
	requireResponse(t, http.MethodGet, runs+"/"+installationRunID, first.Token, nil, http.StatusNotFound)
	requireResponse(t, http.MethodPost, runs, first.Token, registration, http.StatusCreated)
	requireResponse(t, http.MethodPost, runs, first.Token, registration, http.StatusOK)
	requireResponse(t, http.MethodPost, runs, second.Token, registration, http.StatusNotFound)
	requireResponse(t, http.MethodGet, run, second.Token, nil, http.StatusNotFound)
	requireResponse(t, http.MethodPut, run+"/result", second.Token, []byte(`{"status":"succeeded","output":0}`), http.StatusNotFound)
	requireResponse(t, http.MethodPut, run+"/result", first.Token, []byte(`{"status":"succeeded","output":42}`), http.StatusOK)
	requireResponse(t, http.MethodGet, run, token, nil, http.StatusOK)
	for bearer, want := range map[string]int{first.Token: 1, second.Token: 0, token: 2} {
		history := decode[struct{ Runs []journalRun }](t, requireResponse(t, http.MethodGet, runs+"?procedure="+slug, bearer, nil, http.StatusOK))
		if len(history.Runs) != want {
			t.Fatalf("history returned %d runs, want %d", len(history.Runs), want)
		}
	}

	for range 2 {
		requireResponse(t, http.MethodDelete, registry+"/"+first.Credential.ID, management, nil, http.StatusOK)
	}
	requireResponse(t, http.MethodGet, who, first.Token, nil, http.StatusUnauthorized)
	requireResponse(t, http.MethodGet, search, first.Token, nil, http.StatusUnauthorized)
	db, err := pgx.Connect(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(context.Background())
	if _, err := db.Exec(t.Context(), `UPDATE agent_tokens SET created_at = now() - interval '2 days',
		expires_at = now() - interval '1 day' WHERE id = $1`, second.Credential.ID); err != nil {
		t.Fatal(err)
	}
	requireResponse(t, http.MethodGet, who, second.Token, nil, http.StatusUnauthorized)

	if _, err := db.Exec(t.Context(), `
		INSERT INTO agent_tokens (token_digest, name, scopes, expires_at)
		SELECT sha256(i::text::bytea), 'Page fixture', ARRAY['catalog:read'], now() + interval '1 day'
		FROM generate_series(1, 50) i`); err != nil {
		t.Fatal(err)
	}
	type page struct {
		Tokens     []struct{ ID string }
		NextCursor string `json:"next_cursor"`
	}
	firstPage := decode[page](t, requireResponse(t, http.MethodGet, registry, management, nil, http.StatusOK))
	if len(firstPage.Tokens) != 50 || firstPage.NextCursor != firstPage.Tokens[49].ID {
		t.Fatal("expected a full page ordered by creation time and token ID")
	}
	lastPage := decode[page](t, requireResponse(t, http.MethodGet, registry+"?cursor="+firstPage.NextCursor, management, nil, http.StatusOK))
	if len(lastPage.Tokens) != 4 || lastPage.NextCursor != "" || lastPage.Tokens[3].ID != second.Credential.ID {
		t.Fatal("expected four older tokens on the last page, including the expired token")
	}
}
