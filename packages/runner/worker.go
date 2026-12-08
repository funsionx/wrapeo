package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"wrapeo/internal/procedure"
	"wrapeo/internal/runlog"
)

const (
	leaseDuration      = 30 * time.Second
	timeoutResultGrace = 10 * time.Second // Core's grace period for recording a timeout.
	maxRunTimeout      = time.Duration(runlog.MaxTimeoutMS) * time.Millisecond
)

type sandbox interface {
	execute(context.Context, job, broker) runlog.Result
}

type worker struct {
	core              *coreClient
	sandbox           sandbox
	heartbeatInterval time.Duration
}

func (w worker) run(ctx context.Context, ready func() bool) {
	for ctx.Err() == nil {
		if !ready() {
			if !wait(ctx, time.Second) {
				return
			}
			continue
		}
		job, err := w.core.claim(ctx)
		if err != nil {
			if ctx.Err() == nil {
				slog.Warn("Runner claim failed", "error", err)
			}
			if !wait(ctx, time.Second) {
				return
			}
			continue
		}
		if job != nil {
			w.process(ctx, *job)
		}
	}
}

func (w worker) process(ctx context.Context, job job) {
	timing, err := w.core.start(ctx, job)
	if err != nil {
		if !refused(err) && !errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			slog.Warn("Runner start failed", "run_id", job.RunID, "error", err)
		}
		return
	}
	if !time.Now().Before(timing.LeaseExpiresAt) {
		return
	}

	held, release := context.WithCancel(ctx)
	defer release()
	renew, stopRenew := context.WithCancel(held)
	lastLease := make(chan time.Time, 1)
	go func() {
		lastLease <- w.renew(renew, job, timing.LeaseExpiresAt, release)
	}()

	var result *runlog.Result
	if time.Now().Before(timing.DeadlineAt) {
		result = validateJob(job)
	}
	run, cancel := context.WithDeadline(held, timing.DeadlineAt)
	if !time.Now().Before(timing.LeaseExpiresAt) {
		cancel()
		stopRenew()
		<-lastLease
		return
	}
	if run.Err() == nil && result == nil {
		outcome := w.sandbox.execute(run, job, func(ctx context.Context, request outboundRequest) (outboundResponse, error) {
			return w.core.request(ctx, job, request)
		})
		result = &outcome
	}
	if run.Err() == context.DeadlineExceeded {
		outcome := failed("timeout", "procedure exceeded its execution timeout")
		result = &outcome
	}
	cancel()
	stopRenew()
	leaseUntil := <-lastLease
	if leaseUntil.IsZero() {
		return
	}

	if ctx.Err() != nil {
		message := runlog.Error{Code: "runner_shutdown", Message: "Runner shut down before confirming the result"}
		result = &runlog.Result{Status: runlog.Unknown, Error: &message}
	}
	if result == nil {
		return
	}
	if grace := timing.DeadlineAt.Add(timeoutResultGrace); result.Error != nil &&
		result.Error.Code == "timeout" && grace.Before(leaseUntil) {
		leaseUntil = grace
	}
	finish, cancelFinish := context.WithDeadline(context.WithoutCancel(ctx), leaseUntil)
	defer cancelFinish()
	var errFinish error
	for attempt := 0; attempt < 4 && finish.Err() == nil; attempt++ {
		errFinish = w.core.update(finish, job, "finish", result)
		if errFinish == nil || refused(errFinish) {
			return
		}
		if !wait(finish, time.Duration(attempt+1)*200*time.Millisecond) {
			break
		}
	}
	if errFinish != nil {
		slog.Warn("Runner could not confirm run result", "run_id", job.RunID, "error", errFinish)
	}
}

func (w worker) renew(ctx context.Context, job job, leaseUntil time.Time, lost context.CancelFunc) time.Time {
	delay := w.heartbeatInterval
	for {
		current, cancel := context.WithDeadline(ctx, leaseUntil)
		if !wait(current, delay) {
			cancel()
			if ctx.Err() != nil && time.Now().Before(leaseUntil) {
				return leaseUntil
			}
			lost()
			return time.Time{}
		}
		sent := time.Now()
		err := w.core.update(current, job, "heartbeat", nil)
		cancel()
		switch {
		case err == nil:
			leaseUntil = sent.Add(leaseDuration)
			delay = w.heartbeatInterval
		case refused(err) || !time.Now().Before(leaseUntil):
			lost()
			return time.Time{}
		default:
			delay = 500 * time.Millisecond
		}
	}
}

func validateJob(job job) *runlog.Result {
	badPackage := failed("invalid_package", "procedure package failed verification")
	if !procedure.ValidVersionID(job.VersionID) {
		return &badPackage
	}
	pkg := procedure.Package{Manifest: job.Manifest, Source: job.Source}
	var manifest struct {
		Slug        string   `json:"slug"`
		Runtime     string   `json:"runtime"`
		RequiredEnv []string `json:"required_env"`
	}
	if err := json.Unmarshal(job.Manifest, &manifest); err != nil {
		return &badPackage
	}
	export := procedure.Export{
		Package: pkg,
		Version: procedure.Version{VersionID: job.VersionID, ContentDigest: job.ContentDigest},
	}
	if err := export.Validate(manifest.Slug); err != nil {
		return &badPackage
	}
	if manifest.Runtime != procedure.RuntimeNode {
		result := failed("unsupported_runtime", "procedure version requires migration to node26-esm")
		return &result
	}
	if len(manifest.RequiredEnv) > 0 {
		result := failed("required_env_migration", fmt.Sprintf("procedure version %s requires migration of environment variables %.350s", job.VersionID, strings.Join(manifest.RequiredEnv, ", ")))
		return &result
	}
	if job.TimeoutMS <= 0 || job.TimeoutMS > int(maxRunTimeout/time.Millisecond) ||
		len(job.Input) > runlog.MaxValueBytes || !json.Valid(job.Input) {
		result := failed("invalid_run", "invalid procedure input or timeout")
		return &result
	}
	return nil
}

func wait(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
