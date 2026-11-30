package embedding_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"wrapeo/packages/core/internal/embedding"
)

func TestEmbeddingContract(t *testing.T) {
	for _, key := range []string{"", "test-key"} {
		t.Run(fmt.Sprintf("Bearer=%t", key != ""), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				wantAuth := ""
				if key != "" {
					wantAuth = "Bearer " + key
				}
				if r.Method != http.MethodPost || r.URL.Path != "/api/v1/embeddings" || r.Header.Get("Authorization") != wantAuth {
					t.Errorf("unexpected method, URL or authorization")
				}
				var body map[string]string
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body) != 3 ||
					body["model"] != "org/model" || body["input"] != "query: réconciliation" || body["encoding_format"] != "float" {
					t.Errorf("unexpected request body: %v (%v)", body, err)
				}
				fmt.Fprint(w, `{"data":[{"embedding":[3,4]}]}`)
			}))
			defer server.Close()
			client := embedding.NewClient(embedding.Config{BaseURL: server.URL + "/api/v1", Model: "org/model", APIKey: key, Dimensions: 2})
			got, err := client.Embed(t.Context(), "query: réconciliation")
			if err != nil || len(got) != 2 || got[0] != 0.6 || got[1] != 0.8 {
				t.Fatalf("Embed returned %v, %v", got, err)
			}
		})
	}
}

func TestEmbeddingFailures(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		kind   string
	}{
		{http.StatusOK, `{"data":[{"embedding":[1]}]}`, "invalid_response"},
		{http.StatusOK, `{"data":[{"embedding":[null,1]}]}`, "invalid_response"},
		{http.StatusOK, `{"data":[{"embedding":[0,0]}]}`, "invalid_response"},
		{http.StatusOK, `{"data":[{"embedding":[1e100,1]}]}`, "invalid_response"},
		{http.StatusOK, `{"data":[{"embedding":[1,1]},{"embedding":[1,1]}]}`, "invalid_response"},
		{http.StatusUnauthorized, "secret response", "http_401"},
		{http.StatusTooManyRequests, "secret response", "http_429"},
		{http.StatusTemporaryRedirect, "secret response", "http_307"},
	} {
		t.Run(fmt.Sprintf("%d_%s", tc.status, tc.body), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/embeddings" {
					t.Error("client followed redirect")
				}
				w.Header().Set("Retry-After", "9")
				w.Header().Set("Location", "/redirected")
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			client := embedding.NewClient(embedding.Config{BaseURL: server.URL, Dimensions: 2})
			_, err := client.Embed(t.Context(), "secret input")
			var failure *embedding.Error
			if !errors.As(err, &failure) || err.Error() != tc.kind {
				t.Fatalf("Embed returned %v, want %s", err, tc.kind)
			}
			if tc.status == http.StatusTooManyRequests && failure.RetryAfter != 9*time.Second {
				t.Fatalf("Retry-After parsed as %s", failure.RetryAfter)
			}
		})
	}
}

func TestEmbeddingCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Consume the request before waiting for the client to disconnect.
		var body any
		_ = json.NewDecoder(r.Body).Decode(&body)
		<-r.Context().Done()
	}))
	defer server.Close()
	client := embedding.NewClient(embedding.Config{BaseURL: server.URL, Dimensions: 2})
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := client.Embed(ctx, "request"); err == nil || err.Error() != "timeout" {
		t.Fatalf("timeout returned %v", err)
	}
	cancelled, stop := context.WithCancel(t.Context())
	stop()
	if _, err := client.Embed(cancelled, "request"); err == nil || err.Error() != "canceled" {
		t.Fatalf("cancel returned %v", err)
	}
}
