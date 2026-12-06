package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"wrapeo/internal/procedure"
	"wrapeo/internal/runlog"
	"wrapeo/internal/telemetry"
	"wrapeo/packages/cli/internal/runner"

	"go.opentelemetry.io/otel/trace"
)

func executeRun(ctx context.Context, client client, slug, inputArg, version string) (record runlog.Record, err error) {
	ctx, finishRun := telemetry.Start(ctx, "wrapeo.run", trace.SpanKindInternal)
	defer func() { finishRun(err == nil && record.Status == runlog.Succeeded) }()
	timeout, err := runTimeout()
	if err != nil {
		return record, err
	}
	raw, err := readRunInput(inputArg)
	if err != nil {
		return record, err
	}
	input, err := procedure.CanonicalRunValue(raw, runlog.MaxValueBytes)
	if err != nil {
		return record, fmt.Errorf("invalid run input: %w", err)
	}
	fetch, finishFetch := telemetry.Start(ctx, "wrapeo.run.fetch_package", trace.SpanKindClient)
	exported, err := fetchPackage(fetch, client, slug, version)
	finishFetch(err == nil)
	if err != nil {
		return record, err
	}
	executionSettings, err := procedure.ParseExecution(exported.Manifest)
	if err != nil {
		return record, err
	}
	executor := runlog.Local
	if executionSettings.Runtime == procedure.RuntimeCoreHTTP {
		executor = runlog.CoreHTTP
	}
	request := runlog.Registration{
		RunID: newRunID(), VersionID: exported.VersionID, ExecutorKind: executor,
		Input: input, TimeoutMS: timeout.Milliseconds(),
	}
	// Start the local budget before sending registration. This is conservative
	// relative to Core's deadline, without assuming synchronized server clocks.
	deadline := time.Now().Add(timeout)
	register, finishRegistration := telemetry.Start(ctx, "wrapeo.run.register", trace.SpanKindClient)
	record, err = client.runRequest(register, 30*time.Second, http.MethodPost, request, func(record runlog.Record) bool {
		if !record.MatchesRegistration(request) || record.StartedAt.IsZero() {
			return false
		}
		if record.Status == runlog.Running {
			return record.FinishedAt == nil && len(record.Output) == 0 && record.Error == nil
		}
		return (record.FinishedAt != nil || record.Status == runlog.Unknown) && record.Result.Validate() == nil
	}, "v1", "runs")
	finishRegistration(err == nil)
	if err != nil {
		return record, runRequestFailure("register", request.RunID, err)
	}
	if executor == runlog.CoreHTTP {
		return awaitCoreRun(ctx, client, request, record, deadline)
	}
	if record.FinishedAt != nil {
		return record, nil
	}

	signals, stopSignals := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	execution, cancel := context.WithDeadline(signals, deadline)
	var result runlog.Result
	if record.Status == runlog.Unknown || execution.Err() == context.DeadlineExceeded {
		result = runlog.Result{Status: runlog.Failed, Error: &runlog.Error{
			Code: "deadline_before_execution", Message: "the time limit elapsed before Node.js started",
		}}
	} else {
		local, finishLocal := telemetry.Start(execution, "wrapeo.run.local_execution", trace.SpanKindInternal)
		result = runner.Execute(local, exported.Package, input, func(started, ended time.Time, succeeded bool) {
			telemetry.Record(local, "wrapeo.run.execute_js", started, ended, succeeded)
		})
		finishLocal(result.Status == runlog.Succeeded)
	}
	cancel()
	delivery, finishDelivery := telemetry.Start(context.WithoutCancel(signals), "wrapeo.run.deliver_result", trace.SpanKindClient)
	finished, err := client.runRequest(delivery, 10*time.Second, http.MethodPut, result, func(finished runlog.Record) bool {
		return finished.MatchesRegistration(request) && finished.MatchesResult(result)
	}, "v1", "runs", request.RunID, "result")
	finishDelivery(err == nil)
	if err != nil {
		return record, runRequestFailure("deliver result for", request.RunID, err)
	}
	return finished, nil
}

func awaitCoreRun(ctx context.Context, client client, request runlog.Registration, record runlog.Record, deadline time.Time) (runlog.Record, error) {
	wait, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()
	for record.Status == runlog.Running {
		select {
		case <-wait.Done():
			return record, runRequestFailure("confirm result for", request.RunID, &retryableRequestError{wait.Err()})
		case <-ticker.C:
			updated, err := inspectRun(wait, client, request.RunID)
			if err != nil {
				if wait.Err() != nil {
					err = &retryableRequestError{wait.Err()}
				}
				return record, runRequestFailure("confirm result for", request.RunID, err)
			}
			if !updated.MatchesRegistration(request) {
				return record, runRequestFailure("confirm result for", request.RunID, &retryableRequestError{errors.New("invalid Core acknowledgement")})
			}
			record = updated
		}
	}
	return record, nil
}

func readRunInput(value string) ([]byte, error) {
	// Preserve existing paths, including filenames that are also valid JSON.
	if _, err := os.Stat(value); err == nil {
		return readFile(value, runlog.MaxValueBytes)
	}
	if raw := []byte(value); json.Valid(raw) {
		return raw, nil
	}
	return nil, errors.New("--input must be a readable JSON file or a valid JSON value")
}

type unconfirmedRunError struct {
	runID string
	error
}

func runRequestFailure(operation, id string, err error) error {
	failure := fmt.Errorf("%s run %s: %w", operation, id, err)
	var retryable *retryableRequestError
	if errors.As(err, &retryable) {
		return &unconfirmedRunError{runID: id, error: failure}
	}
	return failure
}

// runRequest resends a saved registration or result. It never invokes Node.
func (c client) runRequest(ctx context.Context, timeout time.Duration, method string, body any, valid func(runlog.Record) bool, path ...string) (runlog.Record, error) {
	const maxAttempts = 3
	var last error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		request, stop := context.WithTimeout(ctx, timeout)
		var record runlog.Record
		last = c.request(request, method, nil, body, &record, path...)
		stop()
		if last == nil && !valid(record) {
			last = &retryableRequestError{errors.New("invalid Core acknowledgement")}
		}
		var retryable *retryableRequestError
		if !errors.As(last, &retryable) {
			return record, last
		}
		if attempt < maxAttempts {
			select {
			case <-ctx.Done():
				return runlog.Record{}, last
			case <-time.After(time.Duration(attempt) * 100 * time.Millisecond):
			}
		}
	}
	return runlog.Record{}, last
}

func inspectRun(ctx context.Context, client client, id string) (runlog.Record, error) {
	var record runlog.Record
	if !procedure.ValidVersionID(id) {
		return record, fmt.Errorf("run ID must be a UUID")
	}
	if err := client.request(ctx, http.MethodGet, nil, nil, &record, "v1", "runs", id); err != nil {
		return record, err
	}
	if !strings.EqualFold(record.RunID, id) || !procedure.ValidVersionID(record.VersionID) || len(record.Input) == 0 ||
		(record.Status != runlog.Running && record.Result.Validate() != nil) {
		return record, fmt.Errorf("invalid Core inspection response for run %s", id)
	}
	return record, nil
}

func runTimeout() (time.Duration, error) {
	raw := os.Getenv("WRAPEO_RUN_TIMEOUT")
	if raw == "" {
		return runlog.DefaultTimeout, nil
	}
	timeout, err := time.ParseDuration(raw)
	if err != nil || timeout < time.Millisecond || timeout > time.Duration(runlog.MaxTimeoutMS)*time.Millisecond {
		return 0, fmt.Errorf("WRAPEO_RUN_TIMEOUT must be a duration between 1ms and 5m")
	}
	return timeout.Truncate(time.Millisecond), nil
}

func newRunID() string {
	var id [16]byte
	rand.Read(id[:])
	id[6] = (id[6] & 0x0f) | 0x40
	id[8] = (id[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
}
