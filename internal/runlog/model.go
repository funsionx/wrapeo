package runlog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const (
	MaxValueBytes  = 1 << 20
	MaxTimeoutMS   = 300_000
	DefaultTimeout = 30 * time.Second

	Local     = "local"
	CoreHTTP  = "core-http"
	Server    = "server"
	Queued    = "queued"
	Running   = "running"
	Succeeded = "succeeded"
	Failed    = "failed"
	Unknown   = "unknown"
)

type Registration struct {
	RunID        string          `json:"run_id"`
	VersionID    string          `json:"version_id"`
	ExecutorKind string          `json:"executor_kind"`
	Input        json.RawMessage `json:"input"`
	TimeoutMS    int64           `json:"timeout_ms"`
}

const (
	QueueFullMessage  = "the server run queue is full"
	QueueQuotaMessage = "too many queued runs for this credential"
)

type Submission struct {
	RunID     string          `json:"run_id"`
	VersionID string          `json:"version_id,omitempty"`
	Input     json.RawMessage `json:"input"`
	TimeoutMS int64           `json:"timeout_ms"`
}

type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type Result struct {
	Status string          `json:"status"`
	Output json.RawMessage `json:"output,omitempty"`
	Error  *Error          `json:"error,omitempty"`
}

func (r Result) Validate() error {
	switch r.Status {
	case Succeeded:
		if len(r.Output) != 0 && r.Error == nil {
			return nil
		}
		return fmt.Errorf("a succeeded result requires output and no error")
	case Failed, Unknown:
		if len(r.Output) == 0 && r.Error != nil &&
			strings.TrimSpace(r.Error.Code) != "" && len(r.Error.Code) <= 64 &&
			strings.TrimSpace(r.Error.Message) != "" && len(r.Error.Message) <= 512 &&
			!strings.ContainsRune(r.Error.Code, 0) && !strings.ContainsRune(r.Error.Message, 0) {
			return nil
		}
		return fmt.Errorf("a %s result requires an error code, message and no output", r.Status)
	default:
		return fmt.Errorf("result status must be succeeded, failed or unknown")
	}
}

type Record struct {
	RunID        string          `json:"run_id"`
	VersionID    string          `json:"version_id"`
	ExecutorKind string          `json:"executor_kind"`
	Input        json.RawMessage `json:"input"`
	Result
	QueuedAt   *time.Time `json:"queued_at,omitempty"`
	StartedAt  time.Time  `json:"started_at,omitzero"`
	DeadlineAt time.Time  `json:"deadline_at,omitzero"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

func (r Record) MatchesRegistration(request Registration) bool {
	return strings.EqualFold(r.RunID, request.RunID) &&
		strings.EqualFold(r.VersionID, request.VersionID) &&
		r.ExecutorKind == request.ExecutorKind &&
		r.DeadlineAt.Sub(r.StartedAt) == time.Duration(request.TimeoutMS)*time.Millisecond &&
		bytes.Equal(r.Input, request.Input)
}

func (r Record) MatchesResult(result Result) bool {
	if r.FinishedAt == nil || r.Status != result.Status || !bytes.Equal(r.Output, result.Output) {
		return false
	}
	if r.Error == nil || result.Error == nil {
		return r.Error == nil && result.Error == nil
	}
	return *r.Error == *result.Error
}
