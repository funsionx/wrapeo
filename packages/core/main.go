package main

import (
	"context"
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
	"wrapeo/packages/core/internal/connections"
	"wrapeo/packages/core/internal/embedding"
	"wrapeo/packages/core/internal/postgres"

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
	connectionCatalog, err := connections.Load(os.Getenv("WRAPEO_CONNECTIONS_FILE"))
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

	server := &http.Server{
		Handler:           newHandler(store, search, connectionCatalog, token, candidateToken, managerToken),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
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
	serveErr := make(chan error, 1)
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
		err := <-serveErr
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
