package integration_test

import (
	"fmt"
	"net/http"
	"os"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestMVPLatency(t *testing.T) {
	if os.Getenv("WRAPEO_BENCHMARK") != "1" {
		t.Skip("set WRAPEO_BENCHMARK=1 to measure lexical search and run registration")
	}
	databaseURL := os.Getenv("WRAPEO_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Fatal("set WRAPEO_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}

	const catalogSize, concurrency, warmup, samples = 1000, 8, 80, 800
	bins := build(t)
	dsn := testSchema(t, databaseURL)
	core, _ := bins.startCore(t, dsn, "OTEL_SDK_DISABLED=true")
	db, err := pgx.Connect(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	var databaseVersion string
	err = db.QueryRow(t.Context(), "SELECT version()").Scan(&databaseVersion)
	_ = db.Close(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("environment=%s/%s %s CPUs=%d GOMAXPROCS=%d, %s", runtime.GOOS, runtime.GOARCH,
		runtime.Version(), runtime.NumCPU(), runtime.GOMAXPROCS(0), databaseVersion)
	t.Logf("mode=lexical catalog=%d concurrency=%d warmup=%d samples=%d per operation; HTTP round trip", catalogSize, concurrency, warmup, samples)
	const source = `export async function run(input) { return input; }`
	var version string
	for index := range catalogSize {
		slug := fmt.Sprintf("latency-fixture-%04d", index)
		descriptions := []string{
			"Roll out a release to a selected region", "Calculate product prices",
			"Find available time for a meeting", "Archive routine events",
		}
		manifest := fmt.Sprintf(`{"slug":%q,"description":%q,"format_version":1,"runtime":"node26-esm","input_schema":true,"output_schema":true}`,
			slug, descriptions[index%len(descriptions)])
		body := requireResponse(t, http.MethodPost, core+"/v1/procedures/"+slug+"/versions", token,
			packageJSON(t, manifest, source), http.StatusCreated)
		if index == 0 {
			version = decode[receipt](t, body).VersionID
		}
	}

	findURL := core + "/v1/procedures?q=release+region"
	runsURL := core + "/v1/runs"
	operations := []struct {
		name, method, url string
		status            int
		body              func(int) []byte
	}{
		{"search", http.MethodGet, findURL, http.StatusOK, func(int) []byte { return nil }},
		{"registration", http.MethodPost, runsURL, http.StatusCreated, func(i int) []byte {
			id := fmt.Sprintf("20000000-0000-4000-8000-%012x", i)
			return registrationBody(id, version, `{"region":"eu"}`, 30000)
		}},
	}
	for _, op := range operations {
		t.Run(op.name, func(t *testing.T) {
			times := make([]time.Duration, samples+warmup)
			run := func(offset, count int) {
				var group sync.WaitGroup
				for worker := range concurrency {
					group.Go(func() {
						for i := offset + worker; i < offset+count; i += concurrency {
							body := op.body(i)
							start := time.Now()
							status, response, err := request(t.Context(), op.method, op.url, token, body)
							times[i] = time.Since(start)
							if err != nil || status != op.status {
								t.Errorf("request %d returned HTTP %d: %v %s", i, status, err, response)
								return
							}
						}
					})
				}
				group.Wait()
			}
			run(0, warmup)
			if t.Failed() {
				return
			}
			run(warmup, samples)
			if t.Failed() {
				return
			}
			measured := times[warmup:]
			slices.Sort(measured)
			t.Logf("%s p50=%s p95=%s", op.name, measured[(50*samples+99)/100-1], measured[(95*samples+99)/100-1])
		})
	}
}
