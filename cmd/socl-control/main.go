package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"socl-x/internal/auth"
	"socl-x/internal/engineclient"
	"socl-x/internal/jwxt"
	"socl-x/internal/oms"
	"socl-x/internal/server"
	"socl-x/internal/store"
	"socl-x/internal/telemetry"
)

func env(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	dbPath := env("DB_PATH", "socl-x.db")
	st, err := store.Open(dbPath)
	if err != nil {
		log.Fatalf("open sqlite %s: %v", dbPath, err)
	}
	defer st.Close()

	secret := os.Getenv("APP_SECRET_KEY")
	if secret == "" {
		log.Printf("WARNING: APP_SECRET_KEY not set, using ephemeral dev key")
		secret = "socl-x-dev-secret-change-in-production"
	}
	vault := auth.NewVault(secret)
	authSvc := auth.NewService(st, os.Getenv("INVITE_REQUIRED") == "true")
	hub := telemetry.NewHub()
	jwxtClient := jwxt.NewClient(env("JWXT_BASE", "http://202.116.48.83/jsxsd"))
	engClient := engineclient.New(env("ENGINE_SOCK", "/tmp/socl-engine.sock"))
	omsMgr := oms.NewManager(st, vault, jwxtClient, engClient, hub)
	keepAlive := jwxt.NewKeepAlive(st, vault, jwxtClient, hub)

	go omsMgr.Run(ctx)
	go keepAlive.Run(ctx)

	srv := server.New(
		st,
		authSvc,
		vault,
		jwxtClient,
		engClient,
		omsMgr,
		hub,
		env("NEXT_URL", "http://127.0.0.1:3000"),
		env("SAMPLE_CSV", "recon/courses-all.csv"),
	)

	addr := env("LISTEN_ADDR", ":8080")
	httpSrv := &http.Server{
		Addr:    addr,
		Handler: srv.Handler(),
	}

	go func() {
		log.Printf("socl-control listening on %s (engine=%s)", addr, env("ENGINE_SOCK", "/tmp/socl-engine.sock"))
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("http server: %v", err)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutdownCtx)
}
