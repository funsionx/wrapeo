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

type runArguments struct {
	slug    string
	input   string
	version *string
	hint    bool
}

func parseRunArguments(args []string, hint bool) *runArguments {
	// With the slug followed by flag/value pairs, a trailing hint has even
	// arity. An input or version value spelled --hint stays in its pair.
	if !hint && len(args) > 0 && len(args)%2 == 0 && args[len(args)-1] == "--hint" {
		args = args[:len(args)-1]
		hint = true
	}
	if len(args) != 3 && len(args) != 5 {
		return nil
	}
	parsed := runArguments{slug: args[0], hint: hint}
	var hasInput bool
	for i := 1; i < len(args); i += 2 {
		switch args[i] {
		case "--input":
			if hasInput {
				return nil
			}
			parsed.input = args[i+1]
			hasInput = true
		case "--version":
			if parsed.version != nil {
				return nil
			}
			parsed.version = &args[i+1]
		default:
			return nil
		}
	}
	if !hasInput {
		return nil
	}
	return &parsed
}

func executeLegacyRun(ctx context.Context, client client, slug, inputArg, version string) (record runlog.Record, err error) {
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
	if executionSettings.Runtime != procedure.RuntimeNode {
		return record, errors.New("this runtime has retired")
	}
	request := runlog.Registration{
		RunID: newRunID(), VersionID: exported.VersionID, ExecutorKind: runlog.Local,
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

type runReceiptError struct {
	runID       string
	unconfirmed bool
	error
}

type admissionRefusedError struct{ error }

func runRequestFailure(operation, id string, err error) error {
	var refusal *admissionRefusedError
	if errors.As(err, &refusal) {
		return &runReceiptError{runID: id, error: fmt.Errorf("Core did not admit run %s: %w", id, refusal.error)}
	}
	failure := fmt.Errorf("%s run %s: %w", operation, id, err)
	var retryable *retryableRequestError
	if errors.As(err, &retryable) {
		return &runReceiptError{runID: id, unconfirmed: true, error: failure}
	}
	return failure
}

// runRequest resends a saved registration, submission, or result. It never invokes Node.
func (c client) runRequest(ctx context.Context, timeout time.Duration, method string, body any, valid func(runlog.Record) bool, path ...string) (runlog.Record, error) {
	const maxAttempts = 3
	// Only the server submission endpoint can explicitly refuse admission.
	_, submission := body.(runlog.Submission)
	ctx, cancel := context.WithTimeout(ctx, maxAttempts*timeout)
	defer cancel()
	deadline, _ := ctx.Deadline()
	if err := ctx.Err(); err != nil {
		return runlog.Record{}, err
	}
	var last error
	var ambiguous, refused bool
attempts:
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		request, stop := context.WithTimeout(ctx, timeout)
		var record runlog.Record
		last = c.request(request, method, nil, body, &record, path...)
		stop()
		if last == nil {
			if valid(record) {
				return record, nil
			}
			last = &retryableRequestError{errors.New("invalid Core acknowledgement")}
		}
		var retryable *retryableRequestError
		if !errors.As(last, &retryable) {
			refused = false
			break
		}

		var response *coreResponseError
		errors.As(last, &response)
		if submission {
			refused = response != nil && response.hasRetryAfter &&
				(response.status == http.StatusTooManyRequests || response.status == http.StatusServiceUnavailable)
			ambiguous = ambiguous || !refused
		}
		delay := time.Duration(attempt) * 100 * time.Millisecond
		if response != nil {
			delay = max(delay, response.retryAfter)
		}
		if attempt == maxAttempts || delay >= time.Until(deadline) {
			break
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			break attempts
		case <-timer.C:
		}
		if ctx.Err() != nil {
			break
		}
	}
	if ambiguous {
		return runlog.Record{}, &retryableRequestError{last}
	}
	if refused {
		return runlog.Record{}, &admissionRefusedError{last}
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
		(record.Status != runlog.Running && record.Status != runlog.Queued && record.Result.Validate() != nil) {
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
