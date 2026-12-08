package runlog

import "time"

const (
	DefaultPageSize = 20
	MaxPageSize     = 100
)

type Cursor struct {
	StartedAt time.Time
	RunID     string
}

type Summary struct {
	RunID        string     `json:"run_id"`
	VersionID    string     `json:"version_id"`
	ExecutorKind string     `json:"executor_kind"`
	Status       string     `json:"status"`
	Error        *Error     `json:"error,omitempty"`
	QueuedAt     *time.Time `json:"queued_at,omitempty"`
	StartedAt    time.Time  `json:"started_at,omitzero"`
	DeadlineAt   time.Time  `json:"deadline_at,omitzero"`
	FinishedAt   *time.Time `json:"finished_at,omitempty"`
}

type Page struct {
	Runs       []Summary `json:"runs"`
	NextCursor string    `json:"next_cursor,omitempty"`
}
