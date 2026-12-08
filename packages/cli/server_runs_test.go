package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"wrapeo/internal/runlog"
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

func TestRunRetriesQueueRefusalAfterRetryAfterWithSameSubmission(t *testing.T) {
	t.Setenv("WRAPEO_LEGACY_EXECUTION", "")
	var firstBody string
	var firstSent time.Time
	c, err := makeClient("http://127.0.0.1:8080", "test", "", false)
	if err != nil {
		t.Fatal(err)
	}
	c.http.Transport = runTestTransport(func(r *http.Request) (*http.Response, error) {
		recorder := httptest.NewRecorder()
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		if firstBody == "" {
			firstBody = string(body)
			firstSent = time.Now()
			recorder.Header().Set("Retry-After", "1")
			recorder.WriteHeader(http.StatusTooManyRequests)
			_ = json.NewEncoder(recorder).Encode(map[string]string{"error": runlog.QueueQuotaMessage})
			return recorder.Result(), nil
		}
		if string(body) != firstBody || time.Since(firstSent) < time.Second {
			t.Errorf("submission changed or retried before Retry-After")
		}
		var submission struct {
			RunID string `json:"run_id"`
		}
		if err := json.Unmarshal(body, &submission); err != nil {
			t.Fatal(err)
		}
		recorder.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(recorder).Encode(map[string]any{
			"run_id": submission.RunID, "version_id": "83c9e6d9-95f9-47fc-9b38-056de3f2578a",
			"executor_kind": "server", "input": map[string]any{}, "status": "succeeded", "output": true,
		})
		return recorder.Result(), nil
	})
	run, err := executeRun(t.Context(), c, "example", "{}", "")
	if err != nil || run.Status != "succeeded" {
		t.Fatalf("run = %+v, %v", run, err)
	}
}

func TestRunAdmissionReceipts(t *testing.T) {
	for _, tc := range []struct {
		name      string
		first     string
		final     int
		inspect   bool
		wantTries int
	}{
		{"quota refusal beyond deadline", "", http.StatusTooManyRequests, false, 1},
		{"queue refusal beyond deadline", "", http.StatusServiceUnavailable, false, 1},
		{"proxy 503 with Retry-After", "proxy retry", http.StatusServiceUnavailable, true, 1},
		{"transport loss then quota refusal", "connection lost", http.StatusTooManyRequests, true, 2},
		{"gateway failure then queue refusal", "unconfirmed 503", http.StatusServiceUnavailable, true, 2},
		{"invalid acknowledgement then refusal", "invalid 202", http.StatusTooManyRequests, true, 2},
		{"transport loss then permanent error", "connection lost", http.StatusUnprocessableEntity, true, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("WRAPEO_LEGACY_EXECUTION", "")
			c, err := makeClient("http://127.0.0.1:8080", "test", "", false)
			if err != nil {
				t.Fatal(err)
			}
			var id string
			attempts := 0
			c.http.Transport = runTestTransport(func(r *http.Request) (*http.Response, error) {
				attempts++
				var submission struct {
					RunID string `json:"run_id"`
				}
				if err := json.NewDecoder(r.Body).Decode(&submission); err != nil || submission.RunID == "" {
					t.Fatalf("invalid submission = %+v (%v)", submission, err)
				}
				recorder := httptest.NewRecorder()
				if attempts == 1 {
					id = submission.RunID
					switch tc.first {
					case "connection lost":
						return nil, errors.New("connection lost")
					case "unconfirmed 503":
						recorder.WriteHeader(http.StatusServiceUnavailable)
						return recorder.Result(), nil
					case "proxy retry":
						recorder.Header().Set("Retry-After", "120")
						recorder.WriteHeader(http.StatusServiceUnavailable)
						_, _ = io.WriteString(recorder, "The upstream response was unavailable")
						return recorder.Result(), nil
					case "invalid 202":
						recorder.WriteHeader(http.StatusAccepted)
						return recorder.Result(), nil
					}
				}
				if id != submission.RunID {
					t.Errorf("run ID changed to %s", submission.RunID)
				}
				recorder.Header().Set("Retry-After", "120")
				recorder.WriteHeader(tc.final)
				switch tc.final {
				case http.StatusTooManyRequests:
					_ = json.NewEncoder(recorder).Encode(map[string]string{"error": runlog.QueueQuotaMessage})
				case http.StatusServiceUnavailable:
					_ = json.NewEncoder(recorder).Encode(map[string]string{"error": runlog.QueueFullMessage})
				}
				return recorder.Result(), nil
			})
			_, err = executeRun(t.Context(), c, "example", "{}", "")
			var receipt *runReceiptError
			if !errors.As(err, &receipt) || receipt.runID != id || receipt.unconfirmed != tc.inspect ||
				!strings.Contains(err.Error(), id) || attempts != tc.wantTries {
				t.Fatalf("submission tried %d times, error = %v", attempts, err)
			}
			hint := recoveryStep(err, "run", "example")
			if tc.inspect && !strings.Contains(hint, "wrapeo inspect "+id) {
				t.Fatalf("missing inspect hint: %q", hint)
			}
			if !tc.inspect && (hint != "" || !strings.Contains(err.Error(), "did not admit")) {
				t.Fatalf("expected explicit admission refusal with no hint: %v (%s)", err, hint)
			}
		})
	}
}

func TestRunRetainsReceiptAfterAcceptedSubmission(t *testing.T) {
	t.Setenv("WRAPEO_LEGACY_EXECUTION", "")
	c, err := makeClient("http://127.0.0.1:8080", "test", "", false)
	if err != nil {
		t.Fatal(err)
	}
	var id string
	c.http.Transport = runTestTransport(func(r *http.Request) (*http.Response, error) {
		recorder := httptest.NewRecorder()
		if r.Method == http.MethodPost {
			var submission struct {
				RunID string `json:"run_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&submission); err != nil {
				t.Fatal(err)
			}
			id = submission.RunID
			recorder.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(recorder).Encode(map[string]any{
				"run_id": id, "version_id": "83c9e6d9-95f9-47fc-9b38-056de3f2578a",
				"executor_kind": "server", "input": map[string]any{}, "status": "queued",
			})
		} else {
			recorder.WriteHeader(http.StatusForbidden)
		}
		return recorder.Result(), nil
	})
	_, err = executeRun(t.Context(), c, "example", "{}", "")
	var receipt *runReceiptError
	if !errors.As(err, &receipt) || id == "" || receipt.runID != id || !receipt.unconfirmed {
		t.Fatalf("status failure after accepted submission returned %v", err)
	}
}
