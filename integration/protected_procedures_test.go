package integration_test

import (
	"fmt"
	"net/http"
	"os"
	"testing"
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
	requireResponse(t, http.MethodPut, access, manager, []byte(`{"protected":false}`), http.StatusOK)
	assertSearch(bob, 1)
	requireResponse(t, http.MethodPut, access, manager, []byte(`{"protected":true}`), http.StatusOK)
	requireResponse(t, http.MethodGet, publication+"/"+v1.VersionID, alice, nil, http.StatusNotFound)
}
