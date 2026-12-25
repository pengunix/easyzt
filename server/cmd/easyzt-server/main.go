package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"easyzt-server/internal/api"
	"easyzt-server/internal/store"
)

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	listen := flag.String("listen", envOr("EASYZT_LISTEN", ":8080"), "HTTP listen address")
	dbPath := flag.String("db", envOr("EASYZT_DB", "./data/easyzt.db"), "SQLite3 database path")
	adminUser := flag.String("admin-user", envOr("EASYZT_ADMIN_USER", "admin"), "Initial admin username")
	adminPass := flag.String("admin-pass", envOr("EASYZT_ADMIN_PASS", "admin123"), "Initial admin password")
	ctrlName := flag.String("name", envOr("EASYZT_CONTROLLER_NAME", "EasyZT Self-Hosted Controller"), "Controller display name")
	publicURL := flag.String("public-url", envOr("EASYZT_PUBLIC_URL", ""), "Public controller URL advertised in profiles")
	defaultRelay := flag.String("default-relay", envOr("EASYZT_DEFAULT_RELAY", ""), "Optional initial EasyTier relay URI (e.g. tcp://1.2.3.4:11010)")
	flag.Parse()

	if *dbPath != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(*dbPath), 0o755); err != nil {
			log.Fatalf("create db dir: %v", err)
		}
	}

	st, err := store.Open(*dbPath)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer st.Close()

	if err := st.Bootstrap(*adminUser, *adminPass, *ctrlName, *defaultRelay); err != nil {
		log.Fatalf("bootstrap controller: %v", err)
	}
	ctrlID, _ := st.ControllerID()

	srv := &http.Server{
		Addr:              *listen,
		Handler:           api.NewServer(st, *publicURL),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("EasyZT Controller listening on %s (controller_id=%s, db=%s)", *listen, ctrlID, *dbPath)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("http server error: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh
	log.Println("shutting down easyzt-server...")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}
