package runlog

import "time"

const (
	StartDeadlineHeader = "Wrapeo-Execution-Deadline"
	StartLeaseHeader    = "Wrapeo-Lease-Expires-At"
	StartSampleHeader   = "Wrapeo-Clock-Sample"
)

// StartTiming describes the deadline and lease of a started Runner attempt.
type StartTiming struct {
	DeadlineAt     time.Time
	LeaseExpiresAt time.Time
	SampledAt      time.Time
}
