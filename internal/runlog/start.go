package runlog

import "time"

const (
	StartDeadlineHeader = "Wrapeo-Execution-Deadline"
	StartLeaseHeader    = "Wrapeo-Lease-Expires-At"
)

// StartTiming is the timing Core persisted for a started Runner attempt.
type StartTiming struct {
	DeadlineAt     time.Time
	LeaseExpiresAt time.Time
}
