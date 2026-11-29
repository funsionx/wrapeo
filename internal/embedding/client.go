package embedding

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
	"strconv"
	"time"
)

type Error struct {
	Kind       string
	StatusCode int
	Temporary  bool
	RetryAfter time.Duration
}

func (e *Error) Error() string { return e.Kind }

type Client struct {
	endpoint string
	model    string
	key      string
	dims     int
	http     *http.Client
}

func NewClient(config Config) *Client {
	endpoint, _ := url.JoinPath(config.BaseURL, "embeddings")
	return &Client{
		endpoint: endpoint,
		model:    config.Model,
		key:      config.APIKey,
		dims:     config.Dimensions,
		http: &http.Client{
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (c *Client) Embed(ctx context.Context, input string) ([]float32, error) {
	payload, _ := json.Marshal(struct {
		Model    string `json:"model"`
		Input    string `json:"input"`
		Encoding string `json:"encoding_format"`
	}{c.model, input, "float"})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, &Error{Kind: "invalid_endpoint"}
	}
	req.Header.Set("Content-Type", "application/json")
	if c.key != "" {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, transportError(ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		failure := &Error{
			Kind:       fmt.Sprintf("http_%d", resp.StatusCode),
			StatusCode: resp.StatusCode,
			Temporary: resp.StatusCode >= 500 || resp.StatusCode == http.StatusRequestTimeout ||
				resp.StatusCode == http.StatusTooManyRequests,
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			failure.RetryAfter = retryAfter(resp.Header.Get("Retry-After"))
		}
		return nil, failure
	}
	const maxResponse = 2 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return nil, transportError(ctx, err)
	}
	var decoded struct {
		Data []struct {
			Embedding []*float32 `json:"embedding"`
		} `json:"data"`
	}
	if len(body) > maxResponse || json.Unmarshal(body, &decoded) != nil ||
		len(decoded.Data) != 1 || len(decoded.Data[0].Embedding) != c.dims {
		return nil, &Error{Kind: "invalid_response"}
	}
	vector := make([]float32, c.dims)
	var squared float64
	for i, value := range decoded.Data[0].Embedding {
		if value == nil || math.IsNaN(float64(*value)) || math.IsInf(float64(*value), 0) {
			return nil, &Error{Kind: "invalid_response"}
		}
		vector[i] = *value
		squared += float64(*value) * float64(*value)
	}
	if squared == 0 {
		return nil, &Error{Kind: "invalid_response"}
	}
	// Unit vectors preserve cosine similarity and keep pgvector's float32
	// intermediate products away from overflow for finite provider values.
	norm := math.Sqrt(squared)
	for i, value := range vector {
		vector[i] = float32(float64(value) / norm)
	}
	return vector, nil
}

func transportError(ctx context.Context, err error) *Error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return &Error{Kind: "timeout", Temporary: true}
	}
	if errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, context.Canceled) {
		return &Error{Kind: "canceled"}
	}
	return &Error{Kind: "network", Temporary: true}
}

func retryAfter(value string) time.Duration {
	if seconds, err := strconv.ParseInt(value, 10, 63); err == nil && seconds > 0 {
		return time.Duration(min(seconds, int64(math.MaxInt64)/int64(time.Second))) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil {
		return max(time.Until(at), 0)
	}
	return 0
}
