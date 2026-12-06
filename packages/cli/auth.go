package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/zalando/go-keyring"
	"golang.org/x/term"
)

const authUsage = `Usage: wrapeo auth login --url URL [--token-stdin]
       wrapeo auth status
       wrapeo auth logout

Login checks an existing bearer token with Core. Paste it at the hidden prompt,
pipe it with --token-stdin, or supply WRAPEO_TOKEN in the environment.
Prompted and piped tokens are stored in the OS keychain.

Example: wrapeo auth login --url https://core.example.com
Output: JSON authentication status.
`

const maxTokenBytes = 2048

type authIdentity struct {
	Kind      string     `json:"kind"`
	ID        string     `json:"id,omitempty"`
	Name      string     `json:"name,omitempty"`
	Scopes    []string   `json:"scopes,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

type authStatus struct {
	LoggedIn bool   `json:"logged_in"`
	URL      string `json:"url,omitempty"`
	Source   string `json:"source,omitempty"`
	*authIdentity
}

func runAuth(ctx context.Context, args []string) error {
	store := authStore{}
	enc := json.NewEncoder(os.Stdout)
	if len(args) == 1 {
		switch args[0] {
		case "status":
			conn, err := newClient()
			if errors.Is(err, errNoCredential) {
				return enc.Encode(authStatus{})
			}
			if err != nil {
				return err
			}
			status, err := conn.authStatus(ctx)
			if err != nil {
				return withFailureHint(err, "auth", "")
			}
			return enc.Encode(status)
		case "logout":
			if err := store.logout(ctx); err != nil {
				return err
			}
			return enc.Encode(map[string]bool{"logged_out": true})
		}
	}
	if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") &&
		(args[0] == "login" || args[0] == "status" || args[0] == "logout") {
		return printHelp("auth")
	}
	if len(args) == 0 || args[0] != "login" {
		return errors.New("Run wrapeo auth --help for usage")
	}
	flags := flag.NewFlagSet("auth login", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	rawURL := flags.String("url", "", "")
	fromStdin := flags.Bool("token-stdin", false, "")
	if flags.Parse(args[1:]) != nil || flags.NArg() != 0 || *rawURL == "" {
		return errors.New("Usage: wrapeo auth login --url URL [--token-stdin]")
	}
	if *fromStdin && term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("Pipe the bearer token to --token-stdin or omit the flag for a hidden prompt")
	}
	status, err := store.login(ctx, *rawURL, os.Getenv("WRAPEO_TOKEN"), *fromStdin, os.Stdin, promptToken)
	if err != nil {
		return withFailureHint(err, "auth", "")
	}
	return enc.Encode(status)
}

func promptToken() ([]byte, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return nil, errors.New("Set WRAPEO_TOKEN, pass --token-stdin, or run login in a terminal")
	}
	fmt.Fprint(os.Stderr, "Core bearer token: ")
	token, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return nil, errors.New("unable to read the bearer token from the terminal")
	}
	return token, nil
}

func (s authStore) login(ctx context.Context, rawURL, envToken string, fromStdin bool, stdin io.Reader, prompt func() ([]byte, error)) (authStatus, error) {
	parsed, err := parseCoreURL(rawURL, true)
	if err != nil {
		return authStatus{}, err
	}
	source := sourceEnv
	token := envToken
	if fromStdin || token == "" {
		source = sourceKeychain
		var data []byte
		if fromStdin {
			data, err = io.ReadAll(io.LimitReader(stdin, maxTokenBytes+3))
			if err != nil {
				return authStatus{}, errors.New("unable to read the bearer token from stdin")
			}
		} else {
			data, err = prompt()
			if err != nil {
				return authStatus{}, err
			}
		}
		token = strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
	}
	if !validBearer(token) {
		return authStatus{}, errors.New("enter one valid bearer token")
	}
	conn, err := makeClient(parsed.String(), token, source, true)
	if err != nil {
		return authStatus{}, err
	}
	status, err := conn.authStatus(ctx)
	if err != nil {
		return authStatus{}, err
	}
	lock, err := s.lock(ctx)
	if err != nil {
		return authStatus{}, err
	}
	defer lock.Close()
	old, err := s.load()
	if err != nil && !errors.Is(err, errInvalidAuthProfile) {
		return authStatus{}, err
	}
	profile := authProfile{URL: status.URL, Source: source}
	if source == sourceEnv {
		profile.Fingerprint = credentialFingerprint(profile.URL, token)
	} else {
		// Write to a new account so a failed profile update preserves the previous token.
		var key [16]byte
		rand.Read(key[:])
		profile.Key = hex.EncodeToString(key[:])
		if err := keyring.Set(keyringService, profile.account(), token); err != nil {
			return authStatus{}, errors.New(keyringUnavailable)
		}
	}
	if err := s.save(profile); err != nil {
		if profile.Source == sourceKeychain {
			_ = keyring.Delete(keyringService, profile.account())
		}
		return authStatus{}, err
	}
	if old.Source == sourceKeychain {
		_ = keyring.Delete(keyringService, old.account())
	}
	return status, nil
}

func validBearer(token string) bool {
	if token == "" || len(token) > maxTokenBytes {
		return false
	}
	return strings.IndexFunc(token, func(ch rune) bool { return ch <= ' ' || ch >= 127 }) == -1
}

func (c client) authStatus(ctx context.Context) (authStatus, error) {
	var identity authIdentity
	if err := c.request(ctx, http.MethodGet, nil, nil, &identity, "v1", "auth", "whoami"); err != nil {
		return authStatus{}, err
	}
	if identity.Kind != "installation" && (identity.Kind != "agent" || identity.ID == "" ||
		identity.Name == "" || identity.Scopes == nil || identity.ExpiresAt == nil) {
		return authStatus{}, errors.New("invalid Core authentication response")
	}
	for _, value := range append([]string{identity.ID, identity.Name}, identity.Scopes...) {
		if strings.Contains(value, c.token) {
			return authStatus{}, errors.New("invalid Core authentication response")
		}
	}
	return authStatus{LoggedIn: true, URL: c.baseURL.String(), Source: c.source, authIdentity: &identity}, nil
}
