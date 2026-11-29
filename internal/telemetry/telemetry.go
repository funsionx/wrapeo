package telemetry

import (
	"context"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

var (
	traceContext = propagation.TraceContext{}
	tracer       = otel.Tracer("wrapeo")
	duration, _  = otel.Meter("wrapeo").Float64Histogram("wrapeo.operation.duration",
		metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(.001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 30, 60))
)

// Setup enables each exporter only when its endpoint (or a shared endpoint) is configured.
func Setup(service string) func() {
	base := os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")
	tracesEnabled := (base != "" || os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT") != "") && os.Getenv("OTEL_TRACES_EXPORTER") != "none"
	metricsEnabled := (base != "" || os.Getenv("OTEL_EXPORTER_OTLP_METRICS_ENDPOINT") != "") && os.Getenv("OTEL_METRICS_EXPORTER") != "none"
	if (!tracesEnabled && !metricsEnabled) || strings.EqualFold(os.Getenv("OTEL_SDK_DISABLED"), "true") {
		return func() {}
	}
	var shutdowns []func(context.Context) error
	ctx := context.Background()
	res, err := resource.New(ctx, resource.WithAttributes(attribute.String("service.name", service)), resource.WithFromEnv())
	if err != nil {
		log.Printf("OpenTelemetry resource: %v", err)
	}
	if tracesEnabled {
		exporter, err := otlptracehttp.New(ctx, otlptracehttp.WithTimeout(time.Second), otlptracehttp.WithRetry(otlptracehttp.RetryConfig{}))
		if err != nil {
			log.Printf("OpenTelemetry traces: %v", err)
		} else {
			provider := sdktrace.NewTracerProvider(sdktrace.WithResource(res), sdktrace.WithBatcher(exporter))
			otel.SetTracerProvider(provider)
			shutdowns = append(shutdowns, provider.Shutdown)
		}
	}
	if metricsEnabled {
		exporter, err := otlpmetrichttp.New(ctx, otlpmetrichttp.WithTimeout(time.Second), otlpmetrichttp.WithRetry(otlpmetrichttp.RetryConfig{}))
		if err != nil {
			log.Printf("OpenTelemetry metrics: %v", err)
		} else {
			provider := sdkmetric.NewMeterProvider(sdkmetric.WithResource(res), sdkmetric.WithReader(sdkmetric.NewPeriodicReader(exporter)))
			otel.SetMeterProvider(provider)
			shutdowns = append(shutdowns, provider.Shutdown)
		}
	}
	return func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		for _, shutdown := range shutdowns {
			if err := shutdown(ctx); err != nil {
				log.Printf("OpenTelemetry shutdown: %v", err)
			}
		}
	}
}

func Start(ctx context.Context, operation string, kind trace.SpanKind) (context.Context, func(bool)) {
	started := time.Now()
	ctx, span := tracer.Start(ctx, operation, trace.WithSpanKind(kind), trace.WithTimestamp(started))
	return ctx, func(success bool) {
		finish(ctx, span, operation, started, time.Now(), success)
	}
}

func Record(ctx context.Context, operation string, started, ended time.Time, success bool) {
	ctx, span := tracer.Start(ctx, operation, trace.WithTimestamp(started))
	finish(ctx, span, operation, started, ended, success)
}

func finish(ctx context.Context, span trace.Span, operation string, started, ended time.Time, success bool) {
	outcome := "ok"
	if !success {
		outcome = "error"
		span.SetStatus(codes.Error, "")
	}
	span.End(trace.WithTimestamp(ended))
	duration.Record(ctx, ended.Sub(started).Seconds(), metric.WithAttributes(
		attribute.String("operation", operation), attribute.String("outcome", outcome),
	))
}

func Inject(r *http.Request) {
	traceContext.Inject(r.Context(), propagation.HeaderCarrier(r.Header))
}

func Handler(operation string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		incoming := traceContext.Extract(r.Context(), propagation.HeaderCarrier(r.Header))
		ctx, finish := Start(incoming, operation, trace.SpanKindServer)
		response := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		defer func() { finish(response.status < http.StatusBadRequest) }()
		next(response, r.WithContext(ctx))
	}
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}
