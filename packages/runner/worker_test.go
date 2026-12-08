package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"wrapeo/internal/procedure"
	"wrapeo/internal/runlog"
)

type testSandbox func(context.Context, job, broker) runlog.Result

func (run testSandbox) execute(ctx context.Context, job job, request broker) runlog.Result {
	return run(ctx, job, request)
}

func testJob(t *testing.T) job {
	t.Helper()
	pkg := procedure.Package{
		Manifest: json.RawMessage(`{"slug":"echo","description":"Echo","format_version":1,"runtime":"node26-esm","input_schema":true,"output_schema":true}`),
		Source:   "export function run(input) { return input }",
	}
	_, digest, err := pkg.Validate()
	if err != nil {
		t.Fatal(err)
	}
	return job{
		RunID: "346532f9-ce3a-419b-ad3b-d0e40ddd1bc0", VersionID: "f14281b7-41bf-4cce-bb7e-af020a96a752",
		AttemptID: "18a7475c-dcb9-4c79-9bf9-de2da7026687", ContentDigest: digest,
		Manifest: pkg.Manifest, Source: pkg.Source, Input: json.RawMessage(`"test"`),
		TimeoutMS: 1000, LeaseExpiresAt: time.Now().Add(time.Second),
	}
}

func TestWorkerRetriesSameFinish(t *testing.T) {
	test := testJob(t)
	var mu sync.Mutex
	var paths []string
	var resultJSON string
	client := testCoreClient(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer worker-token" {
			t.Error("missing worker token")
		}
		paths = append(paths, r.URL.Path)
		if r.URL.Path == "/internal/runner/claim" {
			_ = json.NewEncoder(w).Encode(test)
			return
		}
		var payload attemptRequest
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.AttemptID != test.AttemptID {
			t.Errorf("bad attempt request: %+v (%v)", payload, err)
		}
		if r.URL.Path == "/internal/runner/"+test.RunID+"/finish" {
			if payload.Result == nil || payload.Result.Status != runlog.Succeeded || string(payload.Result.Output) != `"test"` {
				t.Errorf("bad result: %+v", payload.Result)
			}
			encoded, _ := json.Marshal(payload)
			if resultJSON == "" {
				resultJSON = string(encoded)
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			if string(encoded) != resultJSON {
				t.Error("a retry sent different results")
			}
		}
		w.WriteHeader(http.StatusNoContent)
	})
	service := worker{core: client, heartbeatInterval: time.Hour,
		sandbox: testSandbox(func(_ context.Context, got job, _ broker) runlog.Result {
			return runlog.Result{Status: runlog.Succeeded, Output: got.Input}
		})}
	got, err := client.claim(t.Context())
	if err != nil || got == nil {
		t.Fatalf("claim = %v, %v", got, err)
	}
	service.process(t.Context(), *got)
	mu.Lock()
	defer mu.Unlock()
	prefix := "/internal/runner/" + test.RunID
	want := []string{"/internal/runner/claim", prefix + "/start", prefix + "/finish", prefix + "/finish"}
	if !slices.Equal(paths, want) {
		t.Fatalf("paths = %v, want %v", paths, want)
	}
}

func TestWorkerCancelsExecutionOnLeaseLoss(t *testing.T) {
	test := testJob(t)
	var mu sync.Mutex
	var finish bool
	client := testCoreClient(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/internal/runner/" + test.RunID + "/heartbeat":
			w.WriteHeader(http.StatusConflict)
		case "/internal/runner/" + test.RunID + "/finish":
			finish = true
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	})
	canceled := false
	service := worker{core: client, heartbeatInterval: 5 * time.Millisecond,
		sandbox: testSandbox(func(ctx context.Context, _ job, _ broker) runlog.Result {
			<-ctx.Done()
			canceled = ctx.Err() == context.Canceled
			return failed("canceled", "execution canceled")
		})}
	service.process(t.Context(), test)
	if !canceled {
		t.Error("execution did not stop when the heartbeat was refused")
	}
	mu.Lock()
	defer mu.Unlock()
	if finish {
		t.Error("worker tried to finish after losing its lease")
	}
}

func TestWorkerRejectsTamperedPackage(t *testing.T) {
	test := testJob(t)
	test.Source = "export function run() { return 7 }"
	if result := validateJob(test); result == nil || result.Error == nil || result.Error.Code != "invalid_package" {
		t.Fatalf("validation result = %+v", result)
	}
}

type testTransport func(*http.Request) (*http.Response, error)

func (transport testTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}

func testCoreClient(t *testing.T, handler http.HandlerFunc) *coreClient {
	t.Helper()
	client, err := newCoreClient("https://core.internal", "worker-token")
	if err != nil {
		t.Fatal(err)
	}
	client.client.Transport = testTransport(func(req *http.Request) (*http.Response, error) {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, req)
		return recorder.Result(), nil
	})
	return client
}

func TestCoreBrokerReturnsReplyForExactAttempt(t *testing.T) {
	test := testJob(t)
	core := testCoreClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/runner/"+test.RunID+"/request" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		var payload struct {
			AttemptID string `json:"attempt_id"`
			outboundRequest
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if payload.AttemptID != test.AttemptID || payload.Method != "GET" || payload.Redirect != "error" {
			t.Errorf("incorrect request body: %+v", payload)
		}
		_, _ = w.Write([]byte(`{"status":404,"body":null}`))
	})
	response, err := core.request(t.Context(), test,
		outboundRequest{URL: "https://example.com/weather", Method: "GET", Redirect: "error"})
	if err != nil || response.Status != 404 || string(response.Body) != "null" {
		t.Fatalf("broker reply = %+v, %v", response, err)
	}
}
