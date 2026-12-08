package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"wrapeo/internal/procedure"
	"wrapeo/internal/runlog"
	"wrapeo/internal/telemetry"
)

type client struct {
	baseURL *url.URL
	token   string
	source  string
	http    *http.Client
}

type retryableRequestError struct{ error }

func (e *retryableRequestError) Unwrap() error { return e.error }

type coreResponseError struct {
	status           int
	method           string
	message          string
	source           string
	retryAfter       time.Duration
	admissionRefused bool
}

func (e *coreResponseError) Error() string { return e.message }

func newClient() (client, error) {
	return (authStore{}).credentials(os.Getenv("WRAPEO_URL"), os.Getenv("WRAPEO_TOKEN"))
}

func makeClient(baseURL, token, source string, strict bool) (client, error) {
	strict = strict || strings.HasPrefix(token, "wea_")
	parsed, err := parseCoreURL(baseURL, strict)
	if err != nil {
		return client{}, err
	}
	var transport http.RoundTripper
	if strict && parsed.Scheme == "http" {
		// Insecure requests are allowed only for a direct loopback connection.
		direct := http.DefaultTransport.(*http.Transport).Clone()
		direct.Proxy = nil
		transport = direct
	}
	return client{
		baseURL: parsed,
		token:   token,
		source:  source,
		http: &http.Client{
			Transport: transport,
			Timeout:   30 * time.Second,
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
		switch {
		case errors.Is(err, context.Canceled):
			return &retryableRequestError{context.Canceled}
		case errors.Is(err, context.DeadlineExceeded):
			return &retryableRequestError{context.DeadlineExceeded}
		default:
			return &retryableRequestError{errors.New("could not connect to Core or read its response headers")}
		}
	}
	defer resp.Body.Close()
	_, identityRequest := result.(*authIdentity)
	if resp.StatusCode == http.StatusUnauthorized {
		origin := url.URL{Scheme: c.baseURL.Scheme, Host: c.baseURL.Host}
		kind := "installation token"
		if strings.HasPrefix(c.token, "wea_") {
			kind = "agent token"
		}
		return &coreResponseError{
			status:  resp.StatusCode,
			method:  method,
			message: fmt.Sprintf("Core at %s returned HTTP 401 (%s rejected)", origin.String(), kind),
			source:  c.source,
		}
	}
	if identityRequest && resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Core returned HTTP %d for the authentication check", resp.StatusCode)
	}
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, procedure.MaxBodyBytes+1))
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusAccepted {
		var failure struct{ Error string }
		var queueRefused bool
		message := fmt.Sprintf("Core returned HTTP %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
		if readErr == nil && len(data) <= procedure.MaxBodyBytes && json.Unmarshal(data, &failure) == nil && failure.Error != "" {
			message = fmt.Sprintf("Core returned HTTP %d: %s", resp.StatusCode, strings.ReplaceAll(failure.Error, c.token, "[redacted]"))
			queueRefused = (resp.StatusCode == http.StatusTooManyRequests && failure.Error == runlog.QueueQuotaMessage) ||
				(resp.StatusCode == http.StatusServiceUnavailable && failure.Error == runlog.QueueFullMessage)
		}
		delay, validDelay := parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
		err := &coreResponseError{status: resp.StatusCode, method: method, message: message,
			retryAfter: delay, admissionRefused: validDelay && queueRefused}
		switch resp.StatusCode {
		case http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusInternalServerError,
			http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
			return &retryableRequestError{err}
		default:
			return err
		}
	}
	if readErr != nil {
		return &retryableRequestError{errors.New("could not read the Core response body")}
	}
	if len(data) > procedure.MaxBodyBytes {
		err := fmt.Errorf("Core response exceeds 8 MiB")
		if identityRequest {
			return err
		}
		return &retryableRequestError{err}
	}
	if err := json.Unmarshal(data, result); err != nil {
		if identityRequest {
			return fmt.Errorf("invalid Core authentication response")
		}
		return &retryableRequestError{fmt.Errorf("decode Core response: %w", err)}
	}
	return nil
}

func parseRetryAfter(value string, now time.Time) (time.Duration, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, false
	}
	if strings.Trim(value, "0123456789") == "" {
		seconds, err := strconv.ParseUint(value, 10, 64)
		if err != nil || seconds > uint64(math.MaxInt64/int64(time.Second)) {
			return time.Duration(math.MaxInt64), true
		}
		return time.Duration(seconds) * time.Second, true
	}
	if date, err := http.ParseTime(value); err == nil {
		return max(0, date.Sub(now)), true
	}
	return 0, false
}
