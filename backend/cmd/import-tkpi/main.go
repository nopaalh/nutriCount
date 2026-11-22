package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nutricount/backend/internal/repository"
	"nutricount/backend/internal/service"
)

func main() {
	csvPath := flag.String("csv", "", "Path to normalized TKPI pilot CSV file")
	version := flag.String("version", "TKPI-pilot-30-v1", "dataset_release version_label")
	expected := flag.Int("expected-count", 30, "Expected number of unique foods in CSV (0 to skip count check)")
	dsnFlag := flag.String("dsn", "", "PostgreSQL connection string (defaults to DATABASE_URL or .env POSTGRES_* variables)")
	flag.Parse()

	if strings.TrimSpace(*csvPath) == "" {
		fmt.Fprintln(os.Stderr, "error: -csv flag is required")
		os.Exit(1)
	}

	dsn := resolveDSN(*dsnFlag)
	if dsn == "" {
		fmt.Fprintln(os.Stderr, "error: database connection not configured (set -dsn, DATABASE_URL, or POSTGRES_* in .env)")
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: connect postgres: %v\n", err)
		os.Exit(1)
	}
	defer conn.Close(ctx)

	importRepo := repository.NewTKPIImportRepository(conn)
	importSvc := service.NewTKPIImportService(importRepo)

	summary, err := importSvc.ImportPilotCSV(ctx, service.ImportOptions{
		CSVPath:       *csvPath,
		VersionLabel:  *version,
		ExpectedCount: *expected,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: import failed: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("TKPI import succeeded\n")
	fmt.Printf("  release_id:       %s\n", summary.ReleaseID)
	fmt.Printf("  version_label:    %s\n", summary.VersionLabel)
	fmt.Printf("  source_sha256:    %s\n", summary.SourceFileSHA256)
	fmt.Printf("  rows_processed:   %d (inserted=%d, updated=%d)\n", summary.RowsProcessed, summary.InsertedCount, summary.UpdatedCount)
	fmt.Printf("  total_in_release: %d\n", summary.TotalInRelease)
	fmt.Printf("  total_foods:      %d\n", summary.TotalFoods)
	fmt.Printf("  is_active:        %t\n", summary.Activated)
}

func resolveDSN(flagDSN string) string {
	if strings.TrimSpace(flagDSN) != "" {
		return flagDSN
	}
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
