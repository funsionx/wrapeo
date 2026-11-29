package embedding

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	BaseURL        string
	Model          string
	APIKey         string
	Revision       string
	Dimensions     int
	QueryPrefix    string
	DocumentPrefix string
	MinCosine      float64
	QueryTimeout   time.Duration
	WorkerTimeout  time.Duration
	Reconcile      time.Duration
	Lease          time.Duration
}

// LoadConfig returns nil for lexical mode. Embedding settings are only read in hybrid mode.
func LoadConfig(getenv func(string) string) (*Config, error) {
	switch getenv("WRAPEO_SEARCH_MODE") {
	case "", "lexical":
		return nil, nil
	case "hybrid":
	default:
		return nil, fmt.Errorf("WRAPEO_SEARCH_MODE must be lexical or hybrid")
	}
	config := &Config{
		Model:          strings.TrimSpace(getenv("WRAPEO_EMBEDDING_MODEL")),
		APIKey:         getenv("WRAPEO_EMBEDDING_API_KEY"),
		Revision:       strings.TrimSpace(getenv("WRAPEO_EMBEDDING_REVISION")),
		QueryPrefix:    getenv("WRAPEO_EMBEDDING_QUERY_PREFIX"),
		DocumentPrefix: getenv("WRAPEO_EMBEDDING_DOCUMENT_PREFIX"),
	}
	var err error
	config.BaseURL, err = normalizeURL(strings.TrimSpace(getenv("WRAPEO_EMBEDDING_BASE_URL")), config.APIKey)
	if err != nil {
		return nil, err
	}
	if config.Model == "" || config.Revision == "" {
		return nil, fmt.Errorf("hybrid search requires WRAPEO_EMBEDDING_MODEL and WRAPEO_EMBEDDING_REVISION")
	}
	config.Dimensions, err = strconv.Atoi(getenv("WRAPEO_EMBEDDING_DIMENSIONS"))
	if err != nil || config.Dimensions < 1 || config.Dimensions > 16000 {
		return nil, fmt.Errorf("WRAPEO_EMBEDDING_DIMENSIONS must be between 1 and 16000")
	}
	config.MinCosine, err = strconv.ParseFloat(getenv("WRAPEO_SEARCH_MIN_COSINE"), 64)
	if err != nil || math.IsNaN(config.MinCosine) || config.MinCosine < -1 || config.MinCosine > 1 {
		return nil, fmt.Errorf("WRAPEO_SEARCH_MIN_COSINE must be between -1 and 1")
	}
	for _, setting := range []struct {
		name     string
		target   *time.Duration
		fallback time.Duration
	}{
		{"WRAPEO_EMBEDDING_QUERY_TIMEOUT", &config.QueryTimeout, 2 * time.Second},
		{"WRAPEO_EMBEDDING_WORKER_TIMEOUT", &config.WorkerTimeout, 30 * time.Second},
		{"WRAPEO_EMBEDDING_RECONCILE_INTERVAL", &config.Reconcile, 30 * time.Second},
		{"WRAPEO_EMBEDDING_LEASE_DURATION", &config.Lease, 45 * time.Second},
	} {
		*setting.target = setting.fallback
		if value := getenv(setting.name); value != "" {
			*setting.target, err = time.ParseDuration(value)
			if err != nil || *setting.target <= 0 {
				return nil, fmt.Errorf("%s must be a positive duration", setting.name)
			}
		}
	}
	if config.QueryTimeout > 25*time.Second {
		return nil, fmt.Errorf("WRAPEO_EMBEDDING_QUERY_TIMEOUT must be at most 25s to allow time for HTTP fallback")
	}
	if config.Lease <= config.WorkerTimeout {
		return nil, fmt.Errorf("WRAPEO_EMBEDDING_LEASE_DURATION must exceed WRAPEO_EMBEDDING_WORKER_TIMEOUT")
	}
	return config, nil
}

func normalizeURL(raw, key string) (string, error) {
	endpoint, err := url.Parse(raw)
	if err != nil || endpoint.Hostname() == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") ||
		endpoint.User != nil || endpoint.ForceQuery || endpoint.RawQuery != "" || endpoint.Fragment != "" || strings.Contains(raw, "#") {
		return "", fmt.Errorf("WRAPEO_EMBEDDING_BASE_URL must be an HTTP(S) API URL without credentials, query or fragment")
	}
	host := strings.ToLower(endpoint.Hostname())
	ip := net.ParseIP(host)
	if key != "" && endpoint.Scheme != "https" && host != "localhost" && (ip == nil || (!ip.IsLoopback() && !ip.IsPrivate())) {
		return "", fmt.Errorf("WRAPEO_EMBEDDING_API_KEY requires HTTPS for non-local endpoints")
	}
	if strings.ContainsAny(key, " \t\r\n") {
		return "", fmt.Errorf("WRAPEO_EMBEDDING_API_KEY must not contain whitespace")
	}
	port := endpoint.Port()
	endpoint.Host = host
	if port != "" && !(port == "443" && endpoint.Scheme == "https") && !(port == "80" && endpoint.Scheme == "http") {
		endpoint.Host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		endpoint.Host = "[" + host + "]"
	}
	return strings.TrimRight(endpoint.JoinPath().String(), "/"), nil
}

func (c Config) ProfileID() string {
	profile := struct {
		BaseURL, Model, Revision    string
		Dimensions                  int
		QueryPrefix, DocumentPrefix string
		CardFormat                  int
	}{c.BaseURL, c.Model, c.Revision, c.Dimensions, c.QueryPrefix, c.DocumentPrefix, 1}
	data, _ := json.Marshal(profile)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
