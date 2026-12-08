package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

func main() {
	var err error
	switch {
	case len(os.Args) == 2 && os.Args[1] == "ready":
		err = checkReady()
	case len(os.Args) == 1:
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		err = serve(ctx)
	default:
		err = errors.New("usage: wrapeo-runner [ready]")
	}
	if err != nil {
		slog.Error("Runner", "error", err)
		os.Exit(1)
	}
}

func serve(parent context.Context) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	token, err := runnerToken()
	if err != nil {
		return err
	}
	core, err := newCoreClient(os.Getenv("WRAPEO_RUNNER_CORE_URL"), token)
	if err != nil {
		return err
	}
	concurrency, err := strconv.Atoi(envDefault("WRAPEO_RUNNER_CONCURRENCY", "2"))
	if err != nil || concurrency < 1 || concurrency > 32 {
		return errors.New("WRAPEO_RUNNER_CONCURRENCY must be an integer from 1 through 32")
	}
	sandbox := bundledSandbox()

	listener, err := net.Listen("tcp", listenAddr())
	if err != nil {
		return err
	}
	var ready atomic.Bool
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		if ctx.Err() != nil || !ready.Load() {
			http.Error(w, "Runner is unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	health := &http.Server{Handler: mux, ReadHeaderTimeout: 2 * time.Second, WriteTimeout: 2 * time.Second}
	healthResult := make(chan error, 1)
	go func() { healthResult <- health.Serve(listener) }()

	var pool sync.WaitGroup
	pool.Go(func() {
		previousError := ""
		for ctx.Err() == nil {
			probe, stopProbe := context.WithTimeout(ctx, 25*time.Second)
			err := sandbox.check(probe)
			stopProbe()
			ready.Store(err == nil)
			if err != nil && err.Error() != previousError {
				previousError = err.Error()
				slog.Error("Runner sandbox readiness check failed", "error", err)
			}
			if err == nil && previousError != "" {
				previousError = ""
				slog.Info("Runner sandbox is ready")
			}
			delay := time.Minute
			if err != nil {
				delay = 5 * time.Second
			}
			if !wait(ctx, delay) {
				return
			}
		}
	})
	service := worker{core: core, sandbox: sandbox, heartbeatInterval: 5 * time.Second}
	for range concurrency {
		pool.Go(func() { service.run(ctx, ready.Load) })
	}
	slog.Info("Runner started", "listen_addr", listener.Addr().String(), "concurrency", concurrency)

	var serveErr error
	select {
	case <-ctx.Done():
	case serveErr = <-healthResult:
	}
	cancel()
	shutdown, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	_ = health.Shutdown(shutdown)
	pool.Wait()
	if errors.Is(serveErr, http.ErrServerClosed) {
		return nil
	}
	return serveErr
}

func runnerToken() (string, error) {
	token := os.Getenv("WRAPEO_RUNNER_TOKEN")
	if path := os.Getenv("WRAPEO_RUNNER_TOKEN_FILE"); path != "" {
		if token != "" {
			return "", errors.New("configure either WRAPEO_RUNNER_TOKEN or WRAPEO_RUNNER_TOKEN_FILE")
		}
		value, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("read Runner token file: %w", err)
		}
		token = strings.TrimSpace(string(value))
	}
	return token, nil
}

func checkReady() error {
	host, port, err := net.SplitHostPort(listenAddr())
	if err != nil {
		return err
	}
	switch host {
	case "", "0.0.0.0":
		host = "127.0.0.1"
	case "::":
		host = "::1"
	}
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{}}
	resp, err := client.Get("http://" + net.JoinHostPort(host, port) + "/readyz")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("Runner readiness returned HTTP %d", resp.StatusCode)
	}
	return nil
}

func listenAddr() string {
	return envDefault("WRAPEO_RUNNER_LISTEN_ADDR", ":8081")
}

func envDefault(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
