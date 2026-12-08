package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type journalRun struct {
	RunID        string          `json:"run_id"`
	VersionID    string          `json:"version_id"`
	ExecutorKind string          `json:"executor_kind"`
	Status       string          `json:"status"`
	Input        json.RawMessage `json:"input"`
	Output       json.RawMessage `json:"output"`
	Error        *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
	StartedAt  time.Time  `json:"started_at"`
	DeadlineAt time.Time  `json:"deadline_at"`
	FinishedAt *time.Time `json:"finished_at"`
}

func TestStage3(t *testing.T) {
	databaseURL := os.Getenv("WRAPEO_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set WRAPEO_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	bins := build(t)
	t.Setenv("WRAPEO_RUN_TIMEOUT", "30s")
	t.Run("runs downloaded Node procedure and inspects its journal", func(t *testing.T) {
		useNode26(t)
		t.Setenv("PROCEDURE_SETTING", "expected")
		t.Setenv("WRAPEO_DATABASE_URL", "database-secret")
		t.Setenv("WRAPEO_EMBEDDING_API_KEY", "embedding-secret")
		t.Setenv("UNDECLARED_SETTING", "not-for-js")
		first := numberSource(t, 17)
		second := numberSource(t, 25)
		dsn := testSchema(t, databaseURL)
		baseURL, stop := bins.startCore(t, dsn)
		packageManifest := `{"slug":"sum-sources","description":"Summarize data from two sources.","format_version":1,"runtime":"node26-esm",
			"required_env":["PROCEDURE_SETTING"],
			"input_schema":{"type":"array","items":{"type":"string"},"minItems":2,"maxItems":2},
			"output_schema":{"type":"object","required":["sum","configured","has_secrets"],
				"properties":{"sum":{"type":"integer"},"configured":{"type":"boolean"},"has_secrets":{"type":"boolean"}}}}`
		packageSource := `
			export async function run(urls) {
			  console.log("procedure output must not corrupt CLI JSON");
			  const values = await Promise.all(urls.map(async url => (await fetch(url)).json()));
			  return {
			    sum: values[0] + values[1],
			    configured: process.env.PROCEDURE_SETTING === "expected",
			    has_secrets: ["WRAPEO_TOKEN", "WRAPEO_DATABASE_URL", "WRAPEO_EMBEDDING_API_KEY", "UNDECLARED_SETTING"]
			      .some(name => process.env[name] !== undefined)
			  };
			}
		`
		published := decode[receipt](t, bins.cliOutput(t, baseURL, writePackage(t, packageManifest, packageSource), "publish", "."))
		dir := t.TempDir()
		input, err := json.Marshal([]string{first, second})
		if err != nil {
			t.Fatal(err)
		}
		inputFile := filepath.Join(dir, "input.json")
		if err := os.WriteFile(inputFile, input, 0o600); err != nil {
			t.Fatal(err)
		}
		executed := decode[journalRun](t, bins.cliOutput(t, baseURL, dir, "run", "sum-sources", "--input", inputFile))
		stop()
		baseURL, _ = bins.startCore(t, dsn)
		inspected := decode[journalRun](t, bins.cliOutput(t, baseURL, dir, "inspect", executed.RunID))
		if !reflect.DeepEqual(executed, inspected) || inspected.RunID == "" || inspected.VersionID != published.VersionID ||
			inspected.ExecutorKind != "local" || inspected.Status != "succeeded" || inspected.Error != nil || inspected.FinishedAt == nil ||
			!inspected.DeadlineAt.After(inspected.StartedAt) || inspected.FinishedAt.Before(inspected.StartedAt) {
			t.Fatalf("invalid run record: %+v, after inspect: %+v", executed, inspected)
		}
		if !reflect.DeepEqual(decode[any](t, inspected.Input), decode[any](t, input)) {
			t.Fatal("journal input differs from the supplied input")
		}
		want := map[string]any{"sum": float64(42), "configured": true, "has_secrets": false}
		if output := decode[map[string]any](t, inspected.Output); !reflect.DeepEqual(output, want) {
			t.Fatalf("journal output %+v, want %+v", output, want)
		}
		t.Logf("run %s pinned version %s and produced sum=42", inspected.RunID, inspected.VersionID)
	})
	t.Run("accepts inline JSON and preserves existing input paths", func(t *testing.T) {
		useNode26(t)
		core, _ := bins.startCore(t, testSchema(t, databaseURL))
		const slug = "inline-input"
		version := decode[receipt](t, bins.cliOutput(t, core,
			writePackage(t, runManifest(slug, "true", "true", "[]"),
				`export function run(input) { return input }`), "publish", "."))
		dir := t.TempDir()
		for _, data := range []string{`{"nested":["text with spaces",true]}`, `["entry"]`, `"quoted string"`, "42", "false", "null"} {
			got := decode[journalRun](t, bins.cliOutput(t, core, dir, "run", slug, "--version", version.VersionID, "--input", " "+data+" "))
			if got.Status != "succeeded" || got.VersionID != version.VersionID || string(got.Input) != data || string(got.Output) != data {
				t.Fatalf("unexpected round trip for %s: %+v", data, got)
			}
		}
		if err := os.WriteFile(filepath.Join(dir, "42"), []byte(`"contents from file"`), 0o600); err != nil {
			t.Fatal(err)
		}
		got := decode[journalRun](t, bins.cliOutput(t, core, dir, "run", slug, "--input", "42"))
		if string(got.Output) != `"contents from file"` {
			t.Fatalf("existing file should take precedence, got %s", got.Output)
		}
		bins.requireCLIFailure(t, core, dir, "--input must be a readable JSON file or a valid JSON value", "run", slug, "--input", `{"incomplete":`)
		bins.requireCLIFailure(t, core, dir, "invalid run input", "run", slug, "--input", "9007199254740993")
	})
	t.Run("Core enforces input and output schema before writing", func(t *testing.T) {
		baseURL, _ := bins.startCore(t, testSchema(t, databaseURL))
		const procedureSlug = "checked-values"
		for _, env := range []string{`["wrapeo_token"]`, `["WRAPEO_EMBEDDING_API_KEY"]`, `["PGPASSWORD"]`, `["WRAPEO_ANALYTICS_DATABASE_URL"]`} {
			body := packageJSON(t, runManifest(procedureSlug, "true", "true", env), source)
			requireResponse(t, http.MethodPost, baseURL+"/v1/procedures/"+procedureSlug+"/versions", token, body, http.StatusUnprocessableEntity)
		}
		published := decode[receipt](t, bins.cliOutput(t, baseURL,
			writePackage(t, runManifest(procedureSlug, `{"type":"integer"}`, `{"type":"null"}`, "[]"),
				`export async function run(input) { return null; }`), "publish", "."))
		const id = "8c1e6d38-b093-49f2-a508-4cf477fd9309"
		endpoint := baseURL + "/v1/runs"
		runURL := endpoint + "/" + id
		register := func(input string) []byte {
			return []byte(fmt.Sprintf(`{"run_id":%q,"version_id":%q,"executor_kind":"local","timeout_ms":30000,"input":%s}`, id, published.VersionID, input))
		}
		requireResponse(t, http.MethodPost, endpoint, "wrong-token", register("42"), http.StatusUnauthorized)
		for _, field := range []string{`"RUN_ID"`, fmt.Sprintf(`"run_id":%q,"run_id"`, id)} {
			malformed := bytes.Replace(register("42"), []byte(`"run_id"`), []byte(field), 1)
			requireResponse(t, http.MethodPost, endpoint, token, malformed, http.StatusBadRequest)
			requireResponse(t, http.MethodGet, runURL, token, nil, http.StatusNotFound)
		}
		for _, invalid := range []string{`"bad input"`, "9007199254740993", `"\u0000"`, `"` + strings.Repeat("x", 1<<20) + `"`} {
			requireResponse(t, http.MethodPost, endpoint, token, register(invalid), http.StatusUnprocessableEntity)
			requireResponse(t, http.MethodGet, runURL, token, nil, http.StatusNotFound)
		}
		dir := t.TempDir()
		bins.requireCLIFailure(t, baseURL, dir, "HTTP 422", "run", procedureSlug, "--input", runInputFile(t, `"bad input"`))

		started := decode[journalRun](t, requireResponse(t, http.MethodPost, endpoint, token, register("42"), http.StatusCreated))
		if started.Status != "running" || started.FinishedAt != nil || started.RunID != id {
			t.Fatalf("invalid registration: %+v", started)
		}
		requireResponse(t, http.MethodPut, runURL+"/result", token, []byte(`{"status":"succeeded","output":42}`), http.StatusUnprocessableEntity)
		requireResponse(t, http.MethodPut, runURL+"/result", token,
			[]byte(`{"status":"succeeded","output":null,"error":null}`), http.StatusUnprocessableEntity)
		stillRunning := decode[journalRun](t, requireResponse(t, http.MethodGet, runURL, token, nil, http.StatusOK))
		if !reflect.DeepEqual(started, stillRunning) {
			t.Fatalf("invalid output changed the registered run: %+v", stillRunning)
		}
		finished := decode[journalRun](t, requireResponse(t, http.MethodPut, runURL+"/result", token,
			[]byte(`{"status":"succeeded","output":null}`), http.StatusOK))
		if finished.Status != "succeeded" || string(finished.Output) != "null" || finished.FinishedAt == nil {
			t.Fatalf("JSON null was not stored as a successful output: %+v", finished)
		}
		requireResponse(t, http.MethodPut, runURL+"/result", token, []byte(`{"status":"succeeded","output":null}`), http.StatusOK)
		t.Log("invalid input and output returned HTTP 422; corrected JSON null output was recorded")
	})
	t.Run("round trips large inputs and outputs with compact exponent notation", func(t *testing.T) {
		useNode26(t)
		baseURL, _ := bins.startCore(t, testSchema(t, databaseURL))
		const procedureSlug = "numeric-round-trip"
		bins.cliOutput(t, baseURL, writePackage(t, runManifest(procedureSlug, "true", "true", "[]"),
			`export async function run(input) { return input; }`), "publish", ".")
		input := "[" + strings.Repeat("1e+300,", 99_999) + "1e+300]"
		run := decode[journalRun](t, bins.cliOutput(t, baseURL, t.TempDir(), "run", procedureSlug, "--input", runInputFile(t, input)))
		inspected := decode[journalRun](t, bins.cliOutput(t, baseURL, t.TempDir(), "inspect", run.RunID))
		if run.Status != "succeeded" || string(inspected.Input) != input || string(inspected.Output) != input {
			t.Fatalf("numeric round trip returned status %s, input %d bytes and output %d bytes", inspected.Status, len(inspected.Input), len(inspected.Output))
		}
		t.Logf("journal retained input and output at %d bytes each", len(input))
	})
	t.Run("does not start Node before registration is confirmed", func(t *testing.T) {
		useNode26(t)
		baseURL, _ := bins.startCore(t, testSchema(t, databaseURL))
		const procedureSlug = "confirmed-execution"
		bins.cliOutput(t, baseURL, writePackage(t, runManifest(procedureSlug, `{"type":"string"}`, "true", "[]"),
			`export async function run(url) { await fetch(url); return true; }`), "publish", ".")
		var effects atomic.Int64
		source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			effects.Add(1)
			w.WriteHeader(http.StatusNoContent)
		}))
		t.Cleanup(source.Close)
		target, err := url.Parse(baseURL)
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct{ name, timeout string }{{"in time", "30s"}, {"after deadline", "100ms"}} {
			t.Run(tc.name, func(t *testing.T) {
				t.Setenv("WRAPEO_RUN_TIMEOUT", tc.timeout)
				registered := make(chan struct{})
				release := make(chan struct{})
				proxy := httputil.NewSingleHostReverseProxy(target)
				proxy.ModifyResponse = func(response *http.Response) error {
					if response.Request.Method == http.MethodPost && response.Request.URL.Path == "/v1/runs" {
						close(registered)
						<-release
					}
					return nil
				}
				server := httptest.NewServer(proxy)
				t.Cleanup(server.Close)
				cmd := stage3CLI(t, bins, server.URL, "run", procedureSlug, "--input", runInputFile(t, fmt.Sprintf("%q", source.URL)))
				var output, stderr bytes.Buffer
				cmd.Stdout, cmd.Stderr = &output, &stderr
				if err := cmd.Start(); err != nil {
					t.Fatal(err)
				}
				select {
				case <-registered:
				case <-time.After(5 * time.Second):
					close(release)
					_ = cmd.Process.Kill()
					t.Fatalf("Core did not acknowledge registration: %v, %s", cmd.Wait(), stderr.String())
				}
				before := effects.Load()
				time.Sleep(250 * time.Millisecond)
				during := effects.Load()
				close(release)
				err := cmd.Wait()
				if before != during {
					t.Fatal("procedure started before the acknowledgement was released")
				}
				record := decode[journalRun](t, output.Bytes())
				executions := effects.Load() - before
				if tc.name == "in time" {
					if err != nil || executions != 1 || record.Status != "succeeded" {
						t.Fatalf("run after acknowledgement: %v, status %s, %d executions, %s", err, record.Status, executions, stderr.String())
					}
				} else if err == nil || executions != 0 || record.Status != "failed" ||
					record.Error == nil || record.Error.Code != "deadline_before_execution" {
					t.Fatalf("late acknowledgement: %v, record %+v, %d executions", err, record, executions)
				}
			})
		}
	})
	t.Run("records execution failures and a time limit", func(t *testing.T) {
		baseURL, _ := bins.startCore(t, testSchema(t, databaseURL))
		for _, tc := range []struct {
			slug, source, schema, env, code, status string
		}{
			{"throw-error", `throw new Error("private application data")`, "true", "[]", "procedure_error", "failed"},
			{"runtime-absent", "return true", "true", "[]", "runtime_missing", "failed"},
			{"missing-setting", "return true", "true", `["WRAPEO_STAGE3_MISSING_SETTING"]`, "missing_environment", "failed"},
			{"invalid-output", `return "value"`, `{"type":"integer"}`, "[]", "invalid_output", "failed"},
			{"large-output", `return "x".repeat(1 << 20)`, "true", "[]", "output_limit", "failed"},
			{"node-timeout", `while (true) {}`, "true", "[]", "timeout", "unknown"},
		} {
			t.Run(tc.slug, func(t *testing.T) {
				if tc.code == "runtime_missing" {
					t.Setenv("PATH", t.TempDir())
				} else {
					useNode26(t)
				}
				if tc.code == "timeout" {
					t.Setenv("WRAPEO_RUN_TIMEOUT", "300ms")
				}
				if tc.code == "missing_environment" {
					t.Setenv("WRAPEO_STAGE3_MISSING_SETTING", "")
					if err := os.Unsetenv("WRAPEO_STAGE3_MISSING_SETTING"); err != nil {
						t.Fatal(err)
					}
				}
				published := decode[receipt](t, bins.cliOutput(t, baseURL, writePackage(t,
					runManifest(tc.slug, "true", tc.schema, tc.env),
					"export async function run() { "+tc.source+" }"), "publish", "."))
				cmd := stage3CLI(t, bins, baseURL, "run", tc.slug, "--input", runInputFile(t, "null"))
				output, err := cmd.Output()
				var failure *exec.ExitError
				if !errors.As(err, &failure) || !bytes.Contains(failure.Stderr, []byte(tc.status)) {
					t.Fatalf("run returned %v, stdout=%q", err, output)
				}
				record := decode[journalRun](t, output)
				inspected := decode[journalRun](t, bins.cliOutput(t, baseURL, t.TempDir(), "inspect", record.RunID))
				if !reflect.DeepEqual(inspected, record) || record.VersionID != published.VersionID ||
					record.Status != tc.status || record.Error == nil || record.Error.Code != tc.code ||
					record.FinishedAt == nil || len(record.Output) != 0 {
					t.Fatalf("invalid error record: %+v", record)
				}
				if strings.Contains(record.Error.Message, "private application data") {
					t.Fatal("JavaScript error message leaked into the run journal")
				}
				t.Logf("journal stored %s with code %s", record.Status, record.Error.Code)
			})
		}
	})
	t.Run("interrupt records unknown after Node has started", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("Go cannot send os.Interrupt to a child process on Windows")
		}
		useNode26(t)
		baseURL, _ := bins.startCore(t, testSchema(t, databaseURL))
		const procedureSlug = "interrupted-procedure"
		bins.cliOutput(t, baseURL, writePackage(t, runManifest(procedureSlug, `{"type":"string"}`, "true", "[]"),
			`export async function run(url) { await fetch(url); while (true) {} }`), "publish", ".")
		started := make(chan struct{}, 1)
		source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			started <- struct{}{}
			w.WriteHeader(http.StatusNoContent)
		}))
		t.Cleanup(source.Close)
		cmd := stage3CLI(t, bins, baseURL, "run", procedureSlug, "--input", runInputFile(t, fmt.Sprintf("%q", source.URL)))
		var output, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &output, &stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Signal(os.Interrupt)
			t.Fatalf("procedure did not start: %v, %s", cmd.Wait(), stderr.String())
		}
		if err := cmd.Process.Signal(os.Interrupt); err != nil {
			_ = cmd.Wait()
			t.Fatal(err)
		}
		if err := cmd.Wait(); err == nil {
			t.Fatal("interrupted CLI exited successfully")
		}
		record := decode[journalRun](t, output.Bytes())
		inspected := decode[journalRun](t, bins.cliOutput(t, baseURL, t.TempDir(), "inspect", record.RunID))
		if !reflect.DeepEqual(record, inspected) || record.Status != "unknown" || record.Error == nil || record.Error.Code != "interrupted" {
			t.Fatalf("unexpected interrupted run record %+v, stderr=%s", record, stderr.String())
		}
	})
}

func stage3CLI(t *testing.T, bins binaries, baseURL string, args ...string) *exec.Cmd {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, bins.cli, args...)
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), "WRAPEO_LEGACY_EXECUTION=1", "WRAPEO_URL="+baseURL, "WRAPEO_TOKEN="+token)
	return cmd
}

func runManifest(slug, inputSchema, outputSchema, requiredEnv string) string {
	return fmt.Sprintf(`{"slug":%q,"description":"A local execution fixture.","format_version":1,"runtime":"node26-esm",
		"input_schema":%s,"output_schema":%s,"required_env":%s}`, slug, inputSchema, outputSchema, requiredEnv)
}

func runInputFile(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "input.json")
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func useNode26(t *testing.T) {
	t.Helper()
	node := os.Getenv("WRAPEO_TEST_NODE26")
	if node == "" {
		var err error
		node, err = exec.LookPath("node")
		if err != nil {
			t.Skip("Node.js 26 is needed for the execution test")
		}
	}
	output, err := exec.CommandContext(t.Context(), node, "--version").Output()
	if err != nil || !strings.HasPrefix(string(output), "v26.") {
		if os.Getenv("WRAPEO_TEST_NODE26") != "" {
			t.Fatalf("WRAPEO_TEST_NODE26 returned %q, %v", output, err)
		}
		t.Skipf("Node.js 26 is needed, got %q", output)
	}
	t.Setenv("PATH", filepath.Dir(node)+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Logf("runtime %s", strings.TrimSpace(string(output)))
}

func numberSource(t *testing.T, value int) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintln(w, value)
	}))
	t.Cleanup(server.Close)
	return server.URL
}
