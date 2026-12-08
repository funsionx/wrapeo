package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
)

const (
	coreProbeInterval = 5 * time.Second
	coreProbeTimeout  = 2 * time.Second
	coreReadinessTTL  = 15 * time.Second
)

type coreProbe struct {
	lastSuccess time.Time
	reachable   bool
}

type readinessState struct {
	sandbox atomic.Bool
	core    atomic.Pointer[coreProbe]
}

func (s *readinessState) isReady(now time.Time) bool {
	probe := s.core.Load()
	return s.sandbox.Load() && probe != nil && probe.reachable && now.Sub(probe.lastSuccess) < coreReadinessTTL
}

func (s *readinessState) handler(ctx context.Context) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		if ctx.Err() != nil || !s.isReady(time.Now()) {
			http.Error(w, "Runner is unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	return mux
}

func (s *readinessState) refresh(ctx context.Context, core *coreClient) error {
	ctx, cancel := context.WithTimeout(ctx, coreProbeTimeout)
	defer cancel()
	err := core.probe(ctx)
	probe := coreProbe{reachable: err == nil}
	if err == nil {
		probe.lastSuccess = time.Now()
	} else if last := s.core.Load(); last != nil {
		probe.lastSuccess = last.lastSuccess
	}
	s.core.Store(&probe)
	return err
}

func (s *readinessState) monitor(ctx context.Context, core *coreClient) {
	failed := false
	for ctx.Err() == nil {
		err := s.refresh(ctx, core)
		if err != nil && ctx.Err() == nil && !failed {
			var status coreStatusError
			if errors.As(err, &status) {
				slog.Warn("Runner Core readiness check failed", "status", int(status))
			} else {
				slog.Warn("Runner Core readiness check failed")
			}
		} else if err == nil && failed {
			slog.Info("Runner reconnected to Core")
		}
		failed = err != nil
		if !wait(ctx, coreProbeInterval) {
			return
		}
	}
}

func (s *readinessState) observeCoreAge() {
	_, _ = otel.Meter("wrapeo").Float64ObservableGauge("wrapeo.runner.core.last_success.age",
		metric.WithDescription("Seconds since the last successful authenticated Core readiness probe"),
		metric.WithUnit("s"),
		metric.WithFloat64Callback(func(_ context.Context, observer metric.Float64Observer) error {
			if probe := s.core.Load(); probe != nil && !probe.lastSuccess.IsZero() {
				observer.Observe(time.Since(probe.lastSuccess).Seconds())
			}
			return nil
		}))
}
