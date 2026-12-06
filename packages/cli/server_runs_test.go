package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRunUsesCoreWithoutDownloadingPackage(t *testing.T) {
	t.Setenv("WRAPEO_LEGACY_EXECUTION", "")
	const version = "83c9e6d9-95f9-47fc-9b38-056de3f2578a"
	var id string
	handler := http.NewServeMux()
	handler.HandleFunc("POST /v1/procedures/example/runs", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ID      string          `json:"run_id"`
			Version string          `json:"version_id"`
			Input   json.RawMessage `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Version != version || string(body.Input) != "{}" || body.ID == "" {
			t.Errorf("wrong submission: %+v (%v)", body, err)
		}
		id = body.ID
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]any{"run_id": id, "version_id": version, "executor_kind": "server", "input": map[string]any{}, "status": "queued"})
	})
	handler.HandleFunc("GET /v1/runs/{id}", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"run_id": r.PathValue("id"), "version_id": version, "executor_kind": "server", "input": map[string]any{}, "status": "succeeded", "output": true})
	})
	c, err := makeClient("http://127.0.0.1:8080", "test", "", false)
	if err != nil {
		t.Fatal(err)
	}
	c.http.Transport = runTestTransport(func(r *http.Request) (*http.Response, error) {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, r)
		return recorder.Result(), nil
	})
	run, err := executeRun(context.Background(), c, "example", "{}", version)
	if err != nil || run.Status != "succeeded" || string(run.Output) != "true" {
		t.Fatalf("run = %+v, %v", run, err)
	}
}

type runTestTransport func(*http.Request) (*http.Response, error)

func (f runTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
