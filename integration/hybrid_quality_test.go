package integration_test

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

type qualityQuestion struct {
	Split        string `json:"split"`
	Query        string `json:"query"`
	ExpectedSlug string `json:"expected_slug"`
}

// These judgements are fixed before any model or threshold run.
var paraphraseQuestions = []qualityQuestion{
	{"calibration", "match billing records to deposits", "billing-reconcile"},
	{"calibration", "undo a broken deployment", "rollback-release"},
	{"calibration", "find discrepancies in physical stock", "inventory-reconcile"},
	{"calibration", "prepara una lista de cambios para publicar", "release-notes"},
	{"calibration", "issue a Stripe invoice", ""},
	{"calibration", "restore a database snapshot", ""},
	{"calibration", "envía un aviso al chat", ""},
	{"held_out", "concilia las facturas de Stripe con los movimientos bancarios", "billing-reconcile"},
	{"held_out", "compare physical stock with the ledger", "inventory-reconcile"},
	{"held_out", "inspect the integrity of stored snapshots", "database-backup"},
	{"held_out", "verifica la disponibilidad de la dirección pública y el tiempo de respuesta", "uptime-check"},
	{"held_out", "chronologically reconstruct what happened during the outage", "incident-timeline"},
	{"held_out", "devuelve al cliente el importe cobrado", "stripe-refund"},
	{"held_out", "create a fresh database backup", ""},
	{"held_out", "charge a new customer in Stripe", ""},
	{"held_out", "elimina los registros de auditoría antiguos", ""},
	{"held_out", "translate the user guide", ""},
}

type qualityOutcome struct {
	qualityQuestion
	Top3      []string `json:"top_3"`
	Returned  int      `json:"returned"`
	LatencyMS float64  `json:"latency_ms"`
}

type qualityCounts struct {
	Top3         int `json:"top_3_hits"`
	Positive     int `json:"positive_queries"`
	FalseMatches int `json:"false_matches"`
	Negative     int `json:"negative_queries"`
}

type qualityRun struct {
	Counts   map[string]qualityCounts `json:"counts"`
	P50MS    float64                  `json:"p50_ms"`
	P95MS    float64                  `json:"p95_ms"`
	Outcomes []qualityOutcome         `json:"outcomes"`
}

func TestHybridQuality(t *testing.T) {
	databaseURL, modelURL := os.Getenv("WRAPEO_TEST_HYBRID_DATABASE_URL"), os.Getenv("WRAPEO_TEST_MODEL_URL")
	if databaseURL == "" || modelURL == "" {
		t.Skip("set WRAPEO_TEST_HYBRID_DATABASE_URL and WRAPEO_TEST_MODEL_URL for a real-model run")
	}
	revision := os.Getenv("WRAPEO_TEST_MODEL_REVISION")
	if revision == "" {
		t.Fatal("set WRAPEO_TEST_MODEL_REVISION to the measured BGE-M3 revision")
	}
	questions := make([]qualityQuestion, 0, len(qualityQueries)+len(paraphraseQuestions))
	for _, query := range qualityQueries {
		questions = append(questions, qualityQuestion{"baseline", query.text, query.wantSlug})
	}
	questions = append(questions, paraphraseQuestions...)
	var calibration []qualityQuestion
	for _, question := range questions {
		if question.Split == "calibration" {
			calibration = append(calibration, question)
		}
	}
	bins := build(t)
	dsn := hybridSchema(t, databaseURL)
	baseURL, stop := bins.startCore(t, dsn)
	for _, entry := range qualityCatalog {
		publishCatalogPackage(t, baseURL, entry)
	}
	lexical := measureQuality(t, baseURL, questions)
	stop()

	target, err := url.Parse(modelURL)
	if err != nil || target.Host == "" {
		t.Fatal("invalid WRAPEO_TEST_MODEL_URL")
	}
	apiPath := strings.TrimRight(target.EscapedPath(), "/")
	target.Path, target.RawPath = "", ""
	proxy := httputil.NewSingleHostReverseProxy(target)
	var documentCalls, documentBytes, queryCalls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		var request struct{ Input string }
		if err != nil || json.Unmarshal(body, &request) != nil {
			http.Error(w, "invalid benchmark request", http.StatusBadRequest)
			return
		}
		if strings.Contains(request.Input, "\n") {
			documentCalls.Add(1)
			documentBytes.Add(int64(len(request.Input)))
		} else {
			queryCalls.Add(1)
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		proxy.ServeHTTP(w, r)
	}))
	defer server.Close()
	settings := append(hybridSettings(server.URL),
		"WRAPEO_EMBEDDING_BASE_URL="+server.URL+apiPath, "WRAPEO_EMBEDDING_MODEL=bge-m3",
		"WRAPEO_EMBEDDING_REVISION="+revision, "WRAPEO_EMBEDDING_DIMENSIONS=1024",
		"WRAPEO_EMBEDDING_QUERY_PREFIX=", "WRAPEO_EMBEDDING_DOCUMENT_PREFIX=",
		"WRAPEO_EMBEDDING_WORKER_TIMEOUT=30s", "WRAPEO_EMBEDDING_LEASE_DURATION=45s")

	start := time.Now()
	baseURL, stop = bins.startCore(t, dsn, settings...)
	awaitReadyVectors(t, dsn, len(qualityCatalog))
	indexMS := float64(time.Since(start)) / float64(time.Millisecond)
	stop()
	calibrationResults := map[string]qualityCounts{}
	threshold := ""
	best := -1
	for _, candidate := range []string{"0.40", "0.45", "0.50", "0.55", "0.60", "0.65", "0.70", "0.75", "0.80"} {
		baseURL, stop = bins.startCore(t, dsn, append(settings, "WRAPEO_SEARCH_MIN_COSINE="+candidate)...)
		counts := measureQuality(t, baseURL, calibration).Counts["calibration"]
		calibrationResults[candidate] = counts
		stop()
		if counts.FalseMatches <= lexical.Counts["calibration"].FalseMatches && counts.Top3 >= best {
			threshold, best = candidate, counts.Top3
		}
	}
	if threshold == "" {
		t.Fatal("no tested threshold met the calibration false-match constraint")
	}
	calibrationCalls := queryCalls.Load()
	baseURL, stop = bins.startCore(t, dsn, append(settings, "WRAPEO_SEARCH_MIN_COSINE="+threshold)...)
	hybrid := measureQuality(t, baseURL, questions)
	exactBefore := queryCalls.Load()
	for _, entry := range qualityCatalog {
		matches := found(t, baseURL, strings.ToUpper(entry.slug))
		if len(matches) == 0 || matches[0].Slug != entry.slug {
			t.Fatalf("exact slug %s did not rank first", entry.slug)
		}
	}
	if queryCalls.Load() != exactBefore {
		t.Fatal("an exact slug invoked the model")
	}
	stop()

	heldOut := hybrid.Counts["held_out"]
	recommended := heldOut.Top3 > lexical.Counts["held_out"].Top3 &&
		heldOut.FalseMatches <= lexical.Counts["held_out"].FalseMatches &&
		hybrid.Counts["baseline"].FalseMatches <= lexical.Counts["baseline"].FalseMatches
	report := map[string]any{
		"provider": "Ollama", "model": "bge-m3", "revision": revision, "dimensions": 1024,
		"selected_min_cosine": threshold, "catalog_procedures": len(qualityCatalog), "recommended": recommended,
		"calibration_grid": calibrationResults, "lexical": lexical, "hybrid": hybrid,
		"index_document_calls": documentCalls.Load(), "index_input_bytes": documentBytes.Load(), "index_elapsed_ms": indexMS,
		"exact_slug_checks": len(qualityCatalog), "calibration_query_calls": calibrationCalls,
		"paired_hybrid_query_calls": exactBefore - calibrationCalls,
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if path := os.Getenv("WRAPEO_TEST_QUALITY_REPORT"); path != "" {
		if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("threshold %s, recommend=%t, lexical=%+v, hybrid=%+v, index=%d calls in %.0fms, paired hybrid=%d calls",
		threshold, recommended, lexical.Counts, hybrid.Counts, documentCalls.Load(), indexMS, exactBefore-calibrationCalls)
}

func measureQuality(t *testing.T, baseURL string, questions []qualityQuestion) qualityRun {
	t.Helper()
	result := qualityRun{Counts: map[string]qualityCounts{}, Outcomes: make([]qualityOutcome, 0, len(questions))}
	var latencies []float64
	for _, question := range questions {
		start := time.Now()
		matches := found(t, baseURL, question.Query)
		elapsed := float64(time.Since(start)) / float64(time.Millisecond)
		latencies = append(latencies, elapsed)
		top := resultSlugs(matches[:min(3, len(matches))])
		result.Outcomes = append(result.Outcomes, qualityOutcome{question, top, len(matches), elapsed})
		counts := result.Counts[question.Split]
		if question.ExpectedSlug == "" {
			counts.Negative++
			if len(matches) != 0 {
				counts.FalseMatches++
			}
		} else {
			counts.Positive++
			if slices.Contains(top, question.ExpectedSlug) {
				counts.Top3++
			}
		}
		result.Counts[question.Split] = counts
	}
	slices.Sort(latencies)
	result.P50MS = latencies[int(math.Ceil(0.50*float64(len(latencies))))-1]
	result.P95MS = latencies[int(math.Ceil(0.95*float64(len(latencies))))-1]
	return result
}

func awaitReadyVectors(t *testing.T, dsn string, expected int) {
	t.Helper()
	db, err := pgx.Connect(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(t.Context())
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); {
		var ready int
		if err := db.QueryRow(t.Context(), `SELECT count(*) FROM procedure_embeddings WHERE embedding IS NOT NULL`).Scan(&ready); err != nil {
			t.Fatal(err)
		}
		if ready == expected {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("index did not produce %d vectors", expected)
}
