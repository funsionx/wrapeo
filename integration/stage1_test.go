package integration_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	token    = "stage1-test-token"
	slug     = "hello"
	manifest = `{"slug":"hello","description":"Greet the user by name — a simple example","format_version":1,"runtime":"node26-esm","input_schema":{"type":"object"},"output_schema":{"type":"string"}}`
	source   = "export async function run(input) {\r\n  return 'Hello, ' + input.name + ' — welcome!';\r\n}\r\n"
)

type binaries struct {
	core string
	cli  string
}

type receipt struct {
	VersionID     string `json:"version_id"`
	ContentDigest string `json:"content_digest"`
}

func TestStage1(t *testing.T) {
	databaseURL := os.Getenv("WRAPEO_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set WRAPEO_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	bins := build(t)
	t.Run("publish and pull after Core restart", func(t *testing.T) {
		dsn := testSchema(t, databaseURL)
		baseURL, stop := bins.startCore(t, dsn)
		packageDir := writePackage(t, manifest, source)
		published := decode[receipt](t, bins.cliOutput(t, baseURL, packageDir, "publish", "."))
		if published.VersionID == "" {
			t.Fatal("publish returned an empty version ID")
		}
		stop()

		baseURL, _ = bins.startCore(t, dsn)
		destination := t.TempDir()
		pulled := decode[receipt](t, bins.cliOutput(t, baseURL, destination, "pull", slug))
		if pulled != published {
			t.Fatalf("pulled version %+v, published %+v", pulled, published)
		}
		if got := readFile(t, destination, "main.mjs"); !bytes.Equal(got, []byte(source)) {
			t.Fatalf("source changed during export: %q", got)
		}
		gotManifest := decode[any](t, readFile(t, destination, "wrapeo.json"))
		if !reflect.DeepEqual(gotManifest, decode[any](t, []byte(manifest))) {
			t.Fatalf("manifest changed during export: %v", gotManifest)
		}
		t.Logf("published and pulled version %s with byte-identical JS and equivalent manifest", pulled.VersionID)
	})
	t.Run("parallel first publications share one version", func(t *testing.T) {
		baseURL, _ := bins.startCore(t, testSchema(t, databaseURL))
		endpoint := versionsURL(baseURL)
		body := packageJSON(t, manifest, source)
		start := make(chan struct{})
		type publication struct {
			status int
			body   []byte
			err    error
		}
		results := make(chan publication, 2)
		for range 2 {
			go func() {
				<-start
				status, body, err := request(t.Context(), http.MethodPost, endpoint, token, body)
				results <- publication{status, body, err}
			}()
		}
		close(start)
		first, second := <-results, <-results
		if first.err != nil || second.err != nil {
			t.Fatalf("parallel publish: %v and %v", first.err, second.err)
		}
		if first.status == http.StatusOK {
			first, second = second, first
		}
		if first.status != http.StatusCreated || second.status != http.StatusOK {
			t.Fatalf("expected 201 and 200, got %d %s and %d %s", first.status, first.body, second.status, second.body)
		}
		created := decode[receipt](t, first.body)
		if created.VersionID == "" || decode[receipt](t, second.body) != created {
			t.Fatalf("publications resolved to different versions: %s, %s", first.body, second.body)
		}
		byID := requireResponse(t, http.MethodGet, endpoint+"/"+created.VersionID, token, nil, http.StatusOK)
		active := requireResponse(t, http.MethodGet, endpoint+"/active", token, nil, http.StatusOK)
		if !bytes.Equal(byID, active) || decode[receipt](t, active) != created {
			t.Fatalf("active and explicit version should resolve to the published package: %s, %s", active, byID)
		}
		requireResponse(t, http.MethodGet, endpoint+"/"+strings.ReplaceAll(created.VersionID, "-", "_"), token, nil, http.StatusBadRequest)
		t.Logf("parallel requests returned HTTP 201 and 200 for %s", created.VersionID)
	})
	t.Run("digest ignores manifest formatting but includes JS bytes", func(t *testing.T) {
		baseURL, _ := bins.startCore(t, testSchema(t, databaseURL))
		first := decode[receipt](t, bins.cliOutput(t, baseURL, writePackage(t, manifest, source), "publish", "."))
		var reflowed bytes.Buffer
		if err := json.Indent(&reflowed, []byte(manifest), "", "    "); err != nil {
			t.Fatal(err)
		}
		receiptAfterFormatting := decode[receipt](t, requireResponse(t, http.MethodPost, versionsURL(baseURL), token,
			packageJSON(t, reflowed.String()+"\n", source), http.StatusOK))
		if receiptAfterFormatting != first {
			t.Fatalf("formatting changed publication: %+v, %+v", first, receiptAfterFormatting)
		}
		changedSource := source + "\n"
		// Publish as a first version in a separate installation with the same manifest and slug.
		otherURL, _ := bins.startCore(t, testSchema(t, databaseURL))
		withChangedSource := decode[receipt](t, bins.cliOutput(t, otherURL, writePackage(t, manifest, changedSource), "publish", "."))
		if first.ContentDigest != "36aec99d199dd6dd3c38c3832aea1101280a4a08e8c7433a40ca9e3a73583a2e" ||
			withChangedSource.ContentDigest != "444507960095287487fe0a32944d9ba21a340eed2396f5f29cb516136c0c8c02" {
			t.Fatalf("unexpected digests: %s and %s", first.ContentDigest, withChangedSource.ContentDigest)
		}
		requireResponse(t, http.MethodPost, versionsURL(baseURL), token, packageJSON(t, manifest, changedSource), http.StatusConflict)
		active := requireResponse(t, http.MethodGet, versionsURL(baseURL)+"/active", token, nil, http.StatusOK)
		if decode[receipt](t, active) != first {
			t.Fatalf("conflicting publication changed the active version: %s", active)
		}
		t.Logf("unchanged digest after reformatting: %s, after JS change: %s", first.ContentDigest, withChangedSource.ContentDigest)
	})
	t.Run("wrong token cannot publish or export", func(t *testing.T) {
		baseURL, _ := bins.startCore(t, testSchema(t, databaseURL))
		endpoint := versionsURL(baseURL)
		body := packageJSON(t, manifest, source)
		requireResponse(t, http.MethodPost, endpoint, "wrong-token", body, http.StatusUnauthorized)
		requireResponse(t, http.MethodGet, endpoint+"/active", token, nil, http.StatusNotFound)
		requireResponse(t, http.MethodPost, endpoint, token, body, http.StatusCreated)
		requireResponse(t, http.MethodGet, endpoint+"/active", "wrong-token", nil, http.StatusUnauthorized)
		t.Log("both routes returned HTTP 401 for an invalid token")
	})
	t.Run("manifest can be republished after JSON transport and export", func(t *testing.T) {
		baseURL, _ := bins.startCore(t, testSchema(t, databaseURL))
		largeManifest := strings.Replace(manifest, `"Greet the user by name — a simple example"`, `"`+strings.Repeat("<", 200_000)+`"`, 1)
		first := decode[receipt](t, bins.cliOutput(t, baseURL, writePackage(t, largeManifest, source), "publish", "."))
		destination := t.TempDir()
		bins.cliOutput(t, baseURL, destination, "pull", slug)
		republished := decode[receipt](t, bins.cliOutput(t, baseURL, destination, "publish", "."))
		if republished != first {
			t.Fatalf("republishing an exported manifest changed the version: %+v, %+v", first, republished)
		}
	})
	t.Run("publication preserves exact schema numbers", func(t *testing.T) {
		baseURL, _ := bins.startCore(t, testSchema(t, databaseURL))
		exact := strings.Replace(manifest, `{"type":"object"}`, `{"const":9007199254740992,"examples":[{"negative":-0.1,"large":1000000000000000000000}]}`, 1)
		published := decode[receipt](t, bins.cliOutput(t, baseURL, writePackage(t, exact, source), "publish", "."))
		inexact := strings.Replace(exact, "9007199254740992", "9007199254740993", 1)
		bins.requireCLIFailure(t, baseURL, writePackage(t, inexact, source), "changes value", "publish", ".")
		endpoint := versionsURL(baseURL)
		requireResponse(t, http.MethodPost, endpoint, token, packageJSON(t, inexact, source), http.StatusUnprocessableEntity)
		underflow := strings.Replace(exact, "-0.1", "-1e-400", 1)
		requireResponse(t, http.MethodPost, endpoint, token, packageJSON(t, underflow, source), http.StatusUnprocessableEntity)
		equivalent := strings.NewReplacer("9007199254740992", "9007199254740992.0",
			"-0.1", "-1E-1", "1000000000000000000000", "1e+21").Replace(exact)
		repeated := requireResponse(t, http.MethodPost, endpoint, token, packageJSON(t, equivalent, source), http.StatusOK)
		if decode[receipt](t, repeated) != published {
			t.Fatalf("equivalent number spelling changed the version: %s", repeated)
		}
		destination := t.TempDir()
		pulled := decode[receipt](t, bins.cliOutput(t, baseURL, destination, "pull", slug))
		type numericManifest struct {
			InputSchema struct {
				Const json.Number `json:"const"`
			} `json:"input_schema"`
		}
		exported := decode[numericManifest](t, readFile(t, destination, "wrapeo.json"))
		if pulled != published || exported.InputSchema.Const.String() != "9007199254740992" {
			t.Fatalf("expected original version and schema number, got %+v and %s", pulled, exported.InputSchema.Const)
		}
	})
	t.Run("older inexact version preserves its stored number", func(t *testing.T) {
		dsn := testSchema(t, databaseURL)
		baseURL, _ := bins.startCore(t, dsn)
		endpoint := versionsURL(baseURL)
		exact := strings.Replace(manifest, `{"type":"object"}`, `{"const":9007199254740992}`, 1)
		body := packageJSON(t, exact, source)
		published := decode[receipt](t, requireResponse(t, http.MethodPost, endpoint, token, body, http.StatusCreated))

		// Recreate what the pre-fix Core stored: the same digest and an exact JSONB value that rounds to it.
		db, err := pgx.Connect(t.Context(), dsn)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close(context.Background())
		if _, err := db.Exec(t.Context(), `UPDATE procedure_versions
			SET manifest = jsonb_set(manifest, '{input_schema,const}', '9007199254740993')
			WHERE id = $1`, published.VersionID); err != nil {
			t.Fatal(err)
		}

		active := requireResponse(t, http.MethodGet, endpoint+"/active", token, nil, http.StatusOK)
		if !bytes.Contains(active, []byte(`"const":9007199254740993`)) {
			t.Fatalf("export changed the stored legacy value: %s", active)
		}
		requireResponse(t, http.MethodPost, endpoint, token, body, http.StatusConflict)
		bins.requireCLIFailure(t, baseURL, t.TempDir(), "changes value", "pull", slug)
	})
	t.Run("pull rejects invalid exports before writing files", func(t *testing.T) {
		valid := map[string]any{
			"version_id":     "b4fa1cda-9e31-4a34-9e5a-18bc4eff03c8",
			"content_digest": "36aec99d199dd6dd3c38c3832aea1101280a4a08e8c7433a40ca9e3a73583a2e",
			"manifest":       json.RawMessage(manifest),
			"source":         source,
		}
		cases := []struct {
			name       string
			fields     map[string]any
			diagnostic string
		}{
			{"empty", nil, "invalid Core export"},
			{"invalid version ID", map[string]any{"version_id": "not-a-uuid"}, "version_id"},
			{"missing manifest", map[string]any{"manifest": nil}, "wrapeo.json"},
			{"missing source", map[string]any{"source": nil}, "main.mjs"},
			{"wrong slug", map[string]any{"manifest": json.RawMessage(strings.Replace(manifest, `"hello"`, `"other"`, 1))}, "slug"},
			{"missing digest", map[string]any{"content_digest": nil}, "content_digest"},
			{"wrong digest", map[string]any{"source": source + "\n"}, "content_digest"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				payload := map[string]any{}
				if tc.fields != nil {
					maps.Copy(payload, valid)
					maps.Copy(payload, tc.fields)
				}
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(w).Encode(payload)
				}))
				defer server.Close()
				dir := t.TempDir()
				bins.requireCLIFailure(t, server.URL, dir, tc.diagnostic, "pull", slug)
				entries, err := os.ReadDir(dir)
				if err != nil || len(entries) != 0 {
					t.Fatalf("pull left files after an invalid export: %v (read error: %v)", entries, err)
				}
			})
		}
	})
	t.Run("pull keeps large numeric manifests compact", func(t *testing.T) {
		baseURL, _ := bins.startCore(t, testSchema(t, databaseURL))
		// JSONB prints each of these values as more than 300 characters.
		numbers := "[" + strings.Repeat("1e-300,", 28_000) + "1e-300]"
		numericManifest := strings.Replace(manifest, `{"type":"object"}`, `{"const":`+numbers+"}", 1)
		published := decode[receipt](t, bins.cliOutput(t, baseURL, writePackage(t, numericManifest, source), "publish", "."))
		destination := t.TempDir()
		pulled := decode[receipt](t, bins.cliOutput(t, baseURL, destination, "pull", slug))
		exported := decode[map[string]json.RawMessage](t, readFile(t, destination, "wrapeo.json"))
		inputSchema := decode[map[string]json.RawMessage](t, exported["input_schema"])
		if pulled != published || string(inputSchema["const"]) != numbers {
			t.Fatal("pull did not preserve the version and canonical numeric schema")
		}
		repeated := decode[receipt](t, bins.cliOutput(t, baseURL, destination, "publish", "."))
		if repeated != published {
			t.Fatalf("republishing the exported package returned %+v, want %+v", repeated, published)
		}
	})
	t.Run("publication rejects invalid manifests and schemas", func(t *testing.T) {
		baseURL, _ := bins.startCore(t, testSchema(t, databaseURL))
		cases := map[string]string{
			"runtime":         strings.Replace(manifest, `"node26-esm"`, `"node22-esm"`, 1),
			"slug":            strings.Replace(manifest, `"hello"`, `"other"`, 1),
			"input schema":    strings.Replace(manifest, `{"type":"object"}`, `{"type":"not-a-type"}`, 1),
			"output schema":   strings.Replace(manifest, `{"type":"string"}`, `{"minLength":-1}`, 1),
			"external schema": strings.Replace(manifest, `{"type":"object"}`, `{"$ref":"https://example.invalid/input"}`, 1),
		}
		for name, input := range cases {
			t.Run(name, func(t *testing.T) {
				requireResponse(t, http.MethodPost, versionsURL(baseURL), token, packageJSON(t, input, source), http.StatusUnprocessableEntity)
			})
		}
		validLocalRef := strings.Replace(manifest, `{"type":"object"}`, `{"$defs":{"input":{"type":"object"}},"$ref":"#/$defs/input"}`, 1)
		requireResponse(t, http.MethodPost, versionsURL(baseURL), token, packageJSON(t, validLocalRef, source), http.StatusCreated)
	})
}

func build(t *testing.T) binaries {
	t.Helper()
	dir := t.TempDir()
	bins := binaries{core: filepath.Join(dir, "wrapeo-core"), cli: filepath.Join(dir, "wrapeo")}
	for _, target := range []struct{ binary, source string }{
		{bins.core, "./packages/core"},
		{bins.cli, "./packages/cli"},
	} {
		cmd := exec.Command("go", "build", "-o", target.binary, target.source)
		cmd.Dir = ".."
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build %s: %v\n%s", target.source, err, output)
		}
	}
	return bins
}

func testSchema(t *testing.T, databaseURL string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	schema := pgx.Identifier{"wrapeo_test_" + rand.Text()}.Sanitize()
	_, err = db.Exec(ctx, "CREATE SCHEMA "+schema)
	if err != nil {
		_ = db.Close(ctx)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		defer db.Close(ctx)
		if _, err := db.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	dsn, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	params := dsn.Query()
	params.Set("search_path", schema)
	dsn.RawQuery = params.Encode()
	return dsn.String()
}

func (bins binaries) startCore(t *testing.T, dsn string, settings ...string) (string, func()) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	_ = listener.Close()
	logPath := filepath.Join(t.TempDir(), "core.log")
	logFile, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bins.core)
	cmd.Env = append(os.Environ(), "WRAPEO_LEGACY_EXECUTION=1", "WRAPEO_DATABASE_URL="+dsn, "WRAPEO_LISTEN_ADDR="+addr, "WRAPEO_TOKEN="+token, "WRAPEO_SEARCH_MODE=lexical")
	cmd.Env = append(cmd.Env, settings...)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	err = cmd.Start()
	_ = logFile.Close()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	stop := sync.OnceFunc(func() {
		_ = cmd.Process.Signal(os.Interrupt)
		select {
		case <-done:
		case <-time.After(6 * time.Second):
			_ = cmd.Process.Kill()
			<-done
			t.Error("Core did not shut down")
		}
	})
	t.Cleanup(stop)
	baseURL := "http://" + addr
	client := &http.Client{Timeout: 250 * time.Millisecond}
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		response, err := client.Get(baseURL + "/v1/procedures/ready/versions/active")
		if err == nil {
			_, _ = io.Copy(io.Discard, response.Body)
			_ = response.Body.Close()
			return baseURL, stop
		}
		time.Sleep(25 * time.Millisecond)
	}
	log, _ := os.ReadFile(logPath)
	t.Fatalf("Core did not start: %s", log)
	return "", nil
}

func (bins binaries) cliOutput(t *testing.T, baseURL, dir string, args ...string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bins.cli, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "WRAPEO_LEGACY_EXECUTION=1", "WRAPEO_URL="+baseURL, "WRAPEO_TOKEN="+token)
	output, err := cmd.Output()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			t.Fatalf("%v: %v\n%s", args, err, exit.Stderr)
		}
		t.Fatalf("%v: %v", args, err)
	}
	return output
}

func (bins binaries) requireCLIFailure(t *testing.T, baseURL, dir, diagnostic string, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bins.cli, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "WRAPEO_LEGACY_EXECUTION=1", "WRAPEO_URL="+baseURL, "WRAPEO_TOKEN="+token)
	output, err := cmd.Output()
	var stderr []byte
	if exit, ok := err.(*exec.ExitError); ok {
		stderr = exit.Stderr
	}
	if len(output) != 0 || !strings.Contains(string(stderr), diagnostic) {
		t.Fatalf("%v: expected failure with %q on stderr and empty stdout, got err=%v stdout=%q stderr=%q", args, diagnostic, err, output, stderr)
	}
}

func writePackage(t *testing.T, manifest, source string) string {
	t.Helper()
	dir := t.TempDir()
	for filename, data := range map[string]string{"wrapeo.json": manifest, "main.mjs": source} {
		if err := os.WriteFile(filepath.Join(dir, filename), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func readFile(t *testing.T, dir, filename string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, filename))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func decode[T any](t *testing.T, data []byte) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatalf("decode %q: %v", data, err)
	}
	return value
}

func versionsURL(baseURL string) string {
	return baseURL + "/v1/procedures/" + slug + "/versions"
}

func packageJSON(t *testing.T, manifest, source string) []byte {
	t.Helper()
	data, err := json.Marshal(source)
	if err != nil {
		t.Fatal(err)
	}
	return []byte(fmt.Sprintf(`{"manifest":%s,"source":%s}`, manifest, data))
}

func requireResponse(t *testing.T, method, endpoint, bearer string, body []byte, wantStatus int) []byte {
	t.Helper()
	status, data, err := request(t.Context(), method, endpoint, bearer, body)
	if err != nil {
		t.Fatal(err)
	}
	if status != wantStatus {
		t.Fatalf("%s %s returned HTTP %d, want %d: %s", method, endpoint, status, wantStatus, data)
	}
	return data
}

func request(ctx context.Context, method, endpoint, bearer string, body []byte) (int, []byte, error) {
	client := &http.Client{Timeout: 5 * time.Second}
	request, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	request.Header.Set("Authorization", "Bearer "+bearer)
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	return response.StatusCode, data, err
}
