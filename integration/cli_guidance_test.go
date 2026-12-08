package integration_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestCLIUnauthorized(t *testing.T) {
	bins := build(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": r.Header.Get("Authorization") + " reflected-secret"})
	}))
	defer server.Close()
	core := server.URL + "/private-path"
	for _, args := range [][]string{{"find", "hello"}, {"auth", "login", "--url", core}} {
		output, stderr, err := callGuidanceCLI(t, bins, core, args...)
		if err == nil || len(output) != 0 || !strings.Contains(stderr, "HTTP 401") ||
			!strings.Contains(stderr, server.URL) || !strings.Contains(stderr, "unset it and use the hidden prompt in wrapeo auth login") ||
			strings.Count(stderr, "Hint:") != 1 {
			t.Fatalf("%v: expected credential recovery advice, got stdout %q, stderr %q, error %v", args[0], output, stderr, err)
		}
		for _, secret := range []string{token, "reflected-secret", "/private-path", "Bearer"} {
			if strings.Contains(stderr, secret) {
				t.Fatalf("unauthorized diagnostic contained sensitive text %q", secret)
			}
		}
	}
}

func TestCLIHelp(t *testing.T) {
	bins := build(t)
	t.Setenv("WRAPEO_TOKEN", "")
	t.Setenv("WRAPEO_URL", "invalid URL")
	for _, name := range []string{"publish", "find", "pull", "run", "activate", "inspect", "runs"} {
		t.Run(name, func(t *testing.T) {
			for _, args := range [][]string{{name, "--help"}, {"help", name}} {
				cmd := exec.CommandContext(t.Context(), bins.cli, args...)
				var stderr bytes.Buffer
				cmd.Stderr = &stderr
				output, err := cmd.Output()
				if err != nil || stderr.Len() != 0 {
					t.Fatalf("%v returned %v and stderr %q", args, err, stderr.String())
				}
				help := string(output)
				if !strings.HasPrefix(help, "Usage: wrapeo "+name+" ") ||
					!strings.Contains(help, "Example:") || !strings.Contains(help, "JSON") {
					t.Fatalf("%v did not show usage, example, and JSON output: %q", args, help)
				}
				if name == "run" {
					for _, wording := range []string{"to Core", "by Runner", "WRAPEO_LEGACY_EXECUTION=1", "local Node.js 26"} {
						if !strings.Contains(help, wording) {
							t.Fatalf("%v did not explain server execution and local opt-in: %q", args, help)
						}
					}
				}
			}
		})
	}
}

func TestCLISuccessHints(t *testing.T) {
	databaseURL := os.Getenv("WRAPEO_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set WRAPEO_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	bins := build(t)
	core, _ := bins.startCore(t, testSchema(t, databaseURL))
	const slug = "guided-execution"
	packageDir := writePackage(t, runManifest(slug, "true", "true", "[]"), `export async function run(input) { return input; }`)

	call := func(wantHint string, args ...string) []byte {
		t.Helper()
		output, stderr, err := callGuidanceCLI(t, bins, core, args...)
		if err != nil || stderr != wantHint {
			t.Fatalf("%v returned %v and stderr %q, want %q", args, err, stderr, wantHint)
		}
		return output
	}
	first := decode[receipt](t, call("", "publish", packageDir))
	const publishHint = "Hint: Find the procedure with wrapeo find guided-execution.\n"
	for _, args := range [][]string{{"publish", packageDir, "--hint"}, {"--hint", "publish", packageDir}} {
		if again := decode[receipt](t, call(publishHint, args...)); again != first {
			t.Fatalf("opt-in hint changed JSON receipt: got %+v, want %+v", again, first)
		}
	}
	if again := decode[receipt](t, call("", "publish", packageDir)); again != first {
		t.Fatalf("plain publication after a hint changed its receipt: %+v", again)
	}
	if output := bytes.TrimSpace(call("", "find", "nonexistent-chicory-article", "--json")); string(output) != "[]" {
		t.Fatalf("empty search returned %s, want []", output)
	}
	if hits := decode[[]searchResult](t, call("Hint: Try a broader query or the exact procedure slug.\n",
		"find", "nonexistent-chicory-article", "--json", "--hint")); len(hits) != 0 {
		t.Fatalf("expected no matches, got %+v", hits)
	}
	t.Run("short help spelling remains a literal search query", func(t *testing.T) {
		output, stderr, err := callGuidanceCLI(t, bins, core, "find", "-h")
		if err != nil || stderr != "" || !strings.HasPrefix(string(output), "[") {
			t.Fatalf("literal query returned stdout %q, stderr %q, and err %v", output, stderr, err)
		}
	})
	t.Run("candidate advice uses its version ID", func(t *testing.T) {
		candidateDir := writePackage(t, runManifest(slug, "true", "true", "[]"), `export async function run() { return null; }`)
		output, stderr, err := callGuidanceCLI(t, bins, core, "publish", candidateDir, "--parent", first.VersionID, "--hint")
		candidate := decode[receipt](t, output)
		want := "Hint: Try the candidate with wrapeo run guided-execution --input INPUT.json --version " + candidate.VersionID + ".\n"
		if err != nil || candidate.VersionID == first.VersionID || stderr != want {
			t.Fatalf("candidate publication returned %+v, stderr %q, and err %v", candidate, stderr, err)
		}
	})

	useNode26(t)
	input := runInputFile(t, "42")
	for range 2 {
		plain := decode[journalRun](t, call("", "run", slug, "--input", input))
		if plain.Status != "succeeded" || string(plain.Output) != "42" {
			t.Fatalf("unexpected run %+v", plain)
		}
	}
	output, stderr, err := callGuidanceCLI(t, bins, core, "run", slug, "--input", input, "--hint")
	hinted := decode[journalRun](t, output)
	if err != nil || hinted.Status != "succeeded" || string(hinted.Output) != "42" ||
		stderr != "Hint: Read the saved result with wrapeo inspect "+hinted.RunID+".\n" {
		t.Fatalf("hinted run returned %+v, %v and stderr %q", hinted, err, stderr)
	}
	call("Hint: Use the saved output to continue the workflow.\n", "inspect", hinted.RunID, "--hint")
}

func TestCLIFailureHints(t *testing.T) {
	databaseURL := os.Getenv("WRAPEO_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set WRAPEO_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	bins := build(t)
	core, _ := bins.startCore(t, testSchema(t, databaseURL))
	const slug = "guided-recovery"
	manifest := runManifest(slug, `{"type":"number"}`, "true", "[]")
	first := decode[receipt](t, bins.cliOutput(t, core, writePackage(t, manifest,
		`export async function run(input) { return input; }`), "publish", "."))
	const stale = "9f16efd3-1346-4e49-97a2-fb79802f2080"
	for _, test := range []struct {
		name, status, advice string
		args                 []string
	}{
		{"stale activation", "409", "Check the current version_id with wrapeo find guided-recovery before retrying.",
			[]string{"activate", slug, first.VersionID, "--expect", stale, "--hint"}},
		{"invalid run input", "422", "Match the input file to input_schema for the selected version.",
			[]string{"run", slug, "--input", runInputFile(t, `"not a number"`)}},
		{"missing package", "404", "Find the correct slug with wrapeo find QUERY.", []string{"pull", "missing-package"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			output, stderr, err := callGuidanceCLI(t, bins, core, test.args...)
			if err == nil || len(output) != 0 || !strings.Contains(stderr, "HTTP "+test.status) ||
				strings.Count(stderr, "Hint:") != 1 || !strings.HasSuffix(stderr, "\nHint: "+test.advice+"\n") {
				t.Fatalf("%v returned stdout %q, stderr %q, and err %v", test.args, output, stderr, err)
			}
		})
	}
}

func callGuidanceCLI(t *testing.T, bins binaries, core string, args ...string) ([]byte, string, error) {
	t.Helper()
	cmd := stage3CLI(t, bins, core, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	return output, stderr.String(), err
}
