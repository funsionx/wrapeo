package integration_test

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	metrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	traces "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	trace "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"
)

func TestOTLP(t *testing.T) {
	databaseURL := os.Getenv("WRAPEO_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set WRAPEO_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	useNode26(t)
	var mu sync.Mutex
	var exportedSpans []*trace.Span
	metricOperations := map[string]bool{}
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			http.Error(w, "read OTLP payload", http.StatusBadRequest)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/v1/traces":
			var req traces.ExportTraceServiceRequest
			if err := proto.Unmarshal(body, &req); err != nil {
				t.Error(err)
				http.Error(w, "decode OTLP traces", http.StatusBadRequest)
				return
			}
			for _, resource := range req.ResourceSpans {
				for _, scope := range resource.ScopeSpans {
					exportedSpans = append(exportedSpans, scope.Spans...)
				}
			}
		case "/v1/metrics":
			var req metrics.ExportMetricsServiceRequest
			if err := proto.Unmarshal(body, &req); err != nil {
				t.Error(err)
				http.Error(w, "decode OTLP metrics", http.StatusBadRequest)
				return
			}
			for _, resource := range req.ResourceMetrics {
				for _, scope := range resource.ScopeMetrics {
					for _, metric := range scope.Metrics {
						if metric.Name != "wrapeo.operation.duration" {
							continue
						}
						for _, point := range metric.GetHistogram().GetDataPoints() {
							for _, label := range point.Attributes {
								switch label.Key {
								case "operation":
									metricOperations[label.Value.GetStringValue()] = true
								case "outcome":
								default:
									t.Errorf("unexpected metric label %q", label.Key)
								}
							}
						}
					}
				}
			}
		default:
			t.Errorf("unexpected OTLP path %s", r.URL.Path)
			http.NotFound(w, r)
		}
		w.Header().Set("Content-Type", "application/x-protobuf")
	}))
	t.Cleanup(receiver.Close)
	bins := build(t)
	core, stopCore := bins.startCore(t, testSchema(t, databaseURL), "OTEL_EXPORTER_OTLP_ENDPOINT="+receiver.URL)
	const slug = "tracked-execution"
	bins.cliOutput(t, core, writePackage(t, runManifest(slug, "true", "true", "[]"),
		`export async function run(input) {
			await new Promise(resolve => setTimeout(resolve, 75));
			return input;
		}`), "publish", ".")
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", receiver.URL)
	bins.cliOutput(t, core, t.TempDir(), "run", slug, "--input", runInputFile(t, "42"))
	t.Setenv("PATH", t.TempDir())
	missing, err := stage3CLI(t, bins, core, "run", slug, "--input", runInputFile(t, "42")).Output()
	if err == nil || !bytes.Contains(missing, []byte(`"runtime_missing"`)) {
		t.Fatalf("expected a missing runtime failure, got %s, %v", missing, err)
	}
	stopCore()

	mu.Lock()
	defer mu.Unlock()
	spans := make(map[string]*trace.Span)
	var root, failedRoot *trace.Span
	for _, span := range exportedSpans {
		if span.Name == "wrapeo.run" {
			if span.GetStatus().GetCode() == trace.Status_STATUS_CODE_ERROR {
				failedRoot = span
			} else {
				root = span
			}
		}
	}
	if root == nil || failedRoot == nil {
		t.Fatal("successful and failed CLI traces were not both exported")
	}
	for _, span := range exportedSpans {
		if bytes.Equal(span.TraceId, root.TraceId) {
			spans[span.Name] = span
		}
		if bytes.Equal(span.TraceId, failedRoot.TraceId) && span.Name == "wrapeo.run.execute_js" {
			t.Error("a missing Node runtime was recorded as JavaScript execution")
		}
	}
	for _, link := range [][2]string{
		{"wrapeo.run.fetch_package", "wrapeo.run"},
		{"wrapeo.run.register", "wrapeo.run"},
		{"wrapeo.run.local_execution", "wrapeo.run"},
		{"wrapeo.run.execute_js", "wrapeo.run.local_execution"},
		{"wrapeo.run.deliver_result", "wrapeo.run"},
		{"wrapeo.core.register_run", "wrapeo.run.register"},
		{"wrapeo.core.finish_run", "wrapeo.run.deliver_result"},
	} {
		child, parent := spans[link[0]], spans[link[1]]
		if child == nil || parent == nil || !bytes.Equal(child.TraceId, root.TraceId) || !bytes.Equal(child.ParentSpanId, parent.SpanId) {
			t.Errorf("missing parent-child relation %s -> %s", link[1], link[0])
		}
		if !metricOperations[link[0]] {
			t.Errorf("missing operation duration histogram for %s", link[0])
		}
	}
	if js := spans["wrapeo.run.execute_js"]; js == nil || time.Duration(js.EndTimeUnixNano-js.StartTimeUnixNano) < 60*time.Millisecond {
		t.Error("JS duration did not include the awaited procedure")
	}
	t.Logf("CLI and Core exported a shared trace %x and %d duration series", root.TraceId, len(metricOperations))
}
