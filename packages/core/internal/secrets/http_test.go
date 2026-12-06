package secrets

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"wrapeo/internal/procedure"
)

func TestProjectionNeverReturnsDirectCredentialReflection(t *testing.T) {
	for _, body := range []string{
		`{"count":"token-canary"}`,
		`{"count":{"nested":["token-\u0063anary"]}}`,
		`{"count":{"token-canary":3}}`,
	} {
		if _, err := project(json.RawMessage(body), []string{"count"}, []byte("token-canary")); err == nil {
			t.Fatalf("reflected credential: %s", body)
		}
	}
	got, err := project(json.RawMessage(`{"count":3,"private":"token-canary"}`), []string{"count"}, []byte("token-canary"))
	if err != nil || string(got) != `{"count":3}` {
		t.Fatalf("projection = %s (%v)", got, err)
	}
}

func TestApprovedRequestUsesBoundHeaderAndProjectsProviderResponse(t *testing.T) {
	b := NewHTTP(nil)
	const canary = "credential-token-canary"
	b.client.Transport = testTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != "https://billing.example.com/api/count?month=2026-11" ||
			req.Header.Get("Authorization") != "Bearer "+canary || req.Method != http.MethodGet {
			t.Error("provider received the wrong request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"count":3,"private":"credential-token-canary"}`)),
			Header: make(http.Header), Request: req}, nil
	})
	operation := procedure.Operation{URL: "https://billing.example.com/api/count", Query: []string{"month"}, Fields: []string{"count"}}
	response, err := b.Perform(context.Background(), operation, map[string]any{"month": "2026-11"}, []byte(canary))
	if err != nil || string(response.Body) != `{"count":3}` {
		t.Fatalf("expected projected provider response, error=%v", err)
	}
}

type testTransport func(*http.Request) (*http.Response, error)

func (f testTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }
