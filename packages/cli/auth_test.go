package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/zalando/go-keyring"
)

func TestCredentialSources(t *testing.T) {
	keyring.MockInit()
	store := authStore{path: filepath.Join(t.TempDir(), "auth.json")}
	profile := authProfile{URL: "https://core.example.com/team", Source: "keychain", Key: "123"}
	if err := store.save(profile); err != nil {
		t.Fatal(err)
	}
	if err := keyring.Set(keyringService, profile.account(), "wea_keychain"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, envURL, envToken, url, token string
		fails                              bool
	}{
		{"saved", "", "", profile.URL, "wea_keychain", false},
		{"same explicit url", profile.URL + "/", "", profile.URL, "wea_keychain", false},
		{"different base path", "https://core.example.com/other", "", "", "", true},
		{"different host", "https://other.example.com/team", "", "", "", true},
		{"explicit pair", "http://legacy.internal", "legacy", "http://legacy.internal", "legacy", false},
		{"unsafe agent env pair", "http://legacy.internal", "wea_env", "", "", true},
		{"agent env token without URL", "", "wea_env", "", "", true},
		{"env alone with keychain profile", "", "legacy", defaultCoreURL, "legacy", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn, err := store.credentials(tc.envURL, tc.envToken)
			if tc.fails {
				if err == nil {
					t.Fatal("credentials unexpectedly resolved")
				}
				return
			}
			if err != nil || conn.baseURL.String() != tc.url || conn.token != tc.token {
				t.Fatalf("incorrect credentials for %s: %v", tc.name, err)
			}
		})
	}
	envProfile := authProfile{URL: profile.URL, Source: sourceEnv, Fingerprint: credentialFingerprint(profile.URL, "wea_env")}
	if err := store.save(envProfile); err != nil {
		t.Fatal(err)
	}
	conn, err := store.credentials("", "wea_env")
	if err != nil || conn.baseURL.String() != profile.URL {
		t.Fatalf("saved env URL not used: %v", err)
	}
	if _, err := store.credentials("", ""); err == nil {
		t.Fatal("sandbox profile worked with missing environment secret")
	}
	if _, err := store.credentials("", "wea_another_token"); err == nil {
		t.Fatal("sandbox profile resolved a token that was never verified for this URL")
	}
	data, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "wea_env") {
		t.Fatal("sandbox profile exposed the bearer token")
	}
}

func TestLoginLifecycle(t *testing.T) {
	const secret = "wea_login_secret"
	var redirects atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/team/v1/auth/whoami":
			if r.Header.Get("Authorization") == "Bearer "+secret {
				fmt.Fprint(w, `{"kind":"agent","id":"123","name":"runner","scopes":["runs:write"],"expires_at":"2030-01-01T00:00:00Z"}`)
				return
			}
			http.Error(w, r.Header.Get("Authorization"), http.StatusUnauthorized)
		case "/redirect/v1/auth/whoami":
			http.Redirect(w, r, "/unexpected", http.StatusTemporaryRedirect)
		case "/bad-redirect/v1/auth/whoami":
			w.Header().Set("Location", "https://%zz/"+secret)
			w.WriteHeader(http.StatusTemporaryRedirect)
		case "/unexpected":
			redirects.Add(1)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	keyring.MockInit()
	store := authStore{path: filepath.Join(t.TempDir(), "auth.json")}
	baseURL := server.URL + "/team"
	login, err := store.login(t.Context(), baseURL+"/", "explicit-stdin-wins", true, strings.NewReader(secret+"\r\n"), nil)
	if err != nil || !login.LoggedIn || login.URL != baseURL || login.Kind != "agent" || login.Name != "runner" ||
		login.Source != sourceKeychain || len(login.Scopes) != 1 || login.ExpiresAt == nil {
		t.Fatalf("unexpected login status %+v: %v", login, err)
	}
	profile, err := store.load()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(store.path)
	if err != nil || strings.Contains(string(data), secret) {
		t.Fatalf("profile exposes the token or is unavailable: %v", err)
	}
	c, err := store.credentials("", "")
	if err != nil || c.token != secret {
		t.Fatalf("could not restore the validated token: %v", err)
	}
	if _, err := c.authStatus(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.login(t.Context(), baseURL, "rejected-bearer", false, nil, nil); err == nil ||
		strings.Contains(err.Error(), "rejected-bearer") {
		t.Fatalf("rejected login exposed the bearer or was accepted: %v", err)
	}
	if _, err := store.login(t.Context(), server.URL+"/redirect", secret, false, nil, nil); err == nil || redirects.Load() != 0 {
		t.Fatalf("redirect followed or accepted: %v", err)
	}
	if _, err := store.login(t.Context(), server.URL+"/bad-redirect", secret, false, nil, nil); err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("malformed redirect was accepted or exposed the credential: %v", err)
	}
	if current, err := store.load(); err != nil || current != profile {
		t.Fatalf("failed logins changed the saved profile: %v", err)
	}

	if err := store.logout(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := keyring.Get(keyringService, profile.account()); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatalf("logout retained the keychain credential: %v", err)
	}
	if _, err := store.credentials("", ""); !errors.Is(err, errNoCredential) {
		t.Fatalf("logout retained local login: %v", err)
	}

	keyring.MockInitWithError(errors.New(secret))
	if _, err := store.login(t.Context(), baseURL, secret, false, nil, nil); err != nil {
		t.Fatalf("sandbox credentials incorrectly require a keychain: %v", err)
	}
	if _, err := store.login(t.Context(), baseURL, "", false, nil, func() ([]byte, error) { return []byte(secret), nil }); err == nil ||
		!strings.Contains(err.Error(), "WRAPEO_TOKEN") || strings.Contains(err.Error(), secret) {
		t.Fatalf("keychain failure was not handled safely: %v", err)
	}
	current, err := store.load()
	if err != nil || current.Source != sourceEnv || current.URL != baseURL || current.Key != "" {
		t.Fatalf("keychain failure changed the environment profile: %v", err)
	}
	keyring.MockInit()
}

func TestLoginRejectsUnsafeInputBeforeRequest(t *testing.T) {
	store := authStore{path: filepath.Join(t.TempDir(), "auth.json")}
	for _, url := range []string{
		"http://core.example.com",
		"https://username:secret@core.example.com",
		"https://core.example.com?key=secret",
		"https://core.example.com/team/../other",
		"https://core.example.com/team%2Fother",
	} {
		_, err := store.login(t.Context(), url, "", false, nil, func() ([]byte, error) {
			t.Fatal("prompted for credentials before validating URL")
			return nil, nil
		})
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("unsafe URL accepted or a secret leaked: %v", err)
		}
	}
	for _, input := range []string{strings.Repeat("x", maxTokenBytes+1), "first\nsecond\n"} {
		_, err := store.login(t.Context(), defaultCoreURL, "", true, strings.NewReader(input), nil)
		if err == nil || err.Error() != "enter one valid bearer token" {
			t.Fatalf("unsafe stdin input accepted: %v", err)
		}
	}
}

func TestAuthRecoversCorruptProfile(t *testing.T) {
	const secret = "wea_recovery_token"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/auth/whoami" || r.Header.Get("Authorization") != "Bearer "+secret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"kind":"agent","id":"123","name":"runner","scopes":["runs:write"],"expires_at":"2030-01-01T00:00:00Z"}`)
	}))
	defer server.Close()

	for _, tc := range []struct {
		name, corruption string
	}{
		{"truncated JSON", `{"source":`},
		{"invalid profile fields", fmt.Sprintf(`{"url":%q,"source":"keychain","key":"unverified-account","fingerprint":"unexpected"}`, server.URL)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			keyring.MockInit()
			store := authStore{path: filepath.Join(t.TempDir(), "auth.json")}
			writeCorrupt := func() {
				t.Helper()
				if err := os.WriteFile(store.path, []byte(tc.corruption), 0600); err != nil {
					t.Fatal(err)
				}
			}
			unverified := authProfile{URL: server.URL, Key: "unverified-account"}
			if err := keyring.Set(keyringService, unverified.account(), "unverified-token"); err != nil {
				t.Fatal(err)
			}
			writeCorrupt()
			if _, err := store.credentials("", ""); err == nil {
				t.Fatal("credentials accepted a corrupt profile")
			}
			if conn, err := store.credentials(server.URL, "install-token"); err != nil || conn.token != "install-token" {
				t.Fatalf("explicit installation credentials failed: %v", err)
			}
			if _, err := store.login(t.Context(), server.URL, "rejected-token", false, nil, nil); err == nil {
				t.Fatal("unverified login succeeded")
			}
			if data, err := os.ReadFile(store.path); err != nil || string(data) != tc.corruption {
				t.Fatalf("unverified login changed the corrupt profile: %v", err)
			}
			status, err := store.login(t.Context(), server.URL, "", true, strings.NewReader(secret), nil)
			if err != nil || !status.LoggedIn || status.Source != sourceKeychain {
				t.Fatalf("keychain login did not replace corrupt profile: %+v (%v)", status, err)
			}
			profile, err := store.load()
			if err != nil || profile.Source != sourceKeychain {
				t.Fatalf("could not load replacement profile: %+v (%v)", profile, err)
			}
			status, err = store.login(t.Context(), server.URL, secret, false, nil, nil)
			if err != nil || status.Source != sourceEnv {
				t.Fatalf("environment login did not replace saved keychain profile: %+v (%v)", status, err)
			}
			if _, err := keyring.Get(keyringService, profile.account()); !errors.Is(err, keyring.ErrNotFound) {
				t.Fatalf("successful replacement kept the old credential: %v", err)
			}
			writeCorrupt()
			if status, err := store.login(t.Context(), server.URL, secret, false, nil, nil); err != nil || status.Source != sourceEnv {
				t.Fatalf("environment login did not replace corrupt profile: %+v (%v)", status, err)
			}
			writeCorrupt()
			if err := store.logout(t.Context()); err != nil {
				t.Fatalf("logout did not remove the corrupt profile: %v", err)
			}
			if _, err := os.Stat(store.path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("corrupt profile still exists: %v", err)
			}
			if token, err := keyring.Get(keyringService, unverified.account()); err != nil || token != "unverified-token" {
				t.Fatalf("recovery touched an unverified keychain account: %v", err)
			}
		})
	}
}

func TestAuthProfileFilesystemErrorsAreNotCorruption(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"kind":"installation"}`)
	}))
	defer server.Close()
	store := authStore{path: filepath.Join(t.TempDir(), "auth.json")}
	if err := os.Mkdir(store.path, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := store.login(t.Context(), server.URL, "test-token", false, nil, nil); err == nil ||
		err.Error() != "unable to read the Wrapeo auth profile" {
		t.Fatalf("login did not report the read failure: %v", err)
	}
	if err := store.logout(t.Context()); err == nil || err.Error() != "unable to read the Wrapeo auth profile" {
		t.Fatalf("logout did not report the read failure: %v", err)
	}
	if info, err := os.Stat(store.path); err != nil || !info.IsDir() {
		t.Fatalf("auth profile directory was removed or changed: %v", err)
	}
}
