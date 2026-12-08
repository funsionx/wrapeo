package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"wrapeo/internal/runlog"
)

func TestServerExecutionAndProcedureCredentials(t *testing.T) {
	databaseURL := os.Getenv("WRAPEO_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set WRAPEO_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	const manager = "server-execution-test-manager"
	const worker = "test-worker-token-long-enough-to-use-in-tests"
	const canary = "credential-token-canary"
	bins := build(t)
	dsn := testSchema(t, databaseURL)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	workerAddr := listener.Addr().String()
	_ = listener.Close()
	key := filepath.Join(t.TempDir(), "secret-key")
	if err := os.WriteFile(key, []byte(strings.Repeat("6a", 32)), 0600); err != nil {
		t.Fatal(err)
	}
	db, err := pgx.Connect(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(context.Background())
	seedPreRunnerSchema(t, db)

	core, _ := bins.startCore(t, dsn, "WRAPEO_LEGACY_EXECUTION=", "WRAPEO_AGENT_ADMIN_TOKEN="+manager,
		"WRAPEO_RUNNER_TOKEN="+worker, "WRAPEO_RUNNER_LISTEN_ADDR="+workerAddr, "WRAPEO_SECRET_KEY_FILE="+key)
	runner := "http://" + workerAddr + "/internal/runner"
	requireResponse(t, http.MethodGet, runner+"/readyz", "", nil, http.StatusUnauthorized)
	requireResponse(t, http.MethodGet, runner+"/readyz", "invalid-worker-token", nil, http.StatusUnauthorized)
	requireResponse(t, http.MethodGet, runner+"/readyz", worker, nil, http.StatusNoContent)
	requireResponse(t, http.MethodGet, core+"/internal/runner/readyz", worker, nil, http.StatusUnauthorized)
	manifest := `{"format_version":1,"slug":"account-summary","description":"Account example","runtime":"node26-esm",
  "input_schema":{"type":"object"},"output_schema":{"type":"object"},
  "operations":[{"name":"summary","url":"https://api.example.com/summary","secret":"$ACCOUNT_TOKEN","fields":["count"]}]}`
	access := "/v1/auth/procedures/account-summary/access"
	version := decode[receipt](t, bins.cliOutput(t, core, writePackage(t, manifest, "export const run = (input, ctx) => ctx.request('summary', input);"), "publish", "."))
	requireResponse(t, http.MethodPost, core+"/v1/admin/procedures/account-summary/secrets/approve", manager,
		fmt.Appendf(nil, `{"version_id":%q}`, version.VersionID), http.StatusNoContent)
	type agent struct {
		Token      string
		Credential struct{ ID string }
	}
	newAgent := func(name string) agent {
		return decode[agent](t, requireResponse(t, http.MethodPost, core+"/v1/auth/agent-tokens", manager,
			fmt.Appendf(nil, `{"name":%q,"scopes":["catalog:read","runs:execute"],"ttl_days":1}`, name), http.StatusCreated))
	}
	first := newAgent("First")
	second := newAgent("Second")
	grant := func(agent agent) string { return core + access + "/" + version.VersionID + "/" + agent.Credential.ID }
	invitationEndpoint := core + "/v1/admin/secret-invitations"
	targetedInvite := fmt.Appendf(nil, `{"agent_token_id":%q,"procedure_slug":"account-summary"}`, first.Credential.ID)
	requireResponse(t, http.MethodPost, invitationEndpoint, manager, targetedInvite, http.StatusForbidden)
	const sessionPath = "/v1/secret-sessions/procedures/account-summary"
	type invitationReceipt struct {
		Invitation string
		VersionID  string `json:"version_id"`
	}
	general := decode[invitationReceipt](t, requireResponse(t, http.MethodPost, invitationEndpoint, manager,
		fmt.Appendf(nil, `{"agent_token_id":%q}`, second.Credential.ID), http.StatusCreated))
	generalSession := decode[struct{ Session string }](t, requireResponse(t, http.MethodPost, core+"/v1/secret-sessions", "",
		fmt.Appendf(nil, `{"invitation":%q}`, general.Invitation), http.StatusCreated))
	requireResponse(t, http.MethodGet, core+sessionPath, generalSession.Session, nil, http.StatusNotFound)
	requireResponse(t, http.MethodPut, grant(first), manager, nil, http.StatusNoContent)
	requireResponse(t, http.MethodPut, grant(second), manager, nil, http.StatusNoContent)
	requireResponse(t, http.MethodGet, core+sessionPath, generalSession.Session, nil, http.StatusOK)
	invitation := decode[invitationReceipt](t, requireResponse(t, http.MethodPost, invitationEndpoint, manager,
		targetedInvite, http.StatusCreated))
	if invitation.VersionID != version.VersionID {
		t.Fatalf("expected the checked version in the invitation, got %q", invitation.VersionID)
	}
	invite := fmt.Appendf(nil, `{"invitation":%q}`, invitation.Invitation)
	session := decode[struct{ Session string }](t, requireResponse(t, http.MethodPost, core+"/v1/secret-sessions", "", invite, http.StatusCreated))
	requireResponse(t, http.MethodPost, core+"/v1/secret-sessions", "", invite, http.StatusUnauthorized)
	secretPath := core + sessionPath + "/secrets/ACCOUNT_TOKEN?version_id=" + version.VersionID
	setSecret := fmt.Appendf(nil, `{"value":%q}`, canary)
	requireResponse(t, http.MethodPut, secretPath, first.Token, setSecret, http.StatusUnauthorized)
	requireResponse(t, http.MethodPut, secretPath, session.Session, setSecret, http.StatusNoContent)
	requireResponse(t, http.MethodGet, core+"/v1/runs/827597d8-337a-4a21-8c56-0c16ce2e495f", session.Session, nil, http.StatusUnauthorized)
	metadata := requireResponse(t, http.MethodGet, core+sessionPath, session.Session, nil, http.StatusOK)
	if !bytes.Contains(metadata, []byte(`"configured":true`)) || bytes.Contains(metadata, []byte(canary)) {
		t.Fatal("unsafe or incorrect metadata")
	}
	var cipher []byte
	if err := db.QueryRow(context.Background(), "SELECT ciphertext FROM procedure_secrets").Scan(&cipher); err != nil || bytes.Contains(cipher, []byte(canary)) {
		t.Fatalf("credential was not stored as ciphertext: %v", err)
	}

	submit := core + "/v1/procedures/account-summary/runs"
	const id = "827597d8-337a-4a21-8c56-0c16ce2e495f"
	body := fmt.Appendf(nil, `{"run_id":%q,"input":{},"timeout_ms":15000}`, id)
	requireResponse(t, http.MethodPost, submit, second.Token, body, http.StatusConflict)
	queued := decode[runlog.Record](t, requireResponse(t, http.MethodPost, submit, first.Token, body, http.StatusAccepted))
	if queued.Status != runlog.Queued || queued.VersionID != version.VersionID || !queued.StartedAt.IsZero() {
		t.Fatalf("queued run: %+v", queued)
	}
	requireResponse(t, http.MethodPost, submit, first.Token, body, http.StatusAccepted)
	requireResponse(t, http.MethodPost, submit, first.Token, bytes.Replace(body, []byte("15000"), []byte("14000"), 1), http.StatusConflict)
	requireResponse(t, http.MethodPost, core+"/internal/runner/claim", worker, nil, http.StatusUnauthorized)
	requireResponse(t, http.MethodPost, core+"/v1/runs", first.Token, body, http.StatusGone)
	type job struct {
		ID      string `json:"run_id"`
		Attempt string `json:"attempt_id"`
	}
	claim := func() job {
		raw := requireResponse(t, http.MethodPost, runner+"/claim", worker, []byte("{}"), http.StatusOK)
		if bytes.Contains(raw, []byte(canary)) {
			t.Fatal("secret in Runner claim")
		}
		return decode[job](t, raw)
	}
	start := func(runID, attemptID string) (int, runlog.StartTiming, error) {
		body := fmt.Appendf(nil, `{"attempt_id":%q}`, attemptID)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, runner+"/"+runID+"/start", bytes.NewReader(body))
		if err != nil {
			return 0, runlog.StartTiming{}, err
		}
		req.Header.Set("Authorization", "Bearer "+worker)
		req.Header.Set("Content-Type", "application/json")
		response, err := http.DefaultClient.Do(req)
		if err != nil {
			return 0, runlog.StartTiming{}, err
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusNoContent {
			return response.StatusCode, runlog.StartTiming{}, nil
		}
		deadline, err := time.Parse(time.RFC3339Nano, response.Header.Get(runlog.StartDeadlineHeader))
		if err != nil {
			return response.StatusCode, runlog.StartTiming{}, err
		}
		lease, err := time.Parse(time.RFC3339Nano, response.Header.Get(runlog.StartLeaseHeader))
		if err != nil {
			return response.StatusCode, runlog.StartTiming{}, err
		}
		sample, err := time.Parse(time.RFC3339Nano, response.Header.Get(runlog.StartSampleHeader))
		return response.StatusCode, runlog.StartTiming{DeadlineAt: deadline, LeaseExpiresAt: lease, SampledAt: sample}, err
	}
	assertStart := func(runID, attemptID string, expectedStatus int) runlog.StartTiming {
		t.Helper()
		status, timing, err := start(runID, attemptID)
		if err != nil || status != expectedStatus {
			t.Fatalf("start for %s returned HTTP %d: %v", runID, status, err)
		}
		return timing
	}

	firstClaim := claim()
	if firstClaim.ID != id || firstClaim.Attempt == "" {
		t.Fatalf("wrong job: %+v", firstClaim)
	}
	timing := assertStart(id, firstClaim.Attempt, http.StatusNoContent)
	replayed := assertStart(id, firstClaim.Attempt, http.StatusNoContent)
	assertStart(id, "6b5994ac-6bc1-447c-894c-9a9b814f1010", http.StatusConflict)
	var persisted runlog.StartTiming
	if err := db.QueryRow(t.Context(), `SELECT r.deadline_at,j.lease_expires_at,r.started_at FROM runs r
		JOIN run_jobs j ON j.run_id=r.id WHERE r.id=$1`, id).Scan(&persisted.DeadlineAt, &persisted.LeaseExpiresAt, &persisted.SampledAt); err != nil {
		t.Fatal(err)
	}
	if !timing.SampledAt.Equal(persisted.SampledAt) || replayed.SampledAt.Before(timing.SampledAt) {
		t.Fatalf("unexpected start clock samples: start %s, replay %s, persisted start %s",
			timing.SampledAt, replayed.SampledAt, persisted.SampledAt)
	}
	for _, actual := range []runlog.StartTiming{timing, replayed} {
		if !actual.DeadlineAt.Equal(persisted.DeadlineAt) || !actual.LeaseExpiresAt.Equal(persisted.LeaseExpiresAt) {
			t.Fatalf("start timing = %+v, persisted %+v", actual, persisted)
		}
	}
	requireResponse(t, http.MethodPost, runner+"/"+id+"/heartbeat", worker, fmt.Appendf(nil, `{"attempt_id":%q}`, firstClaim.Attempt), http.StatusNoContent)
	requireResponse(t, http.MethodPost, runner+"/"+id+"/request", worker, fmt.Appendf(nil, `{"attempt_id":%q,"operation":"unapproved"}`, firstClaim.Attempt), http.StatusForbidden)
	finish := fmt.Appendf(nil, `{"attempt_id":%q,"result":{"status":"succeeded","output":{"count":3}}}`, firstClaim.Attempt)
	requireResponse(t, http.MethodPost, runner+"/"+id+"/finish", worker, finish, http.StatusNoContent)
	requireResponse(t, http.MethodPost, runner+"/"+id+"/finish", worker, finish, http.StatusNoContent)
	final := decode[runlog.Record](t, requireResponse(t, http.MethodGet, core+"/v1/runs/"+id, first.Token, nil, http.StatusOK))
	if final.Status != runlog.Succeeded || string(final.Output) != `{"count":3}` {
		t.Fatalf("unexpected run outcome: %+v", final)
	}
	candidateManifest := strings.Replace(manifest, "/summary\"", "/candidate-summary\"", 1)
	candidate := decode[receipt](t, bins.cliOutput(t, core, writePackage(t, candidateManifest, "export const run = (input, ctx) => ctx.request('summary', input);"), "publish", ".", "--parent", version.VersionID))
	candidateInvite := fmt.Appendf(nil, `{"agent_token_id":%q,"procedure_slug":"account-summary","version_id":%q}`,
		first.Credential.ID, candidate.VersionID)
	requireResponse(t, http.MethodPost, invitationEndpoint, manager, candidateInvite, http.StatusForbidden)
	requireResponse(t, http.MethodPost, core+"/v1/admin/procedures/account-summary/secrets/approve", manager,
		fmt.Appendf(nil, `{"version_id":%q}`, candidate.VersionID), http.StatusNoContent)
	requireResponse(t, http.MethodPut, core+access+"/"+candidate.VersionID+"/"+first.Credential.ID, manager, nil, http.StatusNoContent)
	pinned := decode[invitationReceipt](t, requireResponse(t, http.MethodPost, invitationEndpoint, manager, candidateInvite, http.StatusCreated))
	if pinned.VersionID != candidate.VersionID {
		t.Fatalf("expected the candidate in the invitation, got %q", pinned.VersionID)
	}
	candidatePath := core + sessionPath + "/secrets/ACCOUNT_TOKEN?version_id=" + candidate.VersionID
	requireResponse(t, http.MethodPut, candidatePath, session.Session, setSecret, http.StatusConflict)
	candidateMeta := requireResponse(t, http.MethodGet, core+sessionPath+"?version_id="+candidate.VersionID, session.Session, nil, http.StatusOK)
	if !bytes.Contains(candidateMeta, []byte(`"configured":false`)) {
		t.Fatal("new destination inherited credentials")
	}
	requireResponse(t, http.MethodPut, candidatePath+"&allow_inactive=true", session.Session, setSecret, http.StatusNoContent)
	candidateMeta = requireResponse(t, http.MethodGet, core+sessionPath+"?version_id="+candidate.VersionID, session.Session, nil, http.StatusOK)
	if !bytes.Contains(candidateMeta, []byte(`"configured":true`)) {
		t.Fatal("could not configure inactive candidate")
	}

	const revokedID = "776d1327-8732-49e9-960c-3a4cf4ae4d7d"
	requireResponse(t, http.MethodPost, submit, first.Token, bytes.Replace(body, []byte(id), []byte(revokedID), 1), http.StatusAccepted)
	revoked := claim()
	const runningRevokedID = "719671e3-48ae-469b-8b2f-70062c5a02cd"
	requireResponse(t, http.MethodPost, submit, first.Token, bytes.Replace(body, []byte(id), []byte(runningRevokedID), 1), http.StatusAccepted)
	runningRevoked := claim()
	revokedTiming := assertStart(runningRevoked.ID, runningRevoked.Attempt, http.StatusNoContent)
	requireResponse(t, http.MethodDelete, grant(first), manager, nil, http.StatusNoContent)
	assertStart(runningRevoked.ID, runningRevoked.Attempt, http.StatusForbidden)
	var runningStatus string
	var unchangedLease time.Time
	err = db.QueryRow(t.Context(), `SELECT r.status,j.lease_expires_at FROM runs r
		JOIN run_jobs j ON j.run_id=r.id WHERE r.id=$1`, runningRevokedID).Scan(&runningStatus, &unchangedLease)
	if err != nil || runningStatus != runlog.Running || !unchangedLease.Equal(revokedTiming.LeaseExpiresAt) {
		t.Fatalf("revoked replay changed the running attempt: %s %s (%v)", runningStatus, unchangedLease, err)
	}
	requireResponse(t, http.MethodPost, runner+"/"+revoked.ID+"/start", worker, fmt.Appendf(nil, `{"attempt_id":%q}`, revoked.Attempt), http.StatusForbidden)
	requireResponse(t, http.MethodGet, core+"/v1/runs/"+revoked.ID, first.Token, nil, http.StatusNotFound)
	requireResponse(t, http.MethodPut, secretPath, session.Session, setSecret, http.StatusNotFound)

	publicManifest := `{"format_version":1,"slug":"server-hello","description":"Run without Node on the client","runtime":"node26-esm","input_schema":true,"output_schema":true}`
	dir := writePackage(t, publicManifest, "export const run = (input) => input + 1;")
	bins.cliOutput(t, core, dir, "publish", ".")
	command := stage3CLI(t, bins, core, "run", "server-hello", "--input", "41")
	command.Env = append(command.Env, "WRAPEO_LEGACY_EXECUTION=", "PATH="+t.TempDir())
	type cliResult struct {
		data []byte
		err  error
	}
	finished := make(chan cliResult, 1)
	go func() {
		data, err := command.CombinedOutput()
		finished <- cliResult{data, err}
	}()
	cliJob := claim()
	requireResponse(t, http.MethodPost, runner+"/"+cliJob.ID+"/start", worker, fmt.Appendf(nil, `{"attempt_id":%q}`, cliJob.Attempt), http.StatusNoContent)
	requireResponse(t, http.MethodPost, runner+"/"+cliJob.ID+"/finish", worker, fmt.Appendf(nil, `{"attempt_id":%q,"result":{"status":"succeeded","output":42}}`, cliJob.Attempt), http.StatusNoContent)
	select {
	case output := <-finished:
		if output.err != nil {
			t.Fatalf("thin CLI: %v: %s", output.err, output.data)
		}
		result := decode[runlog.Record](t, output.data)
		if result.ExecutorKind != runlog.Server || result.RunID != cliJob.ID || string(result.Output) != "42" {
			t.Fatalf("thin CLI result: %+v", result)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("thin CLI did not receive its result")
	}

	const expiringID = "a2d0bfa1-4331-401a-948d-c70c959f5948"
	publicSubmit := core + "/v1/procedures/server-hello/runs"
	requireResponse(t, http.MethodPost, publicSubmit, token, fmt.Appendf(nil, `{"run_id":%q,"input":1}`, expiringID), http.StatusAccepted)
	expiring := claim()
	var expires time.Time
	err = db.QueryRow(t.Context(), `UPDATE run_jobs SET lease_expires_at=statement_timestamp()+interval '1 second'
		WHERE run_id=$1 RETURNING lease_expires_at`, expiringID).Scan(&expires)
	if err != nil {
		t.Fatal(err)
	}
	lock, err := db.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback(t.Context())
	var lockPID int
	if err := lock.QueryRow(t.Context(), "SELECT pg_backend_pid() FROM run_jobs WHERE run_id=$1 FOR UPDATE", expiringID).Scan(&lockPID); err != nil {
		t.Fatal(err)
	}
	type startResult struct {
		status int
		err    error
	}
	startedAfterLock := make(chan startResult, 1)
	go func() {
		status, _, err := start(expiring.ID, expiring.Attempt)
		startedAfterLock <- startResult{status, err}
	}()
	for {
		var blocked bool
		err := db.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE wait_event_type='Lock' AND $1=ANY(pg_blocking_pids(pid)))`, lockPID).Scan(&blocked)
		if err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		if time.Now().After(expires) {
			t.Fatal("start did not wait for the attempt lock before the lease expired")
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(time.Until(expires) + 10*time.Millisecond)
	if err := lock.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	select {
	case response := <-startedAfterLock:
		if response.err != nil || response.status != http.StatusConflict {
			t.Fatalf("start after waiting out the lease: HTTP %d (%v)", response.status, response.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("start did not return after releasing the attempt lock")
	}
	assertStart(expiring.ID, expiring.Attempt, http.StatusConflict)
	if _, err := db.Exec(t.Context(), "DELETE FROM run_jobs WHERE run_id=$1", expiringID); err != nil {
		t.Fatal(err)
	}
	tag, err := db.Exec(t.Context(), "DELETE FROM runs WHERE id=$1 AND started_at IS NULL", expiringID)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("the expired attempt changed execution state: %v (%v)", tag, err)
	}

	const claimedOnlyID = "8af899f3-d125-42de-ada8-ebe4ad18d117"
	const startedID = "2b8a050e-095d-41c9-9732-058667a82fa8"
	requireResponse(t, http.MethodPost, publicSubmit, token, fmt.Appendf(nil, `{"run_id":%q,"input":1}`, startedID), http.StatusAccepted)
	started := claim()
	requireResponse(t, http.MethodPost, runner+"/"+started.ID+"/start", worker, fmt.Appendf(nil, `{"attempt_id":%q}`, started.Attempt), http.StatusNoContent)
	requireResponse(t, http.MethodPost, publicSubmit, token, fmt.Appendf(nil, `{"run_id":%q,"input":2}`, claimedOnlyID), http.StatusAccepted)
	claimedOnly := claim()
	if claimedOnly.ID != claimedOnlyID || started.ID != startedID {
		t.Fatal("claims did not return distinct submitted jobs")
	}
	if _, err := db.Exec(context.Background(), "UPDATE run_jobs SET lease_expires_at = now() - interval '1 second' WHERE run_id IN ($1,$2)", claimedOnlyID, startedID); err != nil {
		t.Fatal(err)
	}
	// The periodic sweep clears the unstarted lease and journals the started attempt as unconfirmed.
	recoveredContext, stopRecovery := context.WithTimeout(context.Background(), 9*time.Second)
	defer stopRecovery()
	for {
		current := decode[runlog.Record](t, requireResponse(t, http.MethodGet, core+"/v1/runs/"+startedID, token, nil, http.StatusOK))
		if current.Status == runlog.Unknown && current.FinishedAt != nil {
			break
		}
		select {
		case <-recoveredContext.Done():
			t.Fatalf("started attempt was not recovered: %+v", current)
		case <-time.After(100 * time.Millisecond):
		}
	}
	again := claim()
	if again.ID != claimedOnlyID || again.Attempt == claimedOnly.Attempt {
		t.Fatalf("eligible claim was not recovered: %+v", again)
	}
	requireResponse(t, http.MethodPost, runner+"/"+claimedOnlyID+"/start", worker, fmt.Appendf(nil, `{"attempt_id":%q}`, claimedOnly.Attempt), http.StatusConflict)
	requireResponse(t, http.MethodDelete, core+"/v1/admin/procedures/server-hello", manager, nil, http.StatusNoContent)
	requireResponse(t, http.MethodPost, runner+"/"+claimedOnlyID+"/start", worker, fmt.Appendf(nil, `{"attempt_id":%q}`, again.Attempt), http.StatusForbidden)
	requireResponse(t, http.MethodDelete, core+"/v1/admin/procedures/account-summary", manager, nil, http.StatusNoContent)
	var secretsLeft int
	if err := db.QueryRow(context.Background(), "SELECT count(*) FROM procedure_secrets").Scan(&secretsLeft); err != nil || secretsLeft != 0 {
		t.Fatalf("deleted procedure retained credentials, count=%d (%v)", secretsLeft, err)
	}

	requireResponse(t, http.MethodGet, core+"/v1/procedures/legacy-account/versions/active", token, nil, http.StatusOK)
	oldCore := decode[runlog.Record](t, requireResponse(t, http.MethodGet, core+"/v1/runs/27da6160-17e0-425e-ae62-a75758a46789", token, nil, http.StatusOK))
	oldLocal := decode[runlog.Record](t, requireResponse(t, http.MethodGet, core+"/v1/runs/aab80d16-0ce1-48fe-9d8b-15fd89491ad3", token, nil, http.StatusOK))
	if oldCore.ExecutorKind != runlog.CoreHTTP || oldLocal.ExecutorKind != runlog.Local ||
		oldCore.Status != runlog.Succeeded || oldLocal.Status != runlog.Succeeded {
		t.Fatal("upgrade changed legacy journal entries")
	}
	requireResponse(t, http.MethodPost, core+"/v1/procedures/legacy-account/runs", token, body, http.StatusUnprocessableEntity)
}

func seedPreRunnerSchema(t *testing.T, db *pgx.Conn) {
	t.Helper()
	ctx := context.Background()
	if _, err := db.Exec(ctx, "CREATE TABLE schema_migrations (version text PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob("../packages/core/internal/postgres/migrations/00[1-8]_*.sql")
	if err != nil || len(files) != 8 {
		t.Fatalf("legacy migration files: %v", err)
	}
	for _, file := range files {
		sql, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, string(sql)); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, "INSERT INTO schema_migrations(version) VALUES($1)", filepath.Base(file)); err != nil {
			t.Fatal(err)
		}
	}

	const oldVersion = "62bbf0d7-56bb-4c57-bdf8-32073480c70a"
	const oldRun = "27da6160-17e0-425e-ae62-a75758a46789"
	legacy := json.RawMessage(`{"format_version":1,"slug":"legacy-account","description":"Archived","runtime":"core-http-v1","connection":"billing","input_schema":true,"output_schema":true}`)
	if _, err := db.Exec(context.Background(), `
  WITH p AS (INSERT INTO procedures(slug,active_version_id) VALUES('legacy-account',$1) RETURNING id),
  v AS (INSERT INTO procedure_versions(id,procedure_id,manifest,source,content_digest)
    SELECT $1,id,$2,'// archived',repeat('0',64) FROM p RETURNING id)
  INSERT INTO runs(id,version_id,executor_kind,status,input_json,output_json,started_at,deadline_at,finished_at)
  SELECT $3,id,'core-http','succeeded','{}','{}',now(),now()+interval '1 second',now() FROM v`, oldVersion, legacy, oldRun); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `
  INSERT INTO runs(id,version_id,executor_kind,status,input_json,output_json,started_at,deadline_at,finished_at)
  VALUES ('aab80d16-0ce1-48fe-9d8b-15fd89491ad3',$1,'local','succeeded','{}','{}',now(),now()+interval '1 second',now())
 `, oldVersion); err != nil {
		t.Fatal(err)
	}
}
