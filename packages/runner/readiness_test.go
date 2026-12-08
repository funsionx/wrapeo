package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRunnerReadinessNeedsSandboxAndFreshCore(t *testing.T) {
	var state readinessState
	handler := state.handler(t.Context())
	request := func(path string) int {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w.Code
	}

	if request("/healthz") != http.StatusNoContent || request("/readyz") != http.StatusServiceUnavailable {
		t.Fatal("Runner liveness must be independent of readiness")
	}
	state.sandbox.Store(true)
	if request("/readyz") != http.StatusServiceUnavailable {
		t.Fatal("a ready sandbox reported ready without Core")
	}

	status := http.StatusUnauthorized
	client := testCoreClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/internal/runner/readyz" ||
			r.Header.Get("Authorization") != "Bearer worker-token" {
			t.Errorf("unexpected Core probe: %s %s", r.Method, r.URL.Path)
		}
		w.WriteHeader(status)
	})
	probe := func(want error) {
		t.Helper()
		err := state.refresh(t.Context(), client)
		if !errors.Is(err, want) {
			t.Errorf("probe error = %v, want %v", err, want)
		}
	}
	probe(coreStatusError(http.StatusUnauthorized))
	if request("/readyz") != http.StatusServiceUnavailable {
		t.Fatal("an unauthenticated probe reported ready")
	}

	status = http.StatusNoContent
	probe(nil)
	lastSuccess := state.core.Load().lastSuccess
	if !state.isReady(lastSuccess.Add(time.Second)) || state.isReady(lastSuccess.Add(coreReadinessTTL)) {
		t.Fatal("successful probe was not subject to freshness")
	}
	state.sandbox.Store(false)
	if request("/readyz") != http.StatusServiceUnavailable {
		t.Fatal("a successful Core probe masked an unhealthy sandbox")
	}
	state.sandbox.Store(true)
	if request("/readyz") != http.StatusNoContent {
		t.Fatal("authenticating with a ready sandbox did not restore readiness")
	}
	transport := client.client.Transport
	client.client.Transport = testTransport(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("connection lost")
	})
	if err := state.refresh(t.Context(), client); err == nil {
		t.Fatal("probe succeeded after losing Core")
	}
	if request("/readyz") != http.StatusServiceUnavailable || request("/healthz") != http.StatusNoContent {
		t.Fatal("link loss affected liveness or did not clear readiness")
	}
	client.client.Transport = transport
	probe(nil)
	if request("/readyz") != http.StatusNoContent {
		t.Fatal("recovering the Core connection did not restore readiness")
	}
}
