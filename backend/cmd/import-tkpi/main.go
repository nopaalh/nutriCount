package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nutricount/backend/internal/dbconfig"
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

	dsn, err := dbconfig.ResolveDSN(dbconfig.Options{
		FlagDSN:     *dsnFlag,
		AllowDotEnv: true,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: database connection not configured (%v; set -dsn, DATABASE_URL, or POSTGRES_* in .env)\n", err)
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
