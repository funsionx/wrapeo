package integration_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestProtectedProcedures(t *testing.T) {
	databaseURL := os.Getenv("WRAPEO_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set WRAPEO_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	const manager = "test-token-manager"
	bins := build(t)
	core, _ := bins.startCore(t, testSchema(t, databaseURL), "WRAPEO_AGENT_ADMIN_TOKEN="+manager)
	issue := func(name string) (string, string) {
		t.Helper()
		body := fmt.Appendf(nil, `{"name":%q,"scopes":["catalog:read","runs:execute","versions:publish","versions:activate"],"ttl_days":7}`, name)
		value := decode[struct {
			Token      string
			Credential struct{ ID string }
		}](t, requireResponse(t, http.MethodPost, core+"/v1/auth/agent-tokens", manager, body, http.StatusCreated))
		return value.Token, value.Credential.ID
	}
	alice, aliceID := issue("Alice")
	bob, bobID := issue("Bob")
	const slug = "protected-invoices"
	publication := core + "/v1/procedures/" + slug + "/versions"
	search := core + "/v1/procedures?q=" + slug
	access := core + "/v1/auth/procedures/" + slug + "/access"
	runs := core + "/v1/runs"
	history := runs + "?procedure=" + slug
	manifest := runManifest(slug, `{"type":"number"}`, "true", "[]")
	payload := packageJSON(t, manifest, "export function run(input) { return input }")
	v1 := decode[receipt](t, requireResponse(t, http.MethodPost, publication, token, payload, http.StatusCreated))
	assertSearch := func(bearer string, want int) {
		t.Helper()
		hits := decode[[]searchResult](t, requireResponse(t, http.MethodGet, search, bearer, nil, http.StatusOK))
		if len(hits) != want {
			t.Fatalf("got %d hits, want %d", len(hits), want)
		}
	}
	const bobRun = "c2079077-0bf6-4b9d-8274-094412ee0094"
	requireResponse(t, http.MethodPost, runs, bob, registrationBody(bobRun, v1.VersionID, "3", 30000), http.StatusCreated)
	assertSearch(bob, 1)
	requireResponse(t, http.MethodPut, access, alice, []byte(`{"protected":true}`), http.StatusForbidden)
	requireResponse(t, http.MethodPut, access, manager, []byte(`{}`), http.StatusBadRequest)
	grant := access + "/" + v1.VersionID + "/" + aliceID
	requireResponse(t, http.MethodPut, grant, manager, nil, http.StatusConflict)
	requireResponse(t, http.MethodPut, access, manager, []byte(`{"protected":true}`), http.StatusOK)
	assertSearch(bob, 0)
	assertSearch(token, 1)
	requireResponse(t, http.MethodGet, publication+"/active", bob, nil, http.StatusNotFound)
	requireResponse(t, http.MethodGet, publication+"/"+v1.VersionID, bob, nil, http.StatusNotFound)
	requireResponse(t, http.MethodGet, runs+"/"+bobRun, bob, nil, http.StatusNotFound)
	requireResponse(t, http.MethodGet, history, bob, nil, http.StatusNotFound)
	requireResponse(t, http.MethodPost, publication, bob, payload, http.StatusNotFound)
	requireResponse(t, http.MethodPost, publication+"/"+v1.VersionID+"/candidate", bob, []byte(`{"source":"export function run(input) { return input }"}`), http.StatusNotFound)

	requireResponse(t, http.MethodPut, grant, manager, nil, http.StatusNoContent)
	requireResponse(t, http.MethodPut, grant, manager, nil, http.StatusNoContent)
	requireResponse(t, http.MethodPut, access+"/00000000-0000-0000-0000-000000000001/"+bobID, manager, nil, http.StatusNotFound)
	state := decode[struct {
		Protected bool
		Revision  int64
		Grants    []struct {
			TokenID   string `json:"agent_token_id"`
			VersionID string `json:"version_id"`
		}
	}](t, requireResponse(t, http.MethodGet, access, manager, nil, http.StatusOK))
	if !state.Protected || len(state.Grants) != 1 || state.Grants[0].TokenID != aliceID || state.Grants[0].VersionID != v1.VersionID {
		t.Fatalf("unexpected protection and grants: %+v", state)
	}
	assertSearch(alice, 1)
	assertSearch(bob, 0)
	requireResponse(t, http.MethodGet, publication+"/active", alice, nil, http.StatusOK)
	const aliceRun = "7e68cfcd-25fa-48c8-9147-f8b9b36695fc"
	registered := registrationBody(aliceRun, v1.VersionID, "42", 30000)
	requireResponse(t, http.MethodPost, runs, bob, registered, http.StatusNotFound)
	requireResponse(t, http.MethodPost, runs, alice, registered, http.StatusCreated)
	const completedRun = "43ad99aa-0099-4c15-877b-569148eb119a"
	requireResponse(t, http.MethodPost, runs, alice, registrationBody(completedRun, v1.VersionID, "42", 30000), http.StatusCreated)
	requireResponse(t, http.MethodPut, runs+"/"+completedRun+"/result", alice, []byte(`{"status":"succeeded","output":42}`), http.StatusOK)
	requireResponse(t, http.MethodGet, history, alice, nil, http.StatusOK)

	edit := []byte(`{"source":"export function run(input) { return -input }"}`)
	v2 := decode[receipt](t, requireResponse(t, http.MethodPost, publication+"/"+v1.VersionID+"/candidate", token, edit, http.StatusCreated))
	requireResponse(t, http.MethodGet, publication+"/"+v2.VersionID, alice, nil, http.StatusNotFound)
	requireResponse(t, http.MethodPost, runs, alice, registrationBody("24e0b0c1-0e61-4545-96b2-245a4c544749", v2.VersionID, "42", 30000), http.StatusNotFound)
	activate := fmt.Appendf(nil, `{"version_id":%q,"expected_version_id":%q}`, v2.VersionID, v1.VersionID)
	requireResponse(t, http.MethodPut, core+"/v1/procedures/"+slug+"/active", alice, activate, http.StatusNotFound)
	requireResponse(t, http.MethodPut, core+"/v1/procedures/"+slug+"/active", token, activate, http.StatusOK)
	assertSearch(alice, 0)
	requireResponse(t, http.MethodGet, publication+"/active", alice, nil, http.StatusNotFound)
	requireResponse(t, http.MethodGet, publication+"/"+v1.VersionID, alice, nil, http.StatusOK)
	requireResponse(t, http.MethodGet, history, alice, nil, http.StatusOK)

	requireResponse(t, http.MethodDelete, grant, manager, nil, http.StatusNoContent)
	requireResponse(t, http.MethodDelete, grant, manager, nil, http.StatusNoContent)
	requireResponse(t, http.MethodGet, publication+"/"+v1.VersionID, alice, nil, http.StatusNotFound)
	requireResponse(t, http.MethodGet, runs+"/"+aliceRun, alice, nil, http.StatusNotFound)
	requireResponse(t, http.MethodPost, runs, alice, registered, http.StatusNotFound)
	requireResponse(t, http.MethodPut, runs+"/"+aliceRun+"/result", alice, []byte(`{"status":"succeeded","output":42}`), http.StatusNotFound)
	requireResponse(t, http.MethodGet, runs+"/"+aliceRun, token, nil, http.StatusOK)
	requireResponse(t, http.MethodPut, grant, manager, nil, http.StatusNoContent)
	requireResponse(t, http.MethodPut, access, manager, []byte(`{"protected":false}`), http.StatusBadRequest)
	requireResponse(t, http.MethodPut, access, manager,
		fmt.Appendf(nil, `{"protected":false,"expected_revision":%d}`, state.Revision), http.StatusConflict)
	requireResponse(t, http.MethodGet, publication+"/"+v1.VersionID, alice, nil, http.StatusOK)
	latest := decode[struct{ Revision int64 }](t, requireResponse(t, http.MethodGet, access, manager, nil, http.StatusOK))
	requireResponse(t, http.MethodPut, access, manager,
		fmt.Appendf(nil, `{"protected":false,"expected_revision":%d}`, latest.Revision), http.StatusOK)
	assertSearch(bob, 1)
	requireResponse(t, http.MethodPut, access, manager, []byte(`{"protected":true}`), http.StatusOK)
	requireResponse(t, http.MethodGet, publication+"/"+v1.VersionID, alice, nil, http.StatusNotFound)
	remove := core + "/v1/admin/procedures/" + slug
	requireResponse(t, http.MethodDelete, remove, alice, nil, http.StatusForbidden)
	requireResponse(t, http.MethodDelete, remove, manager, nil, http.StatusNoContent)
	requireResponse(t, http.MethodDelete, remove, manager, nil, http.StatusNoContent)
	assertSearch(token, 0)
	requireResponse(t, http.MethodGet, publication+"/active", token, nil, http.StatusNotFound)
	requireResponse(t, http.MethodGet, runs+"/"+completedRun, token, nil, http.StatusOK)
	requireResponse(t, http.MethodPost, publication, token, payload, http.StatusConflict)
	prune := core + "/v1/auth/agent-tokens/revoked"
	requireResponse(t, http.MethodDelete, core+"/v1/auth/agent-tokens/"+aliceID, manager, nil, http.StatusOK)
	removed := decode[struct{ Removed int }](t, requireResponse(t, http.MethodDelete, prune, manager, nil, http.StatusOK))
	if removed.Removed != 1 {
		t.Fatalf("expected one revoked token to leave the list, got %d", removed.Removed)
	}
	agentList := decode[struct{ Tokens []struct{ ID string } }](t, requireResponse(t, http.MethodGet, core+"/v1/auth/agent-tokens", manager, nil, http.StatusOK))
	if len(agentList.Tokens) != 1 || agentList.Tokens[0].ID != bobID {
		t.Fatalf("active token was removed or revoked token is still listed: %+v", agentList)
	}
	requireResponse(t, http.MethodGet, core+"/v1/auth/whoami", alice, nil, http.StatusUnauthorized)
}

func TestProcedureGrantPagination(t *testing.T) {
	databaseURL := os.Getenv("WRAPEO_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set WRAPEO_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	const manager = "test-access-manager"
	bins := build(t)
	dsn := testSchema(t, databaseURL)
	core, _ := bins.startCore(t, dsn, "WRAPEO_AGENT_ADMIN_TOKEN="+manager)
	manifest := runManifest("many-grants", "true", "true", "[]")
	payload := packageJSON(t, manifest, "export function run(input) { return input }")
	v := decode[receipt](t, requireResponse(t, http.MethodPost, core+"/v1/procedures/many-grants/versions", token, payload, http.StatusCreated))
	access := core + "/v1/auth/procedures/many-grants/access"
	requireResponse(t, http.MethodPut, access, manager, []byte(`{"protected":true}`), http.StatusOK)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `WITH agents AS (
		INSERT INTO agent_tokens(token_digest, name, scopes, expires_at)
		SELECT decode(md5(n::text) || md5('grant' || n), 'hex'), 'Test agent ' || n,
			ARRAY['runs:execute'], now() + interval '1 day'
		FROM generate_series(1,107) AS n RETURNING id
	) INSERT INTO procedure_access_grants(version_id,agent_token_id) SELECT $1,id FROM agents`, v.VersionID); err != nil {
		t.Fatal(err)
	}
	type page struct {
		Revision int64
		Grants   []struct {
			AgentID string `json:"agent_token_id"`
		}
		NextCursor string `json:"next_cursor"`
	}
	first := decode[page](t, requireResponse(t, http.MethodGet, access, manager, nil, http.StatusOK))
	if len(first.Grants) != 50 || first.NextCursor == "" {
		t.Fatalf("expected a bounded first page and cursor, got %d grants", len(first.Grants))
	}
	seen := make(map[string]bool)
	for current := first; ; {
		for _, grant := range current.Grants {
			if seen[grant.AgentID] {
				t.Fatalf("duplicate grant across pages: %s", grant.AgentID)
			}
			seen[grant.AgentID] = true
		}
		if current.NextCursor == "" {
			break
		}
		if len(seen) > 107 {
			t.Fatal("grant paging exceeded its fixture")
		}
		current = decode[page](t, requireResponse(t, http.MethodGet, access+"?cursor="+current.NextCursor, manager, nil, http.StatusOK))
		if len(current.Grants) == 0 || current.Revision != first.Revision {
			t.Fatal("grant page lost entries or its original revision")
		}
	}
	if len(seen) != 107 {
		t.Fatalf("read %d grants, want 107", len(seen))
	}
	requireResponse(t, http.MethodDelete, access+"/"+v.VersionID+"/"+first.Grants[0].AgentID, manager, nil, http.StatusNoContent)
	requireResponse(t, http.MethodGet, access+"?cursor="+first.NextCursor, manager, nil, http.StatusConflict)
}
