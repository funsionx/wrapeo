package integration_test

import (
	"crypto/rand"
	"errors"
	"net/http"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestAnalyticsViews(t *testing.T) {
	databaseURL := os.Getenv("WRAPEO_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set WRAPEO_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	bins := build(t)
	dsn := testSchema(t, databaseURL)
	core, _ := bins.startCore(t, dsn)
	const slug = "analytics-inspection"
	const source = `export function run(input) { return input; }`
	manifest := runManifest(slug, "true", "true", "[]")
	version := decode[receipt](t, bins.cliOutput(t, core, writePackage(t, manifest, source), "publish", "."))
	candidate := decode[receipt](t, bins.cliOutput(t, core,
		writePackage(t, manifest, `export function run() { return 42; }`), "publish", ".", "--parent", version.VersionID))
	const runID = "41b2b966-6b8f-4164-b091-d00eb444546d"
	const number = `1e+100`
	requireResponse(t, http.MethodPost, core+"/v1/runs", token, registrationBody(runID, version.VersionID, number, 30000), http.StatusCreated)

	ctx := t.Context()
	db, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	if _, err := db.Exec(ctx, `UPDATE runs SET started_at = now() - interval '1 minute', deadline_at = now() - interval '30 seconds' WHERE id = $1`, runID); err != nil {
		t.Fatal(err)
	}
	var status, errorCode string
	err = db.QueryRow(ctx, `SELECT status, error::jsonb->>'code' FROM analytics_runs_v1 WHERE id = $1`, runID).Scan(&status, &errorCode)
	if err != nil || status != "unknown" || errorCode != "deadline_exceeded" {
		t.Fatalf("expired run view: status %q, code %q, error %v", status, errorCode, err)
	}
	requireResponse(t, http.MethodPut, core+"/v1/runs/"+runID+"/result", token, []byte(`{"status":"succeeded","output":`+number+`}`), http.StatusOK)

	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	var schema string
	if err := tx.QueryRow(ctx, `SELECT current_schema()`).Scan(&schema); err != nil {
		t.Fatal(err)
	}
	role := pgx.Identifier{"wrapeo_reader_" + rand.Text()}.Sanitize()
	for _, statement := range []string{
		"CREATE ROLE " + role,
		"GRANT USAGE ON SCHEMA " + pgx.Identifier{schema}.Sanitize() + " TO " + role,
		"GRANT SELECT ON analytics_procedures_v1, analytics_versions_v1, analytics_runs_v1 TO " + role,
		"SET LOCAL ROLE " + role,
	} {
		if _, err := tx.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	var active, publishedSource, parent, runVersion, input, output string
	err = tx.QueryRow(ctx, `SELECT active_version_id::text FROM analytics_procedures_v1 WHERE slug = $1`, slug).Scan(&active)
	if err != nil || active != version.VersionID {
		t.Fatalf("procedure view: active %q, error %v", active, err)
	}
	err = tx.QueryRow(ctx, `SELECT v.source, c.parent_version_id::text FROM analytics_versions_v1 v
		JOIN analytics_versions_v1 c ON c.parent_version_id = v.id WHERE v.is_active AND NOT c.is_active AND c.id = $1`, candidate.VersionID).Scan(&publishedSource, &parent)
	if err != nil || publishedSource != source || parent != version.VersionID {
		t.Fatalf("version view: source %q, parent %q, error %v", publishedSource, parent, err)
	}
	err = tx.QueryRow(ctx, `SELECT version_id::text, status, input, output FROM analytics_runs_v1 WHERE id = $1`, runID).Scan(&runVersion, &status, &input, &output)
	if err != nil || status != "succeeded" || runVersion != version.VersionID || input != number || output != number {
		t.Fatalf("completed run view: version %q, status %q, input %q, output %q, error %v", runVersion, status, input, output, err)
	}
	for _, statement := range []string{`SELECT * FROM runs`, `UPDATE analytics_procedures_v1 SET slug = slug`} {
		probe, err := tx.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_, err = probe.Exec(ctx, statement)
		_ = probe.Rollback(ctx)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
			t.Fatalf("read-only role executed %s: %v", statement, err)
		}
	}
}
