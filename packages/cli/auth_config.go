package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/gofrs/flock"
	"github.com/zalando/go-keyring"
)

const (
	defaultCoreURL = "http://127.0.0.1:8080"
	keyringService = "wrapeo"
	sourceEnv      = "env"
	sourceKeychain = "keychain"
)

var errNoCredential = errors.New("set WRAPEO_TOKEN to the installation token or run wrapeo auth login --url URL")
var errInvalidAuthProfile = errors.New("invalid Wrapeo auth profile")

const keyringUnavailable = "OS keychain unavailable. Set WRAPEO_URL and WRAPEO_TOKEN in your environment"

type authProfile struct {
	URL         string `json:"url"`
	Source      string `json:"source"`
	Key         string `json:"key,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

func (p authProfile) account() string {
	return fmt.Sprintf("%x:%s", sha256.Sum256([]byte(p.URL)), p.Key)
}

func credentialFingerprint(url, token string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(url+"\x00"+token)))
}

type authStore struct{ path string }

func (s authStore) configPath() (string, error) {
	if s.path != "" {
		return s.path, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", errors.New("unable to locate the Wrapeo configuration directory")
	}
	return filepath.Join(dir, "wrapeo", "auth.json"), nil
}

func (s authStore) load() (authProfile, error) {
	var profile authProfile
	file, err := s.configPath()
	if err != nil {
		return profile, err
	}
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return profile, nil
	}
	if err != nil {
		return profile, errors.New("unable to read the Wrapeo auth profile")
	}
	if json.Unmarshal(data, &profile) != nil {
		return authProfile{}, errInvalidAuthProfile
	}
	parsed, err := parseCoreURL(profile.URL, true)
	if err != nil || parsed.String() != profile.URL ||
		!((profile.Source == sourceKeychain && profile.Key != "" && profile.Fingerprint == "") ||
			(profile.Source == sourceEnv && profile.Key == "")) {
		return authProfile{}, errInvalidAuthProfile
	}
	return profile, nil
}

func (s authStore) save(profile authProfile) error {
	file, err := s.configPath()
	if err != nil {
		return err
	}
	dir := filepath.Dir(file)
	if os.MkdirAll(dir, 0700) != nil {
		return errors.New("unable to create the Wrapeo configuration directory")
	}
	pending, err := os.CreateTemp(dir, ".auth-*")
	if err != nil {
		return errors.New("unable to write the Wrapeo auth profile")
	}
	defer os.Remove(pending.Name())
	writeErr := json.NewEncoder(pending).Encode(profile)
	closeErr := pending.Close()
	if writeErr != nil || closeErr != nil || os.Rename(pending.Name(), file) != nil {
		return errors.New("unable to write the Wrapeo auth profile")
	}
	return nil
}

func (s authStore) lock(ctx context.Context) (*flock.Flock, error) {
	file, err := s.configPath()
	if err != nil {
		return nil, err
	}
	if os.MkdirAll(filepath.Dir(file), 0700) != nil {
		return nil, errors.New("unable to create the Wrapeo configuration directory")
	}
	lock := flock.New(file + ".lock")
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	locked, err := lock.TryLockContext(ctx, 50*time.Millisecond)
	if !locked || err != nil {
		_ = lock.Close()
		return nil, errors.New("unable to lock the Wrapeo auth profile. Retry when other auth commands finish")
	}
	return lock, nil
}

func (s authStore) logout(ctx context.Context) error {
	lock, err := s.lock(ctx)
	if err != nil {
		return err
	}
	defer lock.Close()
	profile, err := s.load()
	if err != nil && !errors.Is(err, errInvalidAuthProfile) {
		return err
	}
	if profile.Source == "" && err == nil {
		return nil
	}
	if profile.Source == sourceKeychain {
		if err := keyring.Delete(keyringService, profile.account()); err != nil && !errors.Is(err, keyring.ErrNotFound) {
			return errors.New("unable to remove the credential from the OS keychain. Unlock the keychain and retry")
		}
	}
	file, err := s.configPath()
	if err != nil {
		return err
	}
	if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("unable to remove the Wrapeo auth profile")
	}
	return nil
}

func (s authStore) credentials(envURL, envToken string) (client, error) {
	if envURL != "" && envToken != "" {
		return makeClient(envURL, envToken, sourceEnv, false)
	}
	profile, err := s.load()
	if err != nil {
		return client{}, err
	}
	if envToken != "" {
		if profile.Source == sourceEnv {
			if profile.Fingerprint != credentialFingerprint(profile.URL, envToken) {
				return client{}, errors.New("WRAPEO_TOKEN differs from the credential checked at login. Run wrapeo auth login --url URL")
			}
			return makeClient(profile.URL, envToken, sourceEnv, true)
		}
		if strings.HasPrefix(envToken, "wea_") {
			return client{}, errors.New("set WRAPEO_URL for this agent token or run wrapeo auth login --url URL")
		}
		return makeClient(defaultCoreURL, envToken, sourceEnv, false)
	}
	if profile.Source != sourceKeychain {
		return client{}, errNoCredential
	}
	if envURL != "" {
		parsed, err := parseCoreURL(envURL, true)
		if err != nil {
			return client{}, err
		}
		if parsed.String() != profile.URL {
			return client{}, errors.New("WRAPEO_URL differs from the saved Core URL. Set WRAPEO_TOKEN for this URL or run wrapeo auth login --url URL")
		}
	}
	token, err := keyring.Get(keyringService, profile.account())
	if errors.Is(err, keyring.ErrNotFound) {
		return client{}, errNoCredential
	}
	if err != nil {
		return client{}, errors.New(keyringUnavailable)
	}
	return makeClient(profile.URL, token, sourceKeychain, true)
}

func parseCoreURL(raw string, strict bool) (*url.URL, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.User != nil || parsed.ForceQuery || parsed.RawQuery != "" || strings.Contains(raw, "#") {
		return nil, errors.New("Core URL must be an HTTP(S) URL without credentials, query or fragment")
	}
	if !strict {
		return parsed, nil
	}
	if parsed.Scheme != "https" && !loopbackHost(parsed.Hostname()) {
		return nil, errors.New("Core URL must use HTTPS except for loopback addresses")
	}
	basePath := strings.TrimRight(parsed.Path, "/")
	if (basePath != "" && path.Clean(basePath) != basePath) || strings.Contains(basePath, `\`) ||
		strings.Contains(strings.ToLower(parsed.RawPath), "%2f") {
		return nil, errors.New("Core URL has an ambiguous base path")
	}
	parsed.Path = basePath
	parsed.RawPath = strings.TrimRight(parsed.RawPath, "/")
	return parsed, nil
}

func loopbackHost(host string) bool {
	return strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()
}
