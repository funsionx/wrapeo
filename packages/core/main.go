package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"wrapeo/internal/telemetry"
	"wrapeo/packages/core/internal/catalog"
	"wrapeo/packages/core/internal/embedding"
	"wrapeo/packages/core/internal/postgres"
	"wrapeo/packages/core/internal/secrets"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--check-ready" {
		conn, err := net.DialTimeout("tcp", "127.0.0.1:8080", time.Second)
		if err != nil {
			log.Fatal("Core is not listening")
		}
		_ = conn.Close()
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	token := os.Getenv("WRAPEO_TOKEN")
	if token == "" || strings.ContainsAny(token, " \t\r\n") || validAgentToken(token) {
		return fmt.Errorf("set WRAPEO_TOKEN to a nonempty token without whitespace")
	}
	candidateToken := os.Getenv("WRAPEO_CANDIDATE_TOKEN")
	if candidateToken == token || strings.ContainsAny(candidateToken, " \t\r\n") || validAgentToken(candidateToken) {
		return fmt.Errorf("set WRAPEO_CANDIDATE_TOKEN to a separate token without whitespace")
	}
	managerToken := os.Getenv("WRAPEO_AGENT_ADMIN_TOKEN")
	if managerToken != "" && (managerToken == token || managerToken == candidateToken ||
		strings.ContainsAny(managerToken, " \t\r\n") || validAgentToken(managerToken)) {
		return fmt.Errorf("set WRAPEO_AGENT_ADMIN_TOKEN to a separate token without whitespace")
	}
	addr := os.Getenv("WRAPEO_LISTEN_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	config, err := embedding.LoadConfig(os.Getenv)
	if err != nil {
		return err
	}
	legacy := os.Getenv("WRAPEO_LEGACY_EXECUTION") == "1"
	runnerToken, err := runnerCredential()
	if err != nil || (runnerToken != "" && (len(runnerToken) < 32 || runnerToken == token || runnerToken == candidateToken ||
		runnerToken == managerToken || validAgentToken(runnerToken) || strings.ContainsAny(runnerToken, " \t\r\n"))) {
		return fmt.Errorf("configure a distinct Runner token of at least 32 characters without whitespace")
	}
	secretBox, err := secretCipher()
	if err != nil {
		return err
	}
	defer telemetry.Setup("wrapeo-core")()

	startup, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	db, err := pgxpool.New(startup, os.Getenv("WRAPEO_DATABASE_URL"))
	if err != nil {
		return fmt.Errorf("configure Postgres: check the connection settings")
	}
	defer db.Close()
	if err := postgres.Migrate(startup, db); err != nil {
		return fmt.Errorf("apply Postgres migrations: %w", err)
	}
	store := postgres.Store{DB: db}
	search := store.Search
	var hybrid *catalog.Hybrid
	if config != nil {
		if err := postgres.MigrateHybrid(startup, db); err != nil {
			return fmt.Errorf("prepare hybrid search: %w", err)
		}
		hybrid = catalog.NewHybrid(store, *config)
		search = hybrid.Search
	}

	application := api{store: store, find: search, legacy: legacy,
		secretBox: secretBox, provider: secrets.NewHTTP(strings.Split(os.Getenv("WRAPEO_RUNNER_DENY_HOSTS"), ","))}
	var workerServer *http.Server
	var workersDone chan struct{}
	serveErr := make(chan error, 2)
	if runnerToken != "" {
		application.wake = &runWake{}
		workerAddr := os.Getenv("WRAPEO_RUNNER_LISTEN_ADDR")
		if workerAddr == "" {
			workerAddr = "127.0.0.1:8082"
		}
		listener, err := net.Listen("tcp", workerAddr)
		if err != nil {
			return fmt.Errorf("listen for Runner: %w", err)
		}
		workerServer = &http.Server{Handler: application.workerHandler(runnerToken), ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
		defer workerServer.Close()
		workers, stopWorkers := context.WithCancel(ctx)
		defer stopWorkers()
		workersDone = make(chan struct{}, 2)
		go func() { defer func() { workersDone <- struct{}{} }(); application.wake.listen(workers, store) }()
		go func() { defer func() { workersDone <- struct{}{} }(); recoverRuns(workers, store) }()
		defer func() { stopWorkers(); <-workersDone; <-workersDone }()
		go func() { serveErr <- workerServer.Serve(listener) }()
		log.Printf("Runner API listening on %s", listener.Addr())
	}
	server := &http.Server{
		Handler:           application.publicHandler(token, candidateToken, managerToken),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	defer server.Close()
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	if hybrid != nil {
		worker, stop := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			hybrid.RunWorker(worker)
		}()
		defer func() {
			stop()
			<-done
		}()
	}
	log.Printf("Core listening on %s", listener.Addr())
	go func() { serveErr <- server.Serve(listener) }()
	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
			return err
		}
		if workerServer != nil {
			_ = workerServer.Close()
		}
		err := <-serveErr
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func runnerCredential() (string, error) {
	token := os.Getenv("WRAPEO_RUNNER_TOKEN")
	if path := os.Getenv("WRAPEO_RUNNER_TOKEN_FILE"); path != "" {
		if token != "" {
			return "", fmt.Errorf("configure one Runner token source")
		}
		raw, err := os.ReadFile(path)
		return strings.TrimSpace(string(raw)), err
	}
	return token, nil
}

func secretCipher() (*secrets.Box, error) {
	path := os.Getenv("WRAPEO_SECRET_KEY_FILE")
	if path == "" {
		return nil, nil
	}
	encoded, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read procedure secret key: %w", err)
	}
	key, err := hex.DecodeString(strings.TrimSpace(string(encoded)))
	clear(encoded)
	if err != nil {
		return nil, fmt.Errorf("procedure secret key file must contain 64 hexadecimal characters")
	}
	defer clear(key)
	return secrets.NewBox(key)
}
