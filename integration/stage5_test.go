package integration_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"sort"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestStage5(t *testing.T) {
	databaseURL := os.Getenv("WRAPEO_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set WRAPEO_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	bins := build(t)
	dsn := testSchema(t, databaseURL)
	core, _ := bins.startCore(t, dsn)
	const slug = "stage-five"
	manifest := runManifest(slug, "true", "true", "[]")
	first := decode[receipt](t, bins.cliOutput(t, core,
		writePackage(t, manifest, `export async function run(input) { return {value: input, revision: 1}; }`), "publish", "."))
	candidateDir := writePackage(t, manifest, `export async function run(input) { return {value: input, revision: 2}; }`)
	var candidate, other receipt
	t.Run("candidate publication preserves the active version", func(t *testing.T) {
		candidate = decode[receipt](t, bins.cliOutput(t, core, candidateDir, "publish", ".", "--parent", first.VersionID))
		if candidate.VersionID == first.VersionID || candidate.ContentDigest == first.ContentDigest {
			t.Fatalf("unexpected candidate %+v", candidate)
		}
		retry := decode[receipt](t, bins.cliOutput(t, core, candidateDir, "publish", ".", "--parent", first.VersionID))
		if candidate != retry {
			t.Fatalf("candidate replay returned %+v, want %+v", retry, candidate)
		}
		active := decode[receipt](t, requireResponse(t, http.MethodGet,
			core+"/v1/procedures/"+slug+"/versions/active", token, nil, http.StatusOK))
		if active.VersionID != first.VersionID {
			t.Fatalf("active export points to %s, want %s", active.VersionID, first.VersionID)
		}
		other = decode[receipt](t, bins.cliOutput(t, core, writePackage(t,
			runManifest("other-proc", "true", "true", "[]"), `export async function run(input) { return input; }`), "publish", "."))
		body, err := json.Marshal(map[string]any{"manifest": json.RawMessage(manifest), "source": "export function run() { return 3; }", "parent_version_id": other.VersionID})
		if err != nil {
			t.Fatal(err)
		}
		requireResponse(t, http.MethodPost, core+"/v1/procedures/"+slug+"/versions", token, body, http.StatusNotFound)
	})
	if candidate.VersionID == "" {
		t.FailNow()
	}
	t.Run("exporter credentials cannot be requested by procedures", func(t *testing.T) {
		manifest := runManifest("exporter-env", "true", "true", `["OTEL_EXPORTER_OTLP_HEADERS"]`)
		requireResponse(t, http.MethodPost, core+"/v1/procedures/exporter-env/versions", token,
			packageJSON(t, manifest, `export async function run() { return true; }`), http.StatusUnprocessableEntity)
	})
	var executedIDs []string
	t.Run("pin runs and activate with compare and swap", func(t *testing.T) {
		useNode26(t)
		input := runInputFile(t, `42`)
		check := func(run journalRun, version string, revision int) {
			t.Helper()
			inspected := decode[journalRun](t, bins.cliOutput(t, core, t.TempDir(), "inspect", run.RunID))
			if inspected.VersionID != version || string(inspected.Input) != "42" ||
				string(inspected.Output) != fmt.Sprintf(`{"revision":%d,"value":42}`, revision) {
				t.Fatalf("unexpected stored result %+v", inspected)
			}
		}
		originalRun := decode[journalRun](t, bins.cliOutput(t, core, t.TempDir(), "run", slug, "--input", input))
		trial := decode[journalRun](t, bins.cliOutput(t, core, t.TempDir(), "run", slug, "--input", input, "--version", candidate.VersionID))
		check(originalRun, first.VersionID, 1)
		check(trial, candidate.VersionID, 2)
		active := decode[receipt](t, requireResponse(t, http.MethodGet, core+"/v1/procedures/"+slug+"/versions/active", token, nil, http.StatusOK))
		if active.VersionID != first.VersionID {
			t.Fatalf("running a candidate changed the active version: %+v", active)
		}
		bins.cliOutput(t, core, t.TempDir(), "activate", slug, candidate.VersionID, "--expect", first.VersionID)
		current := decode[journalRun](t, bins.cliOutput(t, core, t.TempDir(), "run", slug, "--input", input))
		check(current, candidate.VersionID, 2)
		executedIDs = []string{originalRun.RunID, trial.RunID, current.RunID}
		check(originalRun, first.VersionID, 1)

		rival := decode[receipt](t, bins.cliOutput(t, core, writePackage(t, manifest,
			`export async function run(input) { return {value: input, revision: 3}; }`), "publish", ".", "--parent", candidate.VersionID))
		secondRival := decode[receipt](t, bins.cliOutput(t, core, writePackage(t, manifest,
			`export async function run(input) { return {value: input, revision: 4}; }`), "publish", ".", "--parent", candidate.VersionID))
		endpoint := core + "/v1/procedures/" + slug + "/active"
		requireResponse(t, http.MethodPut, endpoint, token, fmt.Appendf(nil,
			`{"version_id":%q,"expected_version_id":%q}`, other.VersionID, candidate.VersionID), http.StatusNotFound)
		type attempt struct {
			id     string
			status int
			err    error
		}
		results := make(chan attempt, 2)
		start := make(chan struct{})
		for _, id := range []string{secondRival.VersionID, rival.VersionID} {
			go func() {
				<-start
				body := fmt.Appendf(nil, `{"version_id":%q,"expected_version_id":%q}`, id, candidate.VersionID)
				status, _, err := request(t.Context(), http.MethodPut, endpoint, token, body)
				results <- attempt{id, status, err}
			}()
		}
		close(start)
		var winners []string
		for range 2 {
			result := <-results
			if result.err != nil || (result.status != http.StatusOK && result.status != http.StatusConflict) {
				t.Fatalf("unexpected activation result %+v", result)
			}
			if result.status == http.StatusOK {
				winners = append(winners, result.id)
			}
		}
		active = decode[receipt](t, requireResponse(t, http.MethodGet, core+"/v1/procedures/"+slug+"/versions/active", token, nil, http.StatusOK))
		if len(winners) != 1 || active.VersionID != winners[0] {
			t.Fatalf("expected one winner matching the active version, got %v and %+v", winners, active)
		}
	})
	t.Run("cursor visits every run across versions with tied timestamps", func(t *testing.T) {
		ids := []string{"10a9e334-7714-4499-a214-166cef510520", "20a9e334-7714-4499-a214-166cef510520", "30a9e334-7714-4499-a214-166cef510520"}
		for i, id := range ids {
			version := []string{first.VersionID, candidate.VersionID}[i%2]
			requireResponse(t, http.MethodPost, core+"/v1/runs", token, registrationBody(id, version, `42`, 30000), http.StatusCreated)
		}
		foreignRun := "40a9e334-7714-4499-a214-166cef510520"
		requireResponse(t, http.MethodPost, core+"/v1/runs", token, registrationBody(foreignRun, other.VersionID, `42`, 30000), http.StatusCreated)
		db, err := pgx.Connect(t.Context(), dsn)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close(t.Context())
		// Deliberately tie the timestamps, including entries from different versions.
		if _, err := db.Exec(t.Context(), `UPDATE runs SET started_at = '2020-01-01T00:00:00Z', deadline_at = '2020-01-01T00:00:30Z'`); err != nil {
			t.Fatal(err)
		}
		want := append(append([]string{}, executedIDs...), ids...)
		sort.Sort(sort.Reverse(sort.StringSlice(want)))
		var visited []string
		args := []string{"runs", slug, "--limit", "2"}
		for range len(want) + 1 {
			type page struct {
				Runs []struct {
					RunID  string `json:"run_id"`
					Status string `json:"status"`
				} `json:"runs"`
				NextCursor string `json:"next_cursor"`
			}
			response := decode[page](t, bins.cliOutput(t, core, t.TempDir(), args...))
			if len(response.Runs) == 0 || len(response.Runs) > 2 {
				t.Fatalf("unexpected page %+v", response)
			}
			for _, run := range response.Runs {
				visited = append(visited, run.RunID)
				for _, expired := range ids {
					if run.RunID == expired && run.Status != "unknown" {
						t.Fatalf("expected expired run %s to be unknown, got %s", run.RunID, run.Status)
					}
				}
			}
			if response.NextCursor == "" {
				break
			}
			args = []string{"runs", slug, "--limit", "2", "--cursor", response.NextCursor}
		}
		if !reflect.DeepEqual(visited, want) {
			t.Fatalf("run history returned %v, want %v", visited, want)
		}
		requireResponse(t, http.MethodGet, core+"/v1/runs?procedure="+slug+"&cursor=invalid", token, nil, http.StatusBadRequest)
	})
}
