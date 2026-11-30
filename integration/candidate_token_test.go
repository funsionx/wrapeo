package integration_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"testing"
)

func TestScopedCandidatePublication(t *testing.T) {
	databaseURL := os.Getenv("WRAPEO_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set WRAPEO_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	const candidateToken = "test-scoped-candidate-token"
	bins := build(t)
	core, _ := bins.startCore(t, testSchema(t, databaseURL), "WRAPEO_CANDIDATE_TOKEN="+candidateToken)
	const slug = "editor-candidate"
	versions := core + "/v1/procedures/" + slug + "/versions"
	active := versions + "/active"
	manifest := runManifest(slug, "true", `{"type":"number","const":1e+100}`, "[]")
	parent := decode[receipt](t, requireResponse(t, http.MethodPost, versions, token,
		packageJSON(t, manifest, `export function run() { return 1e100 }`), http.StatusCreated))
	original := requireResponse(t, http.MethodGet, active, token, nil, http.StatusOK)

	const runID = "0c51df0e-98d7-447a-b777-f19990ed1792"
	journal := core + "/v1/runs/" + runID
	requireResponse(t, http.MethodPost, core+"/v1/runs", token, registrationBody(runID, parent.VersionID, `null`, 30000), http.StatusCreated)
	before := requireResponse(t, http.MethodPut, journal+"/result", token, []byte(`{"status":"succeeded","output":1e+100}`), http.StatusOK)

	endpoint := versions + "/" + parent.VersionID + "/candidate"
	source := []byte(`{"source":"export function run() { return 1e100 /* from editor */ }"}`)
	requireResponse(t, http.MethodPost, endpoint, "invalid", source, http.StatusUnauthorized)
	requireResponse(t, http.MethodPost, versions, candidateToken, source, http.StatusForbidden)
	requireResponse(t, http.MethodGet, active, candidateToken, nil, http.StatusForbidden)
	requireResponse(t, http.MethodGet, journal, candidateToken, nil, http.StatusForbidden)
	requireResponse(t, http.MethodPut, core+"/v1/procedures/"+slug+"/active", candidateToken, nil, http.StatusForbidden)
	requireResponse(t, http.MethodPost, endpoint, candidateToken, []byte(`{"source":"","manifest":{}}`), http.StatusBadRequest)
	requireResponse(t, http.MethodPost, endpoint, candidateToken, []byte(`{"source":""}`), http.StatusUnprocessableEntity)
	wrongSlug := core + "/v1/procedures/another-slug/versions/" + parent.VersionID + "/candidate"
	requireResponse(t, http.MethodPost, wrongSlug, candidateToken, source, http.StatusNotFound)

	created := decode[receipt](t, requireResponse(t, http.MethodPost, endpoint, candidateToken, source, http.StatusCreated))
	if created.VersionID == parent.VersionID {
		t.Fatal("publication reused the parent version")
	}
	retry := decode[receipt](t, requireResponse(t, http.MethodPost, endpoint, candidateToken, source, http.StatusOK))
	if created != retry {
		t.Fatalf("candidate retry returned %+v, want %+v", retry, created)
	}
	type exported struct{ Manifest json.RawMessage }
	candidate := requireResponse(t, http.MethodGet, versions+"/"+created.VersionID, token, nil, http.StatusOK)
	if !bytes.Equal(decode[exported](t, original).Manifest, decode[exported](t, candidate).Manifest) {
		t.Fatal("source edit changed the manifest")
	}
	for _, check := range []struct {
		url  string
		want []byte
	}{{active, original}, {journal, before}} {
		if got := requireResponse(t, http.MethodGet, check.url, token, nil, http.StatusOK); !bytes.Equal(got, check.want) {
			t.Fatalf("publication modified the existing record at %s", check.url)
		}
	}
}
