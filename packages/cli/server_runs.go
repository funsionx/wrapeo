package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"go.opentelemetry.io/otel/trace"

	"wrapeo/internal/procedure"
	"wrapeo/internal/runlog"
	"wrapeo/internal/telemetry"
)

func executeRun(ctx context.Context, client client, slug, inputArg, version string) (record runlog.Record, err error) {
	if os.Getenv("WRAPEO_LEGACY_EXECUTION") == "1" {
		return executeLegacyRun(ctx, client, slug, inputArg, version)
	}
	ctx, finish := telemetry.Start(ctx, "wrapeo.run", trace.SpanKindInternal)
	defer func() { finish(err == nil && record.Status == runlog.Succeeded) }()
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
	if version == "active" {
		version = ""
	}
	request := runlog.Submission{RunID: newRunID(), VersionID: version, Input: input, TimeoutMS: timeout.Milliseconds()}
	signals, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	valid := func(r runlog.Record) bool {
		if r.ExecutorKind != runlog.Server || !strings.EqualFold(r.RunID, request.RunID) || !bytes.Equal(r.Input, request.Input) ||
			!procedure.ValidVersionID(r.VersionID) || (version != "" && !strings.EqualFold(r.VersionID, version)) {
			return false
		}
		if r.Status == runlog.Queued || r.Status == runlog.Running {
			return r.FinishedAt == nil && r.Error == nil && len(r.Output) == 0
		}
		return r.Result.Validate() == nil
	}
	record, err = client.runRequest(signals, 10*time.Second, http.MethodPost, request, valid, "v1", "procedures", slug, "runs")
	if err != nil {
		return record, runRequestFailure("submit", request.RunID, err)
	}
	version = record.VersionID
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	wait, cancel := context.WithTimeout(signals, 11*time.Minute+timeout)
	defer cancel()
	for record.Status == runlog.Queued || record.Status == runlog.Running {
		select {
		case <-wait.Done():
			return record, runRequestFailure("confirm result for", request.RunID, &retryableRequestError{wait.Err()})
		case <-ticker.C:
			updated, err := client.runRequest(wait, 5*time.Second, http.MethodGet, nil, valid, "v1", "runs", record.RunID)
			if err != nil {
				if wait.Err() != nil {
					err = &retryableRequestError{wait.Err()}
				}
				return record, runRequestFailure("confirm result for", request.RunID, err)
			}
			record = updated
		}
	}
	return record, nil
}
