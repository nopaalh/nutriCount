package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"nutricount/backend/internal/controller"
	"nutricount/backend/internal/dbconfig"
	"nutricount/backend/internal/repository"
	"nutricount/backend/internal/service"
)

func main() {
	dsn, err := dbconfig.ResolveDSN(dbconfig.Options{AllowDotEnv: true})
	if err != nil {
		log.Fatalf("database connection not configured (%v; set DATABASE_URL or POSTGRES_* in .env)", err)
	}
	addr := strings.TrimSpace(os.Getenv("API_ADDR"))
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	releaseVersion := strings.TrimSpace(os.Getenv("TKPI_RELEASE_VERSION"))

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		log.Fatalf("create postgres pool: %v", err)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		log.Fatalf("ping postgres: %v", err)
	}

	catalogRepo := repository.NewCatalogRepository(pool)
	catalogSvc := service.NewCatalogService(catalogRepo, service.SourceCodeTKPI, releaseVersion)
	catalogCtrl := controller.NewCatalogController(catalogSvc)

	srv := &http.Server{
		Addr:              addr,
		Handler:           catalogCtrl.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		log.Printf("NutriCount read-only API listening on http://%s", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("listen: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	shutCtx, shutCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutCancel()
	_ = srv.Shutdown(shutCtx)
}
