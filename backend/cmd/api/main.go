package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"nutricount/backend/internal/controller"
	"nutricount/backend/internal/repository"
	"nutricount/backend/internal/service"
)

func main() {
	dsn := resolveDSN()
	if dsn == "" {
		log.Fatal("database connection not configured (set DATABASE_URL or POSTGRES_* in .env)")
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

func resolveDSN() string {
	if envDSN := strings.TrimSpace(os.Getenv("DATABASE_URL")); envDSN != "" {
		return envDSN
	}
	envMap := loadDotEnv(".env", "../.env")
	get := func(key, fallback string) string {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
		if v := strings.TrimSpace(envMap[key]); v != "" {
			return v
		}
		return fallback
	}
	user := get("POSTGRES_USER", "nutricount")
	pass := get("POSTGRES_PASSWORD", "")
	db := get("POSTGRES_DB", "nutricount")
	host := get("POSTGRES_HOST", "127.0.0.1")
	port := get("POSTGRES_PORT", "5432")
	if pass == "" {
		return ""
	}
	u := &url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(user, pass),
		Host:     fmt.Sprintf("%s:%s", host, port),
		Path:     "/" + db,
		RawQuery: "sslmode=disable",
	}
	return u.String()
}

func loadDotEnv(paths ...string) map[string]string {
	out := map[string]string{}
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			k = strings.TrimSpace(k)
			v = strings.TrimSpace(v)
			if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
				v = v[1 : len(v)-1]
			}
			if _, exists := out[k]; !exists {
				out[k] = v
			}
		}
		f.Close()
		break
	}
	return out
}
