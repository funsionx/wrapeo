package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"wrapeo/internal/procedure"
	"wrapeo/internal/telemetry"
)

type client struct {
	baseURL *url.URL
	token   string
	http    *http.Client
}

type retryableRequestError struct{ error }

func (e *retryableRequestError) Unwrap() error { return e.error }

type coreResponseError struct {
	status  int
	method  string
	message string
	local   bool
}

func (e *coreResponseError) Error() string { return e.message }

func newClient() (client, error) {
	token := os.Getenv("WRAPEO_TOKEN")
	if token == "" {
		return client{}, fmt.Errorf("set WRAPEO_TOKEN to the installation token")
	}
	baseURL := os.Getenv("WRAPEO_URL")
	if baseURL == "" {
		baseURL = "http://127.0.0.1:8080"
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.User != nil || parsed.ForceQuery || parsed.RawQuery != "" || parsed.Fragment != "" {
		return client{}, fmt.Errorf("WRAPEO_URL must be an HTTP(S) URL without credentials, query or fragment")
	}
	return client{
		baseURL: parsed,
		token:   token,
		http: &http.Client{
			Timeout: 30 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func (c client) request(ctx context.Context, method string, params url.Values, body, result any, path ...string) error {
	var input io.Reader
	if body != nil {
		var data bytes.Buffer
		encoder := json.NewEncoder(&data)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(body); err != nil {
			return err
		}
		input = &data
	}
	endpoint := c.baseURL.JoinPath(path...)
	endpoint.RawQuery = params.Encode()
	req, err := http.NewRequestWithContext(ctx, method, endpoint.String(), input)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	telemetry.Inject(req)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return &retryableRequestError{err}
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		origin := url.URL{Scheme: c.baseURL.Scheme, Host: c.baseURL.Host}
		host := c.baseURL.Hostname()
		return &coreResponseError{
			status:  resp.StatusCode,
			method:  method,
			message: fmt.Sprintf("Core at %s returned HTTP 401 (installation token rejected)", origin.String()),
			local:   strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback(),
		}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, procedure.MaxBodyBytes+1))
	if err != nil {
		return &retryableRequestError{err}
	}
	if len(data) > procedure.MaxBodyBytes {
		return fmt.Errorf("Core response exceeds 8 MiB")
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		var failure struct{ Error string }
		message := fmt.Sprintf("Core returned HTTP %s", resp.Status)
		if json.Unmarshal(data, &failure) == nil && failure.Error != "" {
			message = fmt.Sprintf("Core returned HTTP %d: %s", resp.StatusCode, failure.Error)
		}
		err := &coreResponseError{status: resp.StatusCode, method: method, message: message}
		switch resp.StatusCode {
		case http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusInternalServerError,
			http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
			return &retryableRequestError{err}
		default:
			return err
		}
	}
	if err := json.Unmarshal(data, result); err != nil {
		return &retryableRequestError{fmt.Errorf("decode Core response: %w", err)}
	}
	return nil
}
