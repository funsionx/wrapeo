package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"

	"wrapeo/internal/procedure"
	"wrapeo/internal/runlog"
	"wrapeo/packages/core/internal/postgres"
)

type runWake struct {
	mu    sync.Mutex
	event chan struct{}
}

func (q *runWake) subscribe() <-chan struct{} {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.event == nil {
		q.event = make(chan struct{})
	}
	return q.event
}

func (q *runWake) notify() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.event != nil {
		close(q.event)
		q.event = nil
	}
}

func (q *runWake) listen(ctx context.Context, store postgres.Store) {
	for ctx.Err() == nil {
		func() {
			conn, err := pgx.ConnectConfig(ctx, store.DB.Config().ConnConfig.Copy())
			if err != nil {
				return
			}
			defer conn.Close(context.Background())
			if _, err := conn.Exec(ctx, "LISTEN wrapeo_run_jobs"); err != nil {
				return
			}
			q.notify()
			for ctx.Err() == nil {
				if _, err := conn.WaitForNotification(ctx); err != nil {
					return
				}
				q.notify()
			}
		}()
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

func recoverRuns(ctx context.Context, store postgres.Store) {
	meter := otel.Meter("wrapeo")
	queued, _ := meter.Int64Gauge("wrapeo.queue.queued")
	running, _ := meter.Int64Gauge("wrapeo.queue.running")
	oldest, _ := meter.Int64Gauge("wrapeo.queue.oldest_wait", metric.WithUnit("s"))
	expired, _ := meter.Int64Counter("wrapeo.queue.expirations")
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		probe, cancel := context.WithTimeout(ctx, 3*time.Second)
		recovered, err := store.Recover(probe)
		if err != nil && probe.Err() == nil {
			log.Print("server queue recovery failed")
		}
		if recovered > 0 {
			expired.Add(probe, recovered)
		}
		if snapshot, err := store.QueueSnapshot(probe); err == nil {
			queued.Record(probe, snapshot.Queued)
			running.Record(probe, snapshot.Running)
			oldest.Record(probe, snapshot.OldestWaitSeconds)
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (a api) submitRun(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if !procedure.ValidSlug(slug) {
		respondError(w, http.StatusBadRequest, "invalid procedure slug")
		return
	}
	var request runlog.Submission
	if !decodeRequest(w, r, &request) {
		return
	}
	var id pgtype.UUID
	if !procedure.ValidVersionID(request.RunID) || (request.VersionID != "" && (!procedure.ValidVersionID(request.VersionID) || id.Scan(request.VersionID) != nil)) {
		respondError(w, http.StatusBadRequest, "expected run_id and optional version_id UUIDs")
		return
	}
	if request.TimeoutMS == 0 {
		request.TimeoutMS = runlog.DefaultTimeout.Milliseconds()
	}
	if request.TimeoutMS < 1 || request.TimeoutMS > runlog.MaxTimeoutMS {
		respondError(w, http.StatusBadRequest, "timeout_ms must be between 1 and 300000")
		return
	}
	var ok bool
	request.Input, ok = normalizeRunValue(w, request.Input)
	if !ok {
		return
	}
	owner := agentOwner(r.Context())
	record, err := a.store.Submission(r.Context(), slug, request, owner)
	if err == nil {
		respond(w, http.StatusAccepted, record)
		return
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		runStoreError(w, "read queued run", err)
		return
	}
	if a.wake == nil {
		respondError(w, http.StatusServiceUnavailable, "server execution requires a configured Runner")
		return
	}
	version, err := a.store.Export(r.Context(), slug, id, owner)
	if err != nil {
		runStoreError(w, "resolve version for run", err)
		return
	}
	execution, err := procedure.ParseExecution(version.Manifest)
	if err != nil {
		internalError(w, "read procedure runtime", err)
		return
	}
	if execution.Runtime != procedure.RuntimeNode {
		respondError(w, http.StatusUnprocessableEntity, "this runtime has retired; publish a Node.js procedure version")
		return
	}
	if len(execution.RequiredEnv) != 0 {
		respondError(w, http.StatusUnprocessableEntity, "migrate required_env to approved procedure operations: "+strings.Join(execution.RequiredEnv, ", "))
		return
	}
	ops, err := procedure.ParseOperations(version.Manifest)
	if err != nil {
		respondError(w, http.StatusUnprocessableEntity, "this version has an invalid operation declaration")
		return
	}
	if len(ops) > 0 && (owner == nil || a.secretBox == nil) {
		respondError(w, http.StatusConflict, "credentialed procedures require a granted agent token and configured secrets")
		return
	}
	if !validateRunSchema(w, version.Manifest, "input_schema", request.Input) {
		return
	}
	record, err = a.store.Enqueue(r.Context(), slug, version.VersionID, request, owner, ops)
	switch {
	case errors.Is(err, postgres.ErrQueueFull):
		w.Header().Set("Retry-After", "5")
		respondError(w, http.StatusServiceUnavailable, err.Error())
	case errors.Is(err, postgres.ErrQueueQuota):
		w.Header().Set("Retry-After", "5")
		respondError(w, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, postgres.ErrApprovalRequired), errors.Is(err, postgres.ErrMissingSecrets):
		respondError(w, http.StatusConflict, err.Error())
	case err != nil:
		runStoreError(w, "enqueue run", err)
	default:
		a.wake.notify()
		respond(w, http.StatusAccepted, record)
	}
}

func (a api) workerHandler(token string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /internal/runner/readyz", a.workerReady)
	mux.HandleFunc("POST /internal/runner/claim", a.claimRun)
	mux.HandleFunc("POST /internal/runner/{id}/start", a.startRun)
	mux.HandleFunc("POST /internal/runner/{id}/heartbeat", a.heartbeatRun)
	mux.HandleFunc("POST /internal/runner/{id}/finish", a.finishServerRun)
	mux.HandleFunc("POST /internal/runner/{id}/request", a.brokerRequest)
	hash := sha256.Sum256([]byte(token))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		scheme, value, ok := strings.Cut(r.Header.Get("Authorization"), " ")
		provided := sha256.Sum256([]byte(value))
		if token == "" || !ok || !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare(provided[:], hash[:]) != 1 {
			rejectCredential(w)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func (a api) workerReady(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), time.Second)
	defer cancel()
	if err := a.store.DB.Ping(ctx); err != nil {
		respondError(w, http.StatusServiceUnavailable, "Runner queue is unavailable")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a api) claimRun(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	for {
		wake := a.wake.subscribe()
		job, err := a.store.Claim(ctx)
		if err == nil {
			respond(w, http.StatusOK, job)
			return
		}
		if ctx.Err() != nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			internalError(w, "claim run", err)
			return
		}
		select {
		case <-wake:
		case <-ctx.Done():
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
}

type workerAttempt struct {
	AttemptID string         `json:"attempt_id"`
	Result    *runlog.Result `json:"result,omitempty"`
}

func decodeAttempt(w http.ResponseWriter, r *http.Request) (workerAttempt, bool) {
	var request workerAttempt
	if !decodeRequest(w, r, &request) {
		return request, false
	}
	return request, validAttempt(w, r.PathValue("id"), request.AttemptID)
}

func validAttempt(w http.ResponseWriter, id, attemptID string) bool {
	if !procedure.ValidVersionID(id) || !procedure.ValidVersionID(attemptID) {
		respondError(w, http.StatusBadRequest, "expected run and attempt UUIDs")
		return false
	}
	return true
}

func (a api) startRun(w http.ResponseWriter, r *http.Request) {
	if request, ok := decodeAttempt(w, r); ok {
		timing, err := a.store.Start(r.Context(), r.PathValue("id"), request.AttemptID)
		if err == nil {
			w.Header().Set(runlog.StartDeadlineHeader, timing.DeadlineAt.UTC().Format(time.RFC3339Nano))
			w.Header().Set(runlog.StartLeaseHeader, timing.LeaseExpiresAt.UTC().Format(time.RFC3339Nano))
			w.Header().Set(runlog.StartSampleHeader, timing.SampledAt.UTC().Format(time.RFC3339Nano))
		}
		workerOutcome(w, err)
	}
}

func (a api) heartbeatRun(w http.ResponseWriter, r *http.Request) {
	if request, ok := decodeAttempt(w, r); ok {
		workerOutcome(w, a.store.Heartbeat(r.Context(), r.PathValue("id"), request.AttemptID))
	}
}

func (a api) finishServerRun(w http.ResponseWriter, r *http.Request) {
	request, ok := decodeAttempt(w, r)
	if !ok {
		return
	}
	if request.Result == nil || request.Result.Validate() != nil {
		respondError(w, http.StatusUnprocessableEntity, "expected a valid terminal result")
		return
	}
	if request.Result.Status == runlog.Succeeded {
		request.Result.Output, ok = normalizeRunValue(w, request.Result.Output)
		if !ok {
			return
		}
	}
	workerOutcome(w, a.store.Finish(r.Context(), r.PathValue("id"), request.AttemptID, *request.Result))
}

func workerOutcome(w http.ResponseWriter, err error) {
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, postgres.ErrDeniedRun):
		respondError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, postgres.ErrAttemptLost):
		respondError(w, http.StatusConflict, err.Error())
	default:
		internalError(w, "record worker attempt", err)
	}
}
