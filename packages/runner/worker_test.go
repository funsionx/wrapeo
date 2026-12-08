package main

import (
	"context"
	"encoding/json"
	"io"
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
		if r.URL.Path == "/internal/runner/"+test.RunID+"/start" {
			writeTestStart(w, time.Now().Add(time.Second), time.Now().Add(leaseDuration), time.Now())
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
			writeTestStart(w, time.Now().Add(time.Second), time.Now().Add(leaseDuration), time.Now())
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

func writeTestStart(w http.ResponseWriter, deadline, lease, sample time.Time) {
	w.Header().Set(runlog.StartDeadlineHeader, deadline.Format(time.RFC3339Nano))
	w.Header().Set(runlog.StartLeaseHeader, lease.Format(time.RFC3339Nano))
	w.Header().Set(runlog.StartSampleHeader, sample.Format(time.RFC3339Nano))
}

func TestWorkerRetriesAStartWithLostConfirmation(t *testing.T) {
	test := testJob(t)
	const skew = time.Hour
	deadline := time.Now().Add(skew + 10*time.Second)
	lease := time.Now().Add(skew + leaseDuration)
	starts := 0
	client := testCoreClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/internal/runner/"+test.RunID+"/start" {
			var request attemptRequest
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.AttemptID != test.AttemptID {
				t.Errorf("invalid start: %v (%v)", request, err)
			}
			starts++
			writeTestStart(w, deadline, lease, time.Now().Add(skew))
		}
		w.WriteHeader(http.StatusNoContent)
	})
	transport := client.client.Transport
	client.client.Transport = testTransport(func(req *http.Request) (*http.Response, error) {
		response, err := transport.RoundTrip(req)
		if starts == 1 && req.URL.Path == "/internal/runner/"+test.RunID+"/start" {
			_ = response.Body.Close()
			return nil, io.ErrUnexpectedEOF
		}
		return response, err
	})
	launches := 0
	service := worker{core: client, heartbeatInterval: time.Hour,
		sandbox: testSandbox(func(ctx context.Context, got job, _ broker) runlog.Result {
			launches++
			if got.AttemptID != test.AttemptID || starts != 2 {
				t.Errorf("execution began without confirmation of the original attempt")
			}
			acknowledged, ok := ctx.Deadline()
			want := deadline.Add(-skew)
			if !ok || acknowledged.After(want) || want.Sub(acknowledged) > time.Second {
				t.Errorf("local deadline = %s, want close to %s", acknowledged, want)
			}
			return runlog.Result{Status: runlog.Succeeded, Output: got.Input}
		})}
	service.process(t.Context(), test)
	if starts != 2 || launches != 1 {
		t.Fatalf("start requests = %d, sandbox launches = %d", starts, launches)
	}
}

func TestWorkerDoesNotLaunchWithoutLiveStartConfirmation(t *testing.T) {
	for _, name := range []string{"forbidden", "missing deadline", "expired lease"} {
		t.Run(name, func(t *testing.T) {
			test := testJob(t)
			starts := 0
			client := testCoreClient(t, func(w http.ResponseWriter, r *http.Request) {
				starts++
				if r.URL.Path != "/internal/runner/"+test.RunID+"/start" {
					t.Errorf("unexpected request %s", r.URL.Path)
				}
				switch name {
				case "forbidden":
					w.WriteHeader(http.StatusForbidden)
					return
				case "expired lease":
					now := time.Now()
					writeTestStart(w, now.Add(time.Second), now.Add(time.Millisecond), now)
					time.Sleep(10 * time.Millisecond)
				}
				w.WriteHeader(http.StatusNoContent)
			})
			service := worker{core: client, heartbeatInterval: time.Hour,
				sandbox: testSandbox(func(context.Context, job, broker) runlog.Result {
					t.Fatal("sandbox launched without a valid start confirmation")
					return runlog.Result{}
				})}
			service.process(t.Context(), test)
			if starts != 1 {
				t.Errorf("start requests = %d, want 1", starts)
			}
		})
	}
}

func TestWorkerReportsTimeoutAfterDelayedStartConfirmation(t *testing.T) {
	test := testJob(t)
	var result *runlog.Result
	client := testCoreClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/internal/runner/" + test.RunID + "/start":
			now := time.Now()
			writeTestStart(w, now.Add(time.Millisecond), now.Add(leaseDuration), now)
			time.Sleep(10 * time.Millisecond)
		case "/internal/runner/" + test.RunID + "/finish":
			var request attemptRequest
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.AttemptID != test.AttemptID {
				t.Fatalf("invalid finish: %v (%v)", request, err)
			}
			result = request.Result
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	service := worker{core: client, heartbeatInterval: time.Hour,
		sandbox: testSandbox(func(context.Context, job, broker) runlog.Result {
			t.Fatal("sandbox launched after its confirmed deadline")
			return runlog.Result{}
		})}
	service.process(t.Context(), test)
	if result == nil || result.Status != runlog.Failed || result.Error == nil || result.Error.Code != "timeout" {
		t.Fatalf("expected a recorded timeout, got %+v", result)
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
