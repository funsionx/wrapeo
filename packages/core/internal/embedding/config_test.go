package embedding_test

import (
	"testing"

	"wrapeo/packages/core/internal/embedding"
)

func TestProfileIdentity(t *testing.T) {
	env := map[string]string{
		"WRAPEO_SEARCH_MODE":          "hybrid",
		"WRAPEO_EMBEDDING_BASE_URL":   "https://OPENROUTER.AI:443/api/v1/./",
		"WRAPEO_EMBEDDING_MODEL":      "org/model",
		"WRAPEO_EMBEDDING_REVISION":   "first",
		"WRAPEO_EMBEDDING_DIMENSIONS": "2",
		"WRAPEO_EMBEDDING_API_KEY":    "first-key",
		"WRAPEO_SEARCH_MIN_COSINE":    "0.4",
	}
	load := func() *embedding.Config {
		t.Helper()
		config, err := embedding.LoadConfig(func(key string) string { return env[key] })
		if err != nil {
			t.Fatal(err)
		}
		return config
	}
	first := load()
	if first.BaseURL != "https://openrouter.ai/api/v1" {
		t.Fatalf("unexpected normalized URL %q", first.BaseURL)
	}
	env["WRAPEO_EMBEDDING_BASE_URL"] = first.BaseURL
	env["WRAPEO_EMBEDDING_API_KEY"] = "second-key"
	env["WRAPEO_SEARCH_MIN_COSINE"] = "0.9"
	if load().ProfileID() != first.ProfileID() {
		t.Fatal("URL spelling, key or threshold changed the profile")
	}
	env["WRAPEO_EMBEDDING_API_KEY"] = ""
	if load().ProfileID() != first.ProfileID() {
		t.Fatal("omitting authentication changed the profile")
	}
	env["WRAPEO_EMBEDDING_QUERY_PREFIX"] = "query:"
	if load().ProfileID() == first.ProfileID() {
		t.Fatal("a changed prefix must select a different profile")
	}
	env["WRAPEO_EMBEDDING_QUERY_TIMEOUT"] = "35s"
	if _, err := embedding.LoadConfig(func(key string) string { return env[key] }); err == nil {
		t.Fatal("provider time budget must leave time for lexical fallback")
	}
}

func TestDisabledAndKeyedProviderConfiguration(t *testing.T) {
	env := map[string]string{"WRAPEO_EMBEDDING_BASE_URL": "invalid"}
	getenv := func(key string) string { return env[key] }
	if config, err := embedding.LoadConfig(getenv); config != nil || err != nil {
		t.Fatalf("default lexical mode read provider settings: %v", err)
	}
	env["WRAPEO_SEARCH_MODE"] = "hybrid"
	env["WRAPEO_EMBEDDING_BASE_URL"] = "http://example.org/v1"
	env["WRAPEO_EMBEDDING_API_KEY"] = "test-key"
	if _, err := embedding.LoadConfig(getenv); err == nil || err.Error() != "WRAPEO_EMBEDDING_API_KEY requires HTTPS for non-local endpoints" {
		t.Fatalf("public plaintext endpoint with key returned %v", err)
	}
}
