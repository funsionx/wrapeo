package integration_test

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestProcedureCredentials(t *testing.T) {
	databaseURL := os.Getenv("WRAPEO_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set WRAPEO_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	const manager = "connection-test-manager"
	const providerToken = "provider-canary-test-token"
	const rotatedToken = "provider-canary-rotated-token"
	const slug = "account-summary"
	var calls atomic.Int32
	var responseMode atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		mode := responseMode.Load()
		expected := providerToken
		if mode == 3 {
			expected = rotatedToken
		}
		if r.Method != http.MethodGet || r.URL.Path != "/summary" || r.URL.Query().Get("month") != "2026-11" ||
			r.Header.Get("Authorization") != "Bearer "+expected {
			t.Error("executor did not send the configured request")
		}
		switch mode {
		case 1:
			fmt.Fprintf(w, `{"count":%q}`, providerToken)
			return
		case 2:
			w.Header().Set("Location", "/summary?month=2026-11")
			w.WriteHeader(http.StatusFound)
			return
		}
		fmt.Fprintf(w, `{"count":3,"private":%q}`, providerToken)
	}))
	defer upstream.Close()

	bins := build(t)
	dsn := testSchema(t, databaseURL)
	core, stop := bins.startCore(t, dsn, "WRAPEO_AGENT_ADMIN_TOKEN="+manager)
	manifest := `{"slug":"account-summary","description":"Read an approved account summary","format_version":1,
		"runtime":"core-http-v1","connection":"billing","input_schema":{"type":"object","required":["month"]},
		"output_schema":{"type":"object","required":["count"]}}`
	dir := writePackage(t, manifest, "// Core executes this operation. Node.js is unnecessary.")
	version := decode[receipt](t, bins.cliOutput(t, core, dir, "publish", "."))
	access := "/v1/auth/procedures/" + slug + "/access"
	requireResponse(t, http.MethodPut, core+access, manager, []byte(`{"protected":true}`), http.StatusOK)
	stop()

	tokenFile := filepath.Join(dir, "token")
	if err := os.WriteFile(tokenFile, []byte(providerToken+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(dir, "connections.json")
	data := fmt.Appendf(nil, `[%s]`, fmt.Sprintf(`{"name":"billing","version_id":%q,"url":%q,"token_file":%q,"query":["month"],"output":["count"]}`,
		version.VersionID, upstream.URL+"/summary", tokenFile))
	if err := os.WriteFile(cfg, data, 0600); err != nil {
		t.Fatal(err)
	}
	core, _ = bins.startCore(t, dsn, "WRAPEO_AGENT_ADMIN_TOKEN="+manager, "WRAPEO_CONNECTIONS_FILE="+cfg)
	issued := decode[struct {
		Token      string
		Credential struct{ ID string }
	}](t, requireResponse(t, http.MethodPost, core+"/v1/auth/agent-tokens", manager,
		[]byte(`{"name":"Test agent","scopes":["catalog:read","runs:execute"],"ttl_days":1}`), http.StatusCreated))
	grant := core + access + "/" + version.VersionID + "/" + issued.Credential.ID
	const runID = "48592e84-8d0b-400a-99a9-378a85aefe27"
	endpoint := core + "/v1/runs"
	body := fmt.Appendf(nil, `{"run_id":%q,"version_id":%q,"executor_kind":"core-http","input":{"month":"2026-11"},"timeout_ms":5000}`, runID, version.VersionID)
	requireResponse(t, http.MethodPost, endpoint, token, body, http.StatusForbidden)
	requireResponse(t, http.MethodPost, endpoint, issued.Token, body, http.StatusNotFound)
	if calls.Load() != 0 {
		t.Fatal("sent a provider request without procedure access")
	}
	requireResponse(t, http.MethodPut, grant, manager, nil, http.StatusNoContent)
	forged := bytes.Replace(body, []byte(`"core-http"`), []byte(`"local"`), 1)
	requireResponse(t, http.MethodPost, endpoint, issued.Token, forged, http.StatusBadRequest)
	unapproved := bytes.Replace(body, []byte(`"month"`), []byte(`"target"`), 1)
	requireResponse(t, http.MethodPost, endpoint, issued.Token, unapproved, http.StatusUnprocessableEntity)
	first := requireResponse(t, http.MethodPost, endpoint, issued.Token, body, http.StatusCreated)
	second := requireResponse(t, http.MethodPost, endpoint, issued.Token, body, http.StatusOK)
	if !bytes.Equal(first, second) || calls.Load() != 1 || bytes.Contains(first, []byte(providerToken)) {
		t.Fatal("replay changed the result, repeated the request or disclosed a credential")
	}
	requireResponse(t, http.MethodPut, endpoint+"/"+runID+"/result", issued.Token,
		[]byte(`{"status":"succeeded","output":{"count":0}}`), http.StatusForbidden)

	cmd := stage3CLI(t, bins, core, "run", slug, "--input", `{"month":"2026-11"}`)
	cmd.Env = append(cmd.Env, "WRAPEO_TOKEN="+issued.Token, "PATH="+t.TempDir())
	output, err := cmd.CombinedOutput()
	if err != nil || bytes.Contains(output, []byte(providerToken)) {
		t.Fatal("the CLI run failed or disclosed a credential")
	}
	run := decode[journalRun](t, output)
	if run.ExecutorKind != "core-http" || run.Status != "succeeded" || string(run.Output) != `{"count":3}` || calls.Load() != 2 {
		t.Fatalf("unexpected protected execution status %q (requests %d)", run.Status, calls.Load())
	}
	requireResponse(t, http.MethodDelete, grant, manager, nil, http.StatusNoContent)
	requireResponse(t, http.MethodGet, endpoint+"/"+run.RunID, issued.Token, nil, http.StatusNotFound)
	requireResponse(t, http.MethodPost, endpoint, issued.Token, body, http.StatusNotFound)
	if calls.Load() != 2 {
		t.Fatal("sent a provider request after revocation")
	}

	requireResponse(t, http.MethodPut, grant, manager, nil, http.StatusNoContent)
	for mode := int32(1); mode <= 3; mode++ {
		responseMode.Store(mode)
		if mode == 3 {
			if err := os.WriteFile(tokenFile+".next", []byte(rotatedToken+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(tokenFile+".next", tokenFile); err != nil {
				t.Fatal(err)
			}
		}
		newID := fmt.Sprintf("48592e84-8d0b-400a-99a9-378a85aefe%02d", mode+31)
		request := bytes.Replace(body, []byte(runID), []byte(newID), 1)
		output := requireResponse(t, http.MethodPost, endpoint, issued.Token, request, http.StatusCreated)
		record := decode[journalRun](t, output)
		if bytes.Contains(output, []byte(providerToken)) || bytes.Contains(output, []byte(rotatedToken)) || calls.Load() != 2+mode {
			t.Fatal("unsafe publication or repeated provider request")
		}
		if mode == 3 && record.Status != "succeeded" || mode != 3 && record.Status != "failed" {
			t.Fatalf("unexpected status for provider response mode %d: %s", mode, record.Status)
		}
	}
	requireResponse(t, http.MethodPut, core+access, manager, []byte(`{"protected":false}`), http.StatusOK)
	requireResponse(t, http.MethodGet, endpoint+"/"+run.RunID, issued.Token, nil, http.StatusNotFound)
	fresh := bytes.Replace(body, []byte(runID), []byte("88779fba-3977-4906-a787-0af2f17e04a4"), 1)
	requireResponse(t, http.MethodPost, endpoint, issued.Token, fresh, http.StatusNotFound)
	if calls.Load() != 5 {
		t.Fatal("ran the connection with protection turned off")
	}
}
