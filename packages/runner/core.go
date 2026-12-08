package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"wrapeo/internal/procedure"
	"wrapeo/internal/runlog"
)

type job struct {
	RunID          string          `json:"run_id"`
	VersionID      string          `json:"version_id"`
	AttemptID      string          `json:"attempt_id"`
	ContentDigest  string          `json:"content_digest"`
	Manifest       json.RawMessage `json:"manifest"`
	Source         string          `json:"source"`
	Input          json.RawMessage `json:"input"`
	TimeoutMS      int             `json:"timeout_ms"`
	LeaseExpiresAt time.Time       `json:"lease_expires_at"`
}

func failed(code, message string) runlog.Result {
	return runlog.Result{Status: runlog.Failed, Error: &runlog.Error{Code: code, Message: message}}
}

type attemptRequest struct {
	AttemptID string         `json:"attempt_id"`
	Result    *runlog.Result `json:"result,omitempty"`
}

type outboundRequest struct {
	Operation string          `json:"operation,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
	URL       string          `json:"url,omitempty"`
	Method    string          `json:"method,omitempty"`
	Redirect  string          `json:"redirect,omitempty"`
}

type outboundResponse struct {
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
}

type broker func(context.Context, outboundRequest) (outboundResponse, error)

type coreClient struct {
	baseURL string
	token   string
	client  *http.Client
}

func newCoreClient(baseURL, token string) (*coreClient, error) {
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("WRAPEO_RUNNER_CORE_URL must be an HTTP(S) URL")
	}
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, " \r\n\t") {
		return nil, errors.New("a valid Runner bearer token is required")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return &coreClient{
		baseURL: strings.TrimSuffix(parsed.String(), "/"),
		token:   token,
		client: &http.Client{
			Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func (c *coreClient) post(ctx context.Context, path string, body any) (*http.Response, error) {
	var payload bytes.Buffer
	encoder := json.NewEncoder(&payload)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(body); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/internal/runner/"+path, &payload)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	return c.client.Do(req)
}

func (c *coreClient) probe(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/internal/runner/readyz", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return coreStatusError(resp.StatusCode)
	}
	return nil
}

func (c *coreClient) claim(ctx context.Context) (*job, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	resp, err := c.post(ctx, "claim", struct{}{})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNoContent:
		return nil, nil
	case http.StatusOK:
	default:
		return nil, coreStatusError(resp.StatusCode)
	}
	var job job
	if err := decodeBody(resp.Body, 10<<20, &job); err != nil {
		return nil, errors.New("Core returned an invalid Runner job")
	}
	if !procedure.ValidVersionID(job.RunID) || !procedure.ValidVersionID(job.AttemptID) {
		return nil, errors.New("Core returned an invalid run or attempt ID")
	}
	return &job, nil
}

func (c *coreClient) start(ctx context.Context, job job) (runlog.StartTiming, error) {
	ctx, cancel := context.WithDeadline(ctx, job.LeaseExpiresAt)
	defer cancel()
	delay := 100 * time.Millisecond
	for {
		if err := ctx.Err(); err != nil {
			return runlog.StartTiming{}, err
		}
		timing, retry, err := c.sendStart(ctx, job)
		if !retry {
			return timing, err
		}
		if time.Until(job.LeaseExpiresAt) <= delay || !wait(ctx, delay) {
			return runlog.StartTiming{}, err
		}
		delay = min(2*delay, time.Second)
	}
}

func (c *coreClient) sendStart(ctx context.Context, job job) (runlog.StartTiming, bool, error) {
	requestCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	sent := time.Now()
	resp, err := c.post(requestCtx, job.RunID+"/start", attemptRequest{AttemptID: job.AttemptID})
	if err != nil {
		// Once the request has been sent, EOFs, stream resets and other
		// transport errors can hide a committed start. Replay the same attempt.
		var transport *url.Error
		return runlog.StartTiming{}, errors.As(err, &transport) && ctx.Err() == nil, err
	}
	defer resp.Body.Close()
	status := resp.StatusCode
	if status != http.StatusNoContent {
		retry := status == http.StatusRequestTimeout || status == http.StatusTooManyRequests ||
			(status >= 500 && status < 600)
		return runlog.StartTiming{}, retry, coreStatusError(status)
	}
	deadline, deadlineErr := time.Parse(time.RFC3339Nano, resp.Header.Get(runlog.StartDeadlineHeader))
	lease, leaseErr := time.Parse(time.RFC3339Nano, resp.Header.Get(runlog.StartLeaseHeader))
	sample, sampleErr := time.Parse(time.RFC3339Nano, resp.Header.Get(runlog.StartSampleHeader))
	if deadlineErr != nil || leaseErr != nil || sampleErr != nil || sample.IsZero() ||
		!deadline.After(sample) || !lease.After(sample) {
		return runlog.StartTiming{}, false, errors.New("Core returned invalid Runner start timing")
	}
	if err := ctx.Err(); err != nil {
		return runlog.StartTiming{}, false, err
	}
	// Translate the database's timing onto the local monotonic clock. Using
	// send time accounts conservatively for transit and processing delays.
	return runlog.StartTiming{
		DeadlineAt: sent.Add(deadline.Sub(sample)), LeaseExpiresAt: sent.Add(lease.Sub(sample)), SampledAt: sent,
	}, false, nil
}

func (c *coreClient) update(ctx context.Context, job job, action string, result *runlog.Result) error {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	resp, err := c.post(ctx, job.RunID+"/"+action, attemptRequest{AttemptID: job.AttemptID, Result: result})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNoContent {
		return nil
	}
	return coreStatusError(resp.StatusCode)
}

func (c *coreClient) request(ctx context.Context, job job, request outboundRequest) (outboundResponse, error) {
	var result outboundResponse
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	body := struct {
		AttemptID string `json:"attempt_id"`
		outboundRequest
	}{AttemptID: job.AttemptID, outboundRequest: request}
	resp, err := c.post(ctx, job.RunID+"/request", body)
	if err != nil {
		return result, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return result, coreStatusError(resp.StatusCode)
	}
	if err := decodeBody(resp.Body, runlog.MaxValueBytes+1024, &result); err != nil {
		return outboundResponse{}, err
	}
	return result, nil
}

type coreStatusError int

func (e coreStatusError) Error() string {
	return fmt.Sprintf("Core returned HTTP %d", e)
}

func refused(err error) bool {
	var status coreStatusError
	return errors.As(err, &status) && status >= 400 && status < 500 && status != 408 && status != 429
}

func decodeBody(r io.Reader, limit int64, dst any) error {
	body, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return err
	}
	if int64(len(body)) > limit {
		return errors.New("response exceeded size limit")
	}
	return json.Unmarshal(body, dst)
}
