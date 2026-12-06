package main

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"time"

	"wrapeo/internal/procedure"
	"wrapeo/internal/runlog"
	"wrapeo/packages/core/internal/connections"
	"wrapeo/packages/core/internal/postgres"

	"github.com/jackc/pgx/v5"
)

func (a api) registerRun(w http.ResponseWriter, r *http.Request) {
	var request runlog.Registration
	if !decodeRequest(w, r, &request) {
		return
	}
	if !procedure.ValidVersionID(request.RunID) || !procedure.ValidVersionID(request.VersionID) {
		respondError(w, http.StatusBadRequest, "run_id and version_id must be UUIDs")
		return
	}
	if (request.ExecutorKind != runlog.Local && request.ExecutorKind != runlog.CoreHTTP) ||
		request.TimeoutMS < 1 || request.TimeoutMS > runlog.MaxTimeoutMS {
		respondError(w, http.StatusBadRequest, "expected executor_kind local or core-http and timeout_ms between 1 and 300000")
		return
	}
	var ok bool
	request.Input, ok = normalizeRunValue(w, request.Input)
	if !ok {
		return
	}
	// Check the identity first on a replay, even if the proposed version ID is
	// unknown or its schema would reject the changed input.
	owner := agentOwner(r.Context())
	if request.ExecutorKind == runlog.CoreHTTP && owner == nil {
		respondError(w, http.StatusForbidden, "Core HTTP execution requires an agent token with a version grant")
		return
	}
	existing, err := a.store.Run(r.Context(), request.RunID, owner)
	if !errors.Is(err, pgx.ErrNoRows) {
		if err == nil && !existing.MatchesRegistration(request) {
			err = postgres.ErrRunConflict
		}
		if err != nil {
			runStoreError(w, "read registered run", err)
			return
		}
		respond(w, http.StatusOK, existing)
		return
	}
	manifest, err := a.store.VersionManifest(r.Context(), request.VersionID, owner)
	if err != nil {
		runStoreError(w, "read run version", err)
		return
	}
	execution, err := procedure.ParseExecution(manifest)
	if err != nil {
		internalError(w, "read procedure runtime", err)
		return
	}
	usesConnection := execution.Runtime == procedure.RuntimeCoreHTTP
	if usesConnection != (request.ExecutorKind == runlog.CoreHTTP) {
		respondError(w, http.StatusBadRequest, "executor_kind must match the procedure runtime")
		return
	}
	if !validateRunSchema(w, manifest, "input_schema", request.Input) {
		return
	}
	var invocation connections.Invocation
	if usesConnection {
		operation, ok := a.connections.Lookup(request.VersionID, execution.Connection)
		if !ok {
			respondError(w, http.StatusConflict, "the Core operator has not configured this version's connection")
			return
		}
		invocation, err = operation.Prepare(request.Input)
		if err != nil {
			respondError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
	}
	record, created, err := a.store.RegisterRun(r.Context(), request, owner)
	if err != nil {
		runStoreError(w, "register run", err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
		if usesConnection {
			record, err = a.executeConnection(r.Context(), record, manifest, invocation, owner)
			if err != nil {
				runStoreError(w, "record Core execution", err)
				return
			}
		}
	}
	respond(w, status, record)
}

func (a api) executeConnection(ctx context.Context, record runlog.Record, manifest json.RawMessage, invocation connections.Invocation, owner *string) (runlog.Record, error) {
	deadline := time.Now().Add(10 * time.Second)
	if record.DeadlineAt.Before(deadline) {
		deadline = record.DeadlineAt
	}
	request, cancel := context.WithDeadline(ctx, deadline)
	output, err := invocation.Execute(request)
	cancel()
	if err == nil {
		err = procedure.ValidateRunValue(manifest, "output_schema", output)
	}
	result := runlog.Result{Status: runlog.Succeeded, Output: output}
	if err != nil {
		result = runlog.Result{Status: runlog.Failed, Error: &runlog.Error{
			Code: "connection_failed", Message: "the provider call failed or returned an unusable response",
		}}
	}
	// Complete the journal even if the CLI disconnected. This run is owned by Core.
	save, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer stop()
	if _, err := a.store.FinishRun(save, record.RunID, result, nil); err != nil {
		return runlog.Record{}, err
	}
	return a.store.Run(save, record.RunID, owner)
}

func (a api) finishRun(w http.ResponseWriter, r *http.Request) {
	var incoming struct {
		Status string          `json:"status"`
		Output json.RawMessage `json:"output"`
		Error  json.RawMessage `json:"error"`
	}
	if !decodeRequest(w, r, &incoming) {
		return
	}
	record, ok := a.loadRun(w, r)
	if !ok {
		return
	}
	if record.ExecutorKind != runlog.Local {
		respondError(w, http.StatusForbidden, "Core records the result for this execution")
		return
	}
	result := runlog.Result{Status: incoming.Status, Output: incoming.Output}
	if incoming.Error != nil {
		if err := jsonv2.Unmarshal(incoming.Error, &result.Error, jsonv2.RejectUnknownMembers(true)); err != nil {
			respondError(w, http.StatusBadRequest, "expected a valid run error object")
			return
		}
		if result.Error == nil {
			respondError(w, http.StatusUnprocessableEntity, "error must be an object or omitted")
			return
		}
	}
	if err := result.Validate(); err != nil {
		respondError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if result.Status == runlog.Succeeded {
		result.Output, ok = normalizeRunValue(w, result.Output)
		if !ok {
			return
		}
	}
	if record.FinishedAt != nil {
		if !record.MatchesResult(result) {
			runStoreError(w, "finish run", postgres.ErrRunConflict)
			return
		}
		respond(w, http.StatusOK, record)
		return
	}
	if result.Status == runlog.Succeeded && !a.checkRunSchema(w, r, record.VersionID, "output_schema", result.Output) {
		return
	}
	finished, err := a.store.FinishRun(r.Context(), record.RunID, result, agentOwner(r.Context()))
	if err != nil {
		runStoreError(w, "finish run", err)
		return
	}
	respond(w, http.StatusOK, finished)
}

func (a api) inspectRun(w http.ResponseWriter, r *http.Request) {
	if record, ok := a.loadRun(w, r); ok {
		respond(w, http.StatusOK, record)
	}
}

func (a api) loadRun(w http.ResponseWriter, r *http.Request) (runlog.Record, bool) {
	id := r.PathValue("id")
	if !procedure.ValidVersionID(id) {
		respondError(w, http.StatusBadRequest, "run ID must be a UUID")
		return runlog.Record{}, false
	}
	record, err := a.store.Run(r.Context(), id, agentOwner(r.Context()))
	if err != nil {
		runStoreError(w, "read run", err)
	}
	return record, err == nil
}

func (a api) checkRunSchema(w http.ResponseWriter, r *http.Request, versionID, schema string, canonical json.RawMessage) bool {
	manifest, err := a.store.VersionManifest(r.Context(), versionID, agentOwner(r.Context()))
	if err != nil {
		runStoreError(w, "read run version", err)
		return false
	}
	return validateRunSchema(w, manifest, schema, canonical)
}

func validateRunSchema(w http.ResponseWriter, manifest json.RawMessage, schema string, canonical json.RawMessage) bool {
	if err := procedure.ValidateRunValue(manifest, schema, canonical); err != nil {
		respondError(w, http.StatusUnprocessableEntity, err.Error())
		return false
	}
	return true
}

func normalizeRunValue(w http.ResponseWriter, value json.RawMessage) (json.RawMessage, bool) {
	canonical, err := procedure.CanonicalRunValue(value, runlog.MaxValueBytes)
	if err != nil {
		respondError(w, http.StatusUnprocessableEntity, err.Error())
		return nil, false
	}
	return canonical, true
}

func decodeRequest(w http.ResponseWriter, r *http.Request, request any) bool {
	return decodeRequestLimit(w, r, request, procedure.MaxBodyBytes, "request exceeds 8 MiB")
}

func decodeRequestLimit(w http.ResponseWriter, r *http.Request, request any, maxBytes int64, limitMessage string) bool {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBytes))
	var limit *http.MaxBytesError
	if errors.As(err, &limit) {
		respondError(w, http.StatusRequestEntityTooLarge, limitMessage)
		return false
	}
	if err != nil || jsonv2.Unmarshal(body, request, jsonv2.RejectUnknownMembers(true)) != nil {
		respondError(w, http.StatusBadRequest, "expected a valid JSON request")
		return false
	}
	return true
}

func runStoreError(w http.ResponseWriter, operation string, err error) {
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		respondError(w, http.StatusNotFound, "run or procedure version not found")
	case errors.Is(err, postgres.ErrRunConflict):
		respondError(w, http.StatusConflict, err.Error())
	default:
		internalError(w, operation, err)
	}
}
