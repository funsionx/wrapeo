package integration_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestStage4(t *testing.T) {
	databaseURL := os.Getenv("WRAPEO_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set WRAPEO_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	bins := build(t)
	t.Setenv("WRAPEO_RUN_TIMEOUT", "30s")
	t.Run("replays registration and result only when the content matches", func(t *testing.T) {
		baseURL, _ := bins.startCore(t, testSchema(t, databaseURL))
		manifest := runManifest("delivery-retry", "true", "true", "[]")
		published := decode[receipt](t, bins.cliOutput(t, baseURL,
			writePackage(t, manifest, `export async function run(input) { return input; }`), "publish", "."))
		const id = "8c1e6d38-b093-49f2-a508-4cf477fd9309"
		const other = "7c1e6d38-b093-49f2-a508-4cf477fd9309"
		runsURL := baseURL + "/v1/runs"
		initial := registrationBody(id, published.VersionID, `{"value":42,"name":"demo"}`, 30000)
		created := decode[journalRun](t, requireResponse(t, http.MethodPost, runsURL, token, initial, http.StatusCreated))
		repeat := registrationBody(id, published.VersionID, `{ "name": "demo", "value":42.0 }`, 30000)
		replayed := decode[journalRun](t, requireResponse(t, http.MethodPost, runsURL, token, repeat, http.StatusOK))
		if !reflect.DeepEqual(created, replayed) {
			t.Fatalf("replay changed registration: %+v, %+v", created, replayed)
		}
		for _, changed := range [][]byte{
			registrationBody(id, published.VersionID, `{"value":41,"name":"demo"}`, 30000),
			registrationBody(id, published.VersionID, `{"value":42,"name":"demo"}`, 40000),
			registrationBody(id, other, `{"value":42,"name":"demo"}`, 30000),
		} {
			requireResponse(t, http.MethodPost, runsURL, token, changed, http.StatusConflict)
		}
		endpoint := runsURL + "/" + id + "/result"
		result := decode[journalRun](t, requireResponse(t, http.MethodPut, endpoint, token,
			[]byte(`{"status":"succeeded","output":{"value":42}}`), http.StatusOK))
		identical := decode[journalRun](t, requireResponse(t, http.MethodPut, endpoint, token,
			[]byte(`{"status":"succeeded","output":{"value":42.0}}`), http.StatusOK))
		if !reflect.DeepEqual(result, identical) || result.FinishedAt == nil {
			t.Fatalf("replay changed result: %+v, %+v", result, identical)
		}
		requireResponse(t, http.MethodPut, endpoint, token, []byte(`{"status":"succeeded","output":{"value":41}}`), http.StatusConflict)
		after := decode[journalRun](t, requireResponse(t, http.MethodPost, runsURL, token, initial, http.StatusOK))
		if !reflect.DeepEqual(result, after) {
			t.Fatalf("registration replay modified a completed run: %+v", after)
		}
	})
	for _, tc := range []struct {
		name, method      string
		drops, executions int
		replaceResponse   bool
		delay             time.Duration
	}{
		{"lost registration response", http.MethodPost, 1, 1, false, 0},
		{"lost result response", http.MethodPut, 1, 1, false, 0},
		{"exhausted registration delivery", http.MethodPost, 3, 0, false, 0},
		{"exhausted result delivery", http.MethodPut, 3, 1, false, 0},
		{"incomplete registration acknowledgement", http.MethodPost, 1, 1, true, 0},
		{"incomplete result acknowledgement", http.MethodPut, 1, 1, true, 0},
		{"exhausted incomplete acknowledgements", http.MethodPut, 3, 1, true, 0},
		{"slow registration acknowledgement", http.MethodPost, 0, 1, false, 3500 * time.Millisecond},
		{"slow result acknowledgement", http.MethodPut, 0, 1, false, 3500 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			useNode26(t)
			dsn := testSchema(t, databaseURL)
			core, _ := bins.startCore(t, dsn)
			const slug = "retry-execution"
			published := decode[receipt](t, bins.cliOutput(t, core, writePackage(t,
				runManifest(slug, `{"type":"string"}`, `{"type":"boolean"}`, "[]"),
				`export async function run(url) { const reply = await fetch(url); return reply.ok; }`), "publish", "."))
			var executions atomic.Int64
			source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				executions.Add(1)
				w.WriteHeader(http.StatusNoContent)
			}))
			t.Cleanup(source.Close)
			proxyURL, requests := lossyRunProxy(t, core, tc.method, tc.drops, tc.replaceResponse, tc.delay)
			cmd := stage3CLI(t, bins, proxyURL, "run", slug, "--input", runInputFile(t, fmt.Sprintf("%q", source.URL)))
			output, err := cmd.Output()
			if tc.drops < 3 {
				if err != nil {
					t.Fatalf("run failed with an impaired acknowledgement: %v, %s", err, stage4Stderr(err))
				}
			} else {
				var failure *exec.ExitError
				if !errors.As(err, &failure) || !bytes.Contains(failure.Stderr, []byte("run")) {
					t.Fatalf("expected a nonzero exit and delivery diagnostic, got %v", err)
				}
				if fields := decode[map[string]json.RawMessage](t, output); len(fields) != 1 || fields["run_id"] == nil {
					t.Fatalf("expected a receipt containing only run_id, got %s", output)
				}
			}
			var transmitted []runRequestSample
			for len(requests) != 0 {
				transmitted = append(transmitted, <-requests)
			}
			expectedAttempts := min(tc.drops+1, 3)
			if len(transmitted) != expectedAttempts {
				t.Fatalf("sent %d attempts, want %d", len(transmitted), expectedAttempts)
			}
			for _, retry := range transmitted[1:] {
				if retry.path != transmitted[0].path || !bytes.Equal(retry.body, transmitted[0].body) {
					t.Fatal("retry changed the URL or body")
				}
			}
			returned := decode[journalRun](t, output)
			if tc.drops == 3 {
				stderr := stage4Stderr(err)
				want := "\nHint: Check the journal with wrapeo inspect " + returned.RunID + " before starting another run.\n"
				if strings.Count(stderr, "Hint:") != 1 || !strings.HasSuffix(stderr, want) {
					t.Fatalf("expected one recovery hint for the original run, got %q", stderr)
				}
			}
			if tc.method == http.MethodPost {
				if registered := decode[journalRun](t, transmitted[0].body); registered.RunID != returned.RunID {
					t.Fatal("CLI receipt does not match the registered run ID")
				}
			} else if transmitted[0].path != "/v1/runs/"+returned.RunID+"/result" {
				t.Fatal("CLI receipt does not match the finished run ID")
			}
			inspected := decode[journalRun](t, bins.cliOutput(t, core, t.TempDir(), "inspect", returned.RunID))
			if got := executions.Load(); got != int64(tc.executions) {
				t.Fatalf("external execution count %d, want %d", got, tc.executions)
			}
			status := "succeeded"
			if tc.executions == 0 {
				status = "running"
			}
			if inspected.VersionID != published.VersionID || inspected.Status != status {
				t.Fatalf("unexpected run %+v, want status %s", inspected, status)
			}
			if tc.drops < 3 && !reflect.DeepEqual(inspected, returned) {
				t.Fatal("successful CLI response differs from the recorded result")
			}
			db, err := pgx.Connect(t.Context(), dsn)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close(t.Context())
			var count int
			if err := db.QueryRow(t.Context(), "SELECT count(*) FROM runs").Scan(&count); err != nil || count != 1 {
				t.Fatalf("journal contains %d runs, err=%v", count, err)
			}
			t.Logf("run %s, HTTP attempts=%d, journal rows=%d, external executions=%d", returned.RunID, len(transmitted), count, executions.Load())
		})
	}
	t.Run("lost executor expires and a late result resolves the same run", func(t *testing.T) {
		dsn := testSchema(t, databaseURL)
		core, _ := bins.startCore(t, dsn)
		t.Setenv("WRAPEO_RUN_TIMEOUT", "600ms")
		const slug = "abandoned-execution"
		published := decode[receipt](t, bins.cliOutput(t, core, writePackage(t, runManifest(slug, "true", "true", "[]"),
			`export async function run(input) { return input; }`), "publish", "."))
		target, err := url.Parse(core)
		if err != nil {
			t.Fatal(err)
		}
		proxy := httputil.NewSingleHostReverseProxy(target)
		committed, blocked := make(chan journalRun, 1), make(chan struct{})
		proxy.ModifyResponse = func(response *http.Response) error {
			if response.Request.Method == http.MethodPost && response.Request.URL.Path == "/v1/runs" {
				defer response.Body.Close()
				var record journalRun
				if err := json.NewDecoder(response.Body).Decode(&record); err != nil {
					return err
				}
				committed <- record
				<-blocked
				return errors.New("executor stopped")
			}
			return nil
		}
		server := httptest.NewServer(proxy)
		t.Cleanup(server.Close)
		cmd := stage3CLI(t, bins, server.URL, "run", slug, "--input", runInputFile(t, "42"))
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		var registered journalRun
		select {
		case registered = <-committed:
		case <-time.After(5 * time.Second):
			close(blocked)
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			t.Fatal("registration did not reach Core")
		}
		err = cmd.Process.Kill()
		close(blocked)
		_ = cmd.Wait()
		if err != nil || registered.Status != "running" || registered.RunID == "" {
			t.Fatalf("killing registered executor: %v, record %+v", err, registered)
		}
		var expired journalRun
		for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); {
			expired = decode[journalRun](t, bins.cliOutput(t, core, t.TempDir(), "inspect", registered.RunID))
			if expired.Status == "unknown" {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if expired.Status != "unknown" || expired.Error == nil || expired.Error.Code != "deadline_exceeded" || expired.FinishedAt != nil ||
			expired.VersionID != published.VersionID {
			t.Fatalf("expired record %+v", expired)
		}
		endpoint := core + "/v1/runs/" + registered.RunID + "/result"
		result := []byte(`{"status":"succeeded","output":42}`)
		late := decode[journalRun](t, requireResponse(t, http.MethodPut, endpoint, token, result, http.StatusOK))
		if late.Status != "succeeded" || late.Error != nil || string(late.Output) != "42" || late.FinishedAt == nil ||
			!late.FinishedAt.After(late.DeadlineAt) || late.RunID != expired.RunID {
			t.Fatalf("late result did not resolve the existing run: %+v", late)
		}
		requireResponse(t, http.MethodPut, endpoint, token, result, http.StatusOK)
		requireResponse(t, http.MethodPut, endpoint, token, []byte(`{"status":"succeeded","output":43}`), http.StatusConflict)
		t.Logf("run %s became unknown at the deadline and was resolved by a late result", late.RunID)
	})
}

type runRequestSample struct {
	path string
	body []byte
}

func lossyRunProxy(t *testing.T, baseURL, method string, drops int, replaceResponse bool, delay time.Duration) (string, <-chan runRequestSample) {
	t.Helper()
	target, err := url.Parse(baseURL)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	drop := errors.New("deliberately lost response")
	var requestsSeen atomic.Int64
	isRunRequest := func(r *http.Request) bool {
		return r.Method == method && strings.HasPrefix(r.URL.Path, "/v1/runs")
	}
	proxy.ModifyResponse = func(response *http.Response) error {
		if isRunRequest(response.Request) {
			if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusCreated {
				t.Errorf("Core returned %d before the proxy changed the response", response.StatusCode)
			}
			time.Sleep(delay)
			if requestsSeen.Add(1) <= int64(drops) {
				if replaceResponse {
					_ = response.Body.Close()
					response.Body = io.NopCloser(strings.NewReader("{}"))
					response.ContentLength = 2
					response.Header.Set("Content-Length", "2")
					return nil
				}
				return drop
			}
		}
		return nil
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, err error) {
		if !errors.Is(err, drop) {
			http.Error(w, "unexpected proxy failure", http.StatusBadGateway)
			return
		}
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_ = conn.Close()
	}
	requests := make(chan runRequestSample, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isRunRequest(r) {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
				http.Error(w, "read request", http.StatusBadRequest)
				return
			}
			_ = r.Body.Close()
			r.Body = io.NopCloser(bytes.NewReader(body))
			requests <- runRequestSample{r.URL.Path, body}
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	return server.URL, requests
}

func stage4Stderr(err error) string {
	var failure *exec.ExitError
	if errors.As(err, &failure) {
		return string(failure.Stderr)
	}
	return ""
}

func registrationBody(id, versionID, input string, timeoutMS int) []byte {
	return []byte(fmt.Sprintf(`{"run_id":%q,"version_id":%q,"executor_kind":"local","timeout_ms":%d,"input":%s}`,
		id, versionID, timeoutMS, input))
}
