package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"wrapeo/internal/procedure"
	"wrapeo/internal/runlog"
)

const notifyRuns = "SELECT pg_notify('wrapeo_run_jobs', '')"
const queueLease = "interval '30 seconds'"

var (
	ErrQueueFull        = errors.New("the server run queue is full")
	ErrQueueQuota       = errors.New("too many queued runs for this credential")
	ErrAttemptLost      = errors.New("the execution attempt is no longer active")
	ErrDeniedRun        = errors.New("procedure access was revoked before execution")
	ErrApprovalRequired = errors.New("this procedure version requires credential approval in Analytics")
	ErrMissingSecrets   = errors.New("procedure credentials require configuration in Analytics")
)

type Job struct {
	RunID          string          `json:"run_id"`
	VersionID      string          `json:"version_id"`
	AttemptID      string          `json:"attempt_id"`
	ContentDigest  string          `json:"content_digest"`
	Manifest       json.RawMessage `json:"manifest"`
	Source         string          `json:"source"`
	Input          json.RawMessage `json:"input"`
	TimeoutMS      int64           `json:"timeout_ms"`
	LeaseExpiresAt time.Time       `json:"lease_expires_at"`
}

const authorizeRun = `(r.agent_token_id IS NULL OR EXISTS (
 SELECT 1 FROM agent_tokens t WHERE t.id = r.agent_token_id
 AND t.revoked_at IS NULL AND t.expires_at > statement_timestamp() AND 'runs:execute' = ANY(t.scopes)
)) AND wrapeo_can_read_version_v1(p.protected, v.id, r.agent_token_id)`

func (s Store) Submission(ctx context.Context, slug string, request runlog.Submission, owner *string) (runlog.Record, error) {
	return findSubmission(ctx, s.DB, slug, request, owner)
}

type rowQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func findSubmission(ctx context.Context, db rowQuerier, slug string, request runlog.Submission, owner *string) (runlog.Record, error) {
	record, err := scanRun(db.QueryRow(ctx, `
  SELECT `+runColumns+` FROM runs r
  WHERE r.id = $1 AND r.agent_token_id IS NOT DISTINCT FROM $2::uuid AND EXISTS (
   SELECT 1 FROM procedure_versions v JOIN procedures p ON p.id = v.procedure_id
   WHERE v.id = r.version_id AND `+authorizeRun+`
  )`, request.RunID, owner))
	if err != nil {
		return record, err
	}
	var match bool
	err = db.QueryRow(ctx, `
  SELECT EXISTS (
   SELECT 1 FROM run_jobs j JOIN runs r ON r.id = j.run_id
   JOIN procedure_versions v ON v.id = r.version_id JOIN procedures p ON p.id = v.procedure_id
   WHERE r.id = $1 AND j.version_requested IS NOT DISTINCT FROM NULLIF($2, '')::uuid
   AND j.timeout_ms = $3 AND p.slug = $4
  )`, request.RunID, request.VersionID, request.TimeoutMS, slug).Scan(&match)
	if err == nil && (!match || !bytes.Equal(record.Input, request.Input)) {
		err = ErrRunConflict
	}
	return record, err
}

func (s Store) Enqueue(ctx context.Context, slug string, version string, request runlog.Submission, owner *string, operations []procedure.Operation) (runlog.Record, error) {
	var record runlog.Record
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		// Serialize the short admission transaction so concurrent requests cannot exceed the caps.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(8946273501750145)"); err != nil {
			return err
		}
		var err error
		record, err = findSubmission(ctx, tx, slug, request, owner)
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if len(operations) > 0 {
			if err := checkSecretSlots(ctx, tx, version, owner, operations); err != nil {
				return err
			}
		}
		var total, matching int
		if err := tx.QueryRow(ctx, `
   SELECT count(*), count(*) FILTER (WHERE COALESCE(t.secret_principal_id, t.id)
    IS NOT DISTINCT FROM (SELECT COALESCE(secret_principal_id,id) FROM agent_tokens WHERE id = $1))
   FROM run_jobs j JOIN runs r ON r.id = j.run_id LEFT JOIN agent_tokens t ON t.id = r.agent_token_id
   WHERE j.finished_at IS NULL AND r.status = 'queued'`, owner).Scan(&total, &matching); err != nil {
			return err
		}
		if matching >= 32 {
			return ErrQueueQuota
		}
		if total >= 512 {
			return ErrQueueFull
		}
		record, err = scanRun(tx.QueryRow(ctx, `
   INSERT INTO runs (id, version_id, executor_kind, status, input_json, queued_at, agent_token_id)
   SELECT $1, v.id, 'server', 'queued', $3, statement_timestamp(), $4
   FROM procedure_versions v JOIN procedures p ON p.id = v.procedure_id
   WHERE v.id = $2 AND p.slug = $5 AND wrapeo_can_read_version_v1(p.protected, v.id, $4)
   AND ($4::uuid IS NULL OR EXISTS(SELECT 1 FROM agent_tokens t WHERE t.id=$4 AND t.revoked_at IS NULL
       AND t.expires_at > statement_timestamp() AND 'runs:execute' = ANY(t.scopes)))
   ON CONFLICT (id) DO NOTHING RETURNING `+runColumns, request.RunID, version, request.Input, owner, slug))
		if errors.Is(err, pgx.ErrNoRows) {
			// Distinguish stale access from an unrelated existing ID without exposing that row.
			return pgx.ErrNoRows
		}
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO run_jobs (run_id, timeout_ms, version_requested)
      VALUES ($1,$2,NULLIF($3,'')::uuid)`, record.RunID, request.TimeoutMS, request.VersionID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, notifyRuns)
		return err
	})
	return record, err
}

func checkSecretSlots(ctx context.Context, tx pgx.Tx, version string, owner *string, operations []procedure.Operation) error {
	names := procedure.RequiredSecrets(operations)
	bindings := make([]string, len(names))
	for i, name := range names {
		bindings[i] = procedure.SecretBinding(operations, name)
	}
	var approved bool
	var missing []string
	err := tx.QueryRow(ctx, `
  SELECT EXISTS(SELECT 1 FROM procedure_secret_approvals a WHERE a.version_id=v.id),
     ARRAY(SELECT name FROM unnest($3::text[], $4::text[]) AS requested(name,binding) WHERE NOT EXISTS (
      SELECT 1 FROM procedure_secrets s JOIN agent_tokens t ON s.principal_id=t.secret_principal_id
      WHERE t.id=$2 AND s.procedure_id=v.procedure_id AND s.name=requested.name AND s.binding=requested.binding
     ))
  FROM procedure_versions v WHERE v.id=$1`, version, owner, names, bindings).Scan(&approved, &missing)
	if err != nil {
		return err
	}
	if !approved {
		return ErrApprovalRequired
	}
	if len(missing) > 0 {
		return fmt.Errorf("%w: %s", ErrMissingSecrets, missing[0])
	}
	return nil
}

func (s Store) Claim(ctx context.Context) (Job, error) {
	var job Job
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		// Bound concurrent claims per principal across Runner replicas.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(8946273501750146)"); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `
  WITH pick AS (
   SELECT j.run_id FROM run_jobs j JOIN runs queued ON queued.id=j.run_id
   LEFT JOIN agent_tokens t ON t.id=queued.agent_token_id
   WHERE j.finished_at IS NULL AND j.attempt_id IS NULL
   AND j.queue_deadline > statement_timestamp()
   AND (SELECT count(*) FROM run_jobs taken JOIN runs active ON active.id=taken.run_id
        LEFT JOIN agent_tokens a ON a.id=active.agent_token_id
        WHERE taken.finished_at IS NULL AND taken.lease_expires_at > statement_timestamp() AND taken.attempt_id IS NOT NULL
          AND COALESCE(a.secret_principal_id, a.id) IS NOT DISTINCT FROM COALESCE(t.secret_principal_id,t.id)) < 4
   ORDER BY j.enqueued_at, j.run_id LIMIT 1 FOR UPDATE OF j SKIP LOCKED
  ), claimed AS (
   UPDATE run_jobs j SET attempt_id=gen_random_uuid(), lease_expires_at=statement_timestamp()+`+queueLease+`
   FROM pick WHERE j.run_id=pick.run_id
   RETURNING j.run_id,j.attempt_id,j.lease_expires_at,j.timeout_ms
  )
  SELECT r.id,r.version_id,j.attempt_id,v.content_digest,v.manifest,v.source,r.input_json,j.timeout_ms,j.lease_expires_at
  FROM claimed j JOIN runs r ON r.id=j.run_id JOIN procedure_versions v ON v.id=r.version_id`).
			Scan(&job.RunID, &job.VersionID, &job.AttemptID, &job.ContentDigest, &job.Manifest, &job.Source, &job.Input, &job.TimeoutMS, &job.LeaseExpiresAt)
	})
	if err == nil {
		job.Manifest, err = procedure.ManifestForExport(job.Manifest)
	}
	return job, err
}

type attempt struct {
	timedOut  bool
	status    string
	valid     bool
	permitted bool
	manifest  json.RawMessage
	output    json.RawMessage
	failure   *runlog.Error
}

func lockAttempt(ctx context.Context, tx pgx.Tx, id, attemptID string) (attempt, error) {
	var row attempt
	err := tx.QueryRow(ctx, `
  SELECT r.status, COALESCE(j.lease_expires_at > statement_timestamp(),false)
      AND CASE WHEN r.status='queued' THEN j.queue_deadline > statement_timestamp()
               ELSE r.deadline_at > statement_timestamp() END,
      COALESCE(j.lease_expires_at > statement_timestamp() AND r.deadline_at <= statement_timestamp()
         AND r.deadline_at + interval '10 seconds' > statement_timestamp(), false),
      `+authorizeRun+`, v.manifest,r.output_json,r.error
  FROM run_jobs j JOIN runs r ON r.id=j.run_id JOIN procedure_versions v ON v.id=r.version_id
  JOIN procedures p ON p.id=v.procedure_id
  WHERE r.id=$1 AND j.attempt_id=$2 FOR UPDATE OF j,r`, id, attemptID).
		Scan(&row.status, &row.valid, &row.timedOut, &row.permitted, &row.manifest, &row.output, &row.failure)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrAttemptLost
	}
	return row, err
}

func (s Store) Start(ctx context.Context, id, attemptID string) (runlog.StartTiming, error) {
	var timing runlog.StartTiming
	var denied bool
	err := pgx.BeginTxFunc(ctx, s.DB, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		// Check deadlines and authorization in a fresh statement after securing
		// the rows. A wait for the attempt lock can outlast the original lease.
		var locked int
		err := tx.QueryRow(ctx, `
  SELECT 1 FROM run_jobs j JOIN runs r ON r.id=j.run_id
  WHERE r.id=$1 AND j.attempt_id=$2 AND j.finished_at IS NULL
  FOR UPDATE OF j, r`, id, attemptID).Scan(&locked)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrAttemptLost
		}
		if err != nil {
			return err
		}

		var state string
		var permitted bool
		var deadline *time.Time
		err = tx.QueryRow(ctx, `
  WITH candidate AS MATERIALIZED (
   SELECT r.id, r.status, r.deadline_at, j.lease_expires_at, j.timeout_ms, `+authorizeRun+` AS permitted
   FROM run_jobs j JOIN runs r ON r.id=j.run_id JOIN procedure_versions v ON v.id=r.version_id
   JOIN procedures p ON p.id=v.procedure_id
   WHERE r.id=$1 AND j.attempt_id=$2 AND j.lease_expires_at > statement_timestamp() AND (
       (r.status='queued' AND j.queue_deadline > statement_timestamp()) OR
       (r.status='running' AND r.deadline_at > statement_timestamp())
   )
  ), started AS (
   UPDATE runs r SET status='running', started_at=statement_timestamp(),
     deadline_at=statement_timestamp()+c.timeout_ms*interval '1 millisecond'
   FROM candidate c WHERE r.id=c.id AND c.status='queued' AND c.permitted
   RETURNING r.id, r.deadline_at
  ), renewed AS (
   UPDATE run_jobs j SET lease_expires_at=statement_timestamp()+`+queueLease+`
   FROM started s WHERE j.run_id=s.id RETURNING j.lease_expires_at
  )
  SELECT c.status, c.permitted, COALESCE(s.deadline_at,c.deadline_at),
         COALESCE(n.lease_expires_at,c.lease_expires_at), statement_timestamp()
  FROM candidate c LEFT JOIN started s ON true LEFT JOIN renewed n ON true`, id, attemptID).
			Scan(&state, &permitted, &deadline, &timing.LeaseExpiresAt, &timing.SampledAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrAttemptLost
		}
		if err != nil {
			return err
		}
		if !permitted {
			if state == runlog.Running {
				return ErrDeniedRun
			}
			denied = true
			return saveOutcome(ctx, tx, id, runlog.Result{Status: runlog.Failed, Error: &runlog.Error{Code: "access_revoked", Message: ErrDeniedRun.Error()}})
		}
		timing.DeadlineAt = *deadline
		return nil
	})
	if err == nil && denied {
		err = ErrDeniedRun
	}
	return timing, err
}

func (s Store) Heartbeat(ctx context.Context, id, attemptID string) error {
	tag, err := s.DB.Exec(ctx, `
  UPDATE run_jobs j SET lease_expires_at=statement_timestamp()+`+queueLease+`
  FROM runs r JOIN procedure_versions v ON v.id=r.version_id JOIN procedures p ON p.id=v.procedure_id
  WHERE r.id=j.run_id AND r.id=$1 AND j.attempt_id=$2 AND j.finished_at IS NULL AND r.status='running'
  AND r.deadline_at + interval '10 seconds' > statement_timestamp() AND j.lease_expires_at > statement_timestamp() AND `+authorizeRun, id, attemptID)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrAttemptLost
	}
	return err
}

func (s Store) Finish(ctx context.Context, id, attemptID string, result runlog.Result) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		row, err := lockAttempt(ctx, tx, id, attemptID)
		if err != nil {
			return err
		}
		if result.Status == runlog.Succeeded && procedure.ValidateRunValue(row.manifest, "output_schema", result.Output) != nil {
			result = runlog.Result{Status: runlog.Failed, Error: &runlog.Error{Code: "invalid_output", Message: "the result does not match the output schema"}}
		}
		if row.status != runlog.Running {
			existing := runlog.Record{Result: runlog.Result{Status: row.status, Output: row.output, Error: row.failure}, FinishedAt: new(time.Time)}
			if row.status != runlog.Queued && existing.MatchesResult(result) {
				return nil
			}
			return ErrAttemptLost
		}
		canReportTimeout := row.timedOut && result.Status == runlog.Failed && result.Error.Code == "timeout"
		if (!row.valid && !canReportTimeout) || !row.permitted {
			return ErrAttemptLost
		}
		return saveOutcome(ctx, tx, id, result)
	})
}

func saveOutcome(ctx context.Context, tx pgx.Tx, id string, result runlog.Result) error {
	if _, err := tx.Exec(ctx, `UPDATE runs SET status=$2,output_json=$3,error=$4,finished_at=statement_timestamp() WHERE id=$1`,
		id, result.Status, result.Output, result.Error); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE run_jobs SET finished_at=statement_timestamp(),lease_expires_at=NULL WHERE run_id=$1`, id); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, notifyRuns)
	return err
}

func (s Store) Recover(ctx context.Context) (int64, error) {
	var expired int64
	err := s.DB.QueryRow(ctx, `
  WITH expired AS (
   SELECT j.run_id, r.status, r.status='queued' AND j.queue_deadline > statement_timestamp() AS recover
   FROM run_jobs j JOIN runs r ON r.id=j.run_id WHERE j.finished_at IS NULL AND
   ((r.status='queued' AND j.queue_deadline <= statement_timestamp()) OR j.lease_expires_at <= statement_timestamp()
    OR (r.status='running' AND r.deadline_at + interval '10 seconds' <= statement_timestamp()))
   ORDER BY j.enqueued_at LIMIT 100 FOR UPDATE OF j,r SKIP LOCKED
  ), jobs AS (
   UPDATE run_jobs j SET lease_expires_at=NULL, attempt_id=CASE WHEN e.recover THEN NULL ELSE j.attempt_id END,
    finished_at=CASE WHEN e.recover THEN NULL ELSE statement_timestamp() END
   FROM expired e WHERE j.run_id=e.run_id RETURNING j.run_id
  ), runs_done AS (
   UPDATE runs r SET status=CASE WHEN e.status='queued' THEN 'failed' ELSE 'unknown' END,
    error=CASE WHEN e.status='queued' THEN '{"code":"queue_expired","message":"the run expired before execution"}'::jsonb
      ELSE '{"code":"execution_unconfirmed","message":"no result was received from Runner"}'::jsonb END,
    finished_at=statement_timestamp()
   FROM expired e WHERE r.id=e.run_id AND NOT e.recover
  )
  SELECT count(*), CASE WHEN count(*) > 0 THEN pg_notify('wrapeo_run_jobs','') ELSE NULL END FROM expired`).Scan(&expired, nil)
	return expired, err
}

func (s Store) AttemptContext(ctx context.Context, id, attemptID string, wantSecret bool) (manifest json.RawMessage, procedureID string, principal *string, deadline time.Time, err error) {
	err = s.DB.QueryRow(ctx, `
  UPDATE run_jobs j SET request_count=request_count+1
  FROM runs r
  JOIN procedure_versions v ON v.id=r.version_id JOIN procedures p ON p.id=v.procedure_id
  LEFT JOIN agent_tokens t ON t.id=r.agent_token_id
  WHERE r.id=j.run_id AND r.id=$1 AND j.attempt_id=$2 AND j.request_count<32 AND r.status='running' AND j.finished_at IS NULL
  AND j.lease_expires_at > statement_timestamp() AND r.deadline_at > statement_timestamp() AND `+authorizeRun+`
  AND (NOT $3 OR (t.secret_principal_id IS NOT NULL AND v.uses_credentials AND EXISTS (
    SELECT 1 FROM procedure_secret_approvals a WHERE a.version_id=v.id
  ))) RETURNING v.manifest,p.id,t.secret_principal_id,r.deadline_at`, id, attemptID, wantSecret).Scan(&manifest, &procedureID, &principal, &deadline)
	return
}

type QueueSnapshot struct {
	Queued            int64
	Running           int64
	OldestWaitSeconds int64
}

func (s Store) QueueSnapshot(ctx context.Context) (QueueSnapshot, error) {
	var snapshot QueueSnapshot
	err := s.DB.QueryRow(ctx, `
  SELECT count(*) FILTER(WHERE r.status='queued'),count(*) FILTER(WHERE r.status='running'),
         COALESCE(EXTRACT(epoch FROM statement_timestamp()-min(j.enqueued_at) FILTER(WHERE r.status='queued'))::bigint,0)
  FROM run_jobs j JOIN runs r ON r.id=j.run_id WHERE j.finished_at IS NULL
 `).Scan(&snapshot.Queued, &snapshot.Running, &snapshot.OldestWaitSeconds)
	return snapshot, err
}
