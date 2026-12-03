package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

var disposableDBSeq atomic.Uint64

const historical003Rev5b6d85aSQL = `
ALTER TABLE email_verification_code
    ADD CONSTRAINT verification_code_consumed_before_expiry
        CHECK (consumed_at IS NULL OR consumed_at <= expires_at);
`

func TestMigrationsContract_IncludesCriticalColumnsDefaultsAndConstraints(t *testing.T) {
	if len(migrations) != 3 {
		t.Fatalf("expected 3 migrations, got %d", len(migrations))
	}
	foundEnergy := false
	foundFoodIDDefault := false
	for _, col := range migrations[0].columns {
		if col.table == "food_composition" && col.name == "energy_kcal" && col.fullType == "numeric(18,6)" {
			foundEnergy = true
		}
		if col.table == "food" && col.name == "id" && col.fullType == "uuid" && col.notNull && col.exactDefault == "gen_random_uuid()" {
			foundFoodIDDefault = true
		}
	}
	if !foundEnergy {
		t.Fatalf("migration 001 contract must require food_composition.energy_kcal numeric(18,6)")
	}
	if !foundFoodIDDefault {
		t.Fatalf("migration 001 contract must require food.id uuid NOT NULL DEFAULT gen_random_uuid()")
	}
}

func TestDisposableConfig_OverridesURLQueryDbnameAndDatabaseParams(t *testing.T) {
	for _, dsn := range []string{
		"postgres://u:p@127.0.0.1:5432/other?dbname=source_db&sslmode=disable",
		"postgres://u:p@127.0.0.1:5432/other?database=source_db&sslmode=disable",
		"host=127.0.0.1 port=5432 user=u password=p dbname=source_db sslmode=disable",
	} {
		cfg, err := buildDisposableConnConfig(dsn, "nutricount_dbinit_t_unit")
		if err != nil {
			t.Fatalf("buildDisposableConnConfig(%q) failed: %v", dsn, err)
		}
		if cfg.Database != "nutricount_dbinit_t_unit" {
			t.Fatalf("DSN %q: got cfg.Database=%q, want nutricount_dbinit_t_unit", dsn, cfg.Database)
		}
	}
}

func buildDisposableConnConfig(baseDSN, dbName string) (*pgx.ConnConfig, error) {
	baseCfg, err := pgx.ParseConfig(baseDSN)
	if err != nil {
		return nil, err
	}
	testCfg := baseCfg.Copy()
	testCfg.Database = dbName
	return testCfg, nil
}

// withDisposableTestDB creates a brand-new uniquely named database on the server
// referenced by baseDSN using pgx.ParseConfig/ConnectConfig (never URL string
// rewriting), verifies current_database() == dbName before returning, and drops
// ONLY that newly created database on cleanup.
func withDisposableTestDB(t *testing.T, baseDSN string) (*pgx.Conn, string) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	baseCfg, err := pgx.ParseConfig(baseDSN)
	if err != nil {
		t.Fatalf("parse baseDSN: %v", err)
	}

	adminConn, err := pgx.ConnectConfig(ctx, baseCfg.Copy())
	if err != nil {
		t.Fatalf("connect admin db: %v", err)
	}

	seq := disposableDBSeq.Add(1)
	dbName := fmt.Sprintf("nutricount_dbinit_t_%d_%d", time.Now().UnixNano(), seq)
	quotedName := pgx.Identifier{dbName}.Sanitize()

	if _, err := adminConn.Exec(ctx, "CREATE DATABASE "+quotedName); err != nil {
		_ = adminConn.Close(ctx)
		t.Fatalf("create disposable test db %s: %v", dbName, err)
	}
	_ = adminConn.Close(ctx)

	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanCancel()
		c, err := pgx.ConnectConfig(cleanCtx, baseCfg.Copy())
		if err != nil {
			t.Errorf("cleanup connect failed for %s: %v", dbName, err)
			return
		}
		defer c.Close(cleanCtx)
		_, _ = c.Exec(cleanCtx, `SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = $1 AND pid <> pg_backend_pid()`, dbName)
		if _, err := c.Exec(cleanCtx, "DROP DATABASE IF EXISTS "+quotedName); err != nil {
			t.Errorf("cleanup drop disposable db %s: %v", dbName, err)
		}
	})

	testCfg := baseCfg.Copy()
	testCfg.Database = dbName

	testConn, err := pgx.ConnectConfig(ctx, testCfg)
	if err != nil {
		t.Fatalf("connect disposable test db %s: %v", dbName, err)
	}
	t.Cleanup(func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer closeCancel()
		_ = testConn.Close(closeCtx)
	})

	var actualDB string
	if err := testConn.QueryRow(ctx, "SELECT current_database()").Scan(&actualDB); err != nil {
		t.Fatalf("verify current_database(): %v", err)
	}
	if actualDB != dbName {
		t.Fatalf("refusing to run DDL: current_database()=%q, want disposable %q", actualDB, dbName)
	}
	return testConn, dbName
}

func TestRunInit_Integration_IsolatedDisposableDBs(t *testing.T) {
	baseDSN := os.Getenv("TEST_DATABASE_URL")
	if strings.TrimSpace(baseDSN) == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL db-init integration tests")
	}

	migrationsDir := filepath.Join("..", "..", "database", "migrations")
	seedsDir := filepath.Join("..", "..", "database", "seeds")

	execSQLFile := func(t *testing.T, ctx context.Context, conn *pgx.Conn, expectedDB, path string) {
		t.Helper()
		var cur string
		if err := conn.QueryRow(ctx, "SELECT current_database()").Scan(&cur); err != nil || cur != expectedDB {
			t.Fatalf("guard failed before DDL: current_database()=%q want %q (err=%v)", cur, expectedDB, err)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		if _, err := conn.Exec(ctx, string(b)); err != nil {
			t.Fatalf("exec %s: %v", path, err)
		}
	}

	t.Run("fresh_schema_and_recorded_rerun_passes", func(t *testing.T) {
		ctx := context.Background()
		conn, _ := withDisposableTestDB(t, baseDSN)
		if err := runInit(ctx, conn, migrationsDir, seedsDir); err != nil {
			t.Fatalf("fresh runInit failed: %v", err)
		}
		if err := runInit(ctx, conn, migrationsDir, seedsDir); err != nil {
			t.Fatalf("recorded rerun failed: %v", err)
		}
	})

	t.Run("url_query_dbname_and_database_params_never_redirect_to_source", func(t *testing.T) {
		ctx := context.Background()
		baseCfg, err := pgx.ParseConfig(baseDSN)
		if err != nil {
			t.Fatalf("parse baseDSN: %v", err)
		}
		sep := "?"
		if strings.Contains(baseDSN, "?") {
			sep = "&"
		}
		for _, param := range []string{"dbname", "database"} {
			paramDSN := fmt.Sprintf("%s%s%s=%s", baseDSN, sep, param, baseCfg.Database)
			conn, dbName := withDisposableTestDB(t, paramDSN)
			if err := runInit(ctx, conn, migrationsDir, seedsDir); err != nil {
				t.Fatalf("runInit with ?%s= failed: %v", param, err)
			}
			var cur string
			if err := conn.QueryRow(ctx, "SELECT current_database()").Scan(&cur); err != nil || cur != dbName || cur == baseCfg.Database {
				t.Fatalf("connection with ?%s= landed on wrong db: cur=%q disposable=%q source=%q", param, cur, dbName, baseCfg.Database)
			}
		}
	})

	t.Run("legacy_001_only_baselines_001_and_applies_002_003", func(t *testing.T) {
		ctx := context.Background()
		conn, dbName := withDisposableTestDB(t, baseDSN)
		execSQLFile(t, ctx, conn, dbName, filepath.Join(migrationsDir, "001_phase1_food_composition.sql"))
		if _, err := conn.Exec(ctx, `INSERT INTO food (food_name, category) VALUES ('Sentinel 001 Only', 'Test')`); err != nil {
			t.Fatalf("insert sentinel: %v", err)
		}
		if err := runInit(ctx, conn, migrationsDir, seedsDir); err != nil {
			t.Fatalf("runInit failed: %v", err)
		}
		var s1, s2, s3 string
		_ = conn.QueryRow(ctx, `SELECT source FROM schema_migrations WHERE version='001_phase1_food_composition.sql'`).Scan(&s1)
		_ = conn.QueryRow(ctx, `SELECT source FROM schema_migrations WHERE version='002_user_accounts.sql'`).Scan(&s2)
		_ = conn.QueryRow(ctx, `SELECT source FROM schema_migrations WHERE version='003_verification_and_match_guards.sql'`).Scan(&s3)
		if s1 != "baselined" || s2 != "migrated" || s3 != "migrated" {
			t.Fatalf("unexpected ledger sources: 001=%q 002=%q 003=%q", s1, s2, s3)
		}
	})

	t.Run("legacy_001_002_baselines_001_002_and_applies_003", func(t *testing.T) {
		ctx := context.Background()
		conn, dbName := withDisposableTestDB(t, baseDSN)
		execSQLFile(t, ctx, conn, dbName, filepath.Join(migrationsDir, "001_phase1_food_composition.sql"))
		execSQLFile(t, ctx, conn, dbName, filepath.Join(migrationsDir, "002_user_accounts.sql"))
		if err := runInit(ctx, conn, migrationsDir, seedsDir); err != nil {
			t.Fatalf("runInit failed: %v", err)
		}
		var s1, s2, s3 string
		_ = conn.QueryRow(ctx, `SELECT source FROM schema_migrations WHERE version='001_phase1_food_composition.sql'`).Scan(&s1)
		_ = conn.QueryRow(ctx, `SELECT source FROM schema_migrations WHERE version='002_user_accounts.sql'`).Scan(&s2)
		_ = conn.QueryRow(ctx, `SELECT source FROM schema_migrations WHERE version='003_verification_and_match_guards.sql'`).Scan(&s3)
		if s1 != "baselined" || s2 != "baselined" || s3 != "migrated" {
			t.Fatalf("unexpected ledger sources: 001=%q 002=%q 003=%q", s1, s2, s3)
		}
	})

	t.Run("legacy_003_rev_5b6d85a_upgrades_missing_index_cleanly", func(t *testing.T) {
		ctx := context.Background()
		conn, dbName := withDisposableTestDB(t, baseDSN)
		execSQLFile(t, ctx, conn, dbName, filepath.Join(migrationsDir, "001_phase1_food_composition.sql"))
		execSQLFile(t, ctx, conn, dbName, filepath.Join(migrationsDir, "002_user_accounts.sql"))
		if _, err := conn.Exec(ctx, historical003Rev5b6d85aSQL); err != nil {
			t.Fatalf("apply historical 003: %v", err)
		}
		if err := runInit(ctx, conn, migrationsDir, seedsDir); err != nil {
			t.Fatalf("runInit on 5b6d85a volume failed: %v", err)
		}
		var s3 string
		_ = conn.QueryRow(ctx, `SELECT source FROM schema_migrations WHERE version='003_verification_and_match_guards.sql'`).Scan(&s3)
		if s3 != "upgraded-from-5b6d85a" {
			t.Fatalf("expected source upgraded-from-5b6d85a, got %q", s3)
		}
		if err := runInit(ctx, conn, migrationsDir, seedsDir); err != nil {
			t.Fatalf("rerun after 5b6d85a upgrade failed: %v", err)
		}
	})

	t.Run("constraint_with_old_substring_plus_1_hour_fails_before_and_after_recording", func(t *testing.T) {
		ctx := context.Background()
		// A. Before recording (on legacy 003 5b6d85a-like volume with + interval '1 hour')
		connA, dbA := withDisposableTestDB(t, baseDSN)
		execSQLFile(t, ctx, connA, dbA, filepath.Join(migrationsDir, "001_phase1_food_composition.sql"))
		execSQLFile(t, ctx, connA, dbA, filepath.Join(migrationsDir, "002_user_accounts.sql"))
		if _, err := connA.Exec(ctx, `
			ALTER TABLE email_verification_code
			    ADD CONSTRAINT verification_code_consumed_before_expiry
			        CHECK (consumed_at IS NULL OR consumed_at <= expires_at + interval '1 hour');
		`); err != nil {
			t.Fatalf("add altered expiry constraint (A): %v", err)
		}
		err := runInit(ctx, connA, migrationsDir, seedsDir)
		if err == nil || !strings.Contains(err.Error(), "verification_code_consumed_before_expiry") {
			t.Fatalf("unrecorded altered expiry constraint must fail closed, got: %v", err)
		}
		if rec, _ := isMigrationRecorded(ctx, connA, "003_verification_and_match_guards.sql"); rec {
			t.Fatalf("drifted 003 must not be recorded")
		}

		// B. After recording
		connB, _ := withDisposableTestDB(t, baseDSN)
		if err := runInit(ctx, connB, migrationsDir, seedsDir); err != nil {
			t.Fatalf("initial runInit (B): %v", err)
		}
		if _, err := connB.Exec(ctx, `
			ALTER TABLE email_verification_code DROP CONSTRAINT verification_code_consumed_before_expiry;
			ALTER TABLE email_verification_code
			    ADD CONSTRAINT verification_code_consumed_before_expiry
			        CHECK (consumed_at IS NULL OR consumed_at <= expires_at + interval '1 hour');
		`); err != nil {
			t.Fatalf("alter expiry constraint (B): %v", err)
		}
		err = runInit(ctx, connB, migrationsDir, seedsDir)
		if err == nil || !strings.Contains(err.Error(), "schema drift detected") || !strings.Contains(err.Error(), "verification_code_consumed_before_expiry") {
			t.Fatalf("recorded altered expiry constraint must fail closed, got: %v", err)
		}
	})

	t.Run("index_predicate_with_old_substring_altered_fails_before_and_after_recording", func(t *testing.T) {
		ctx := context.Background()
		alteredIndexSQL := `
			CREATE UNIQUE INDEX food_match_no_approved_two_cycle
			    ON food_match (
			        LEAST(target_composition_id, donor_composition_id),
			        GREATEST(target_composition_id, donor_composition_id)
			    )
			    WHERE status = 'APPROVED' OR status = 'CANDIDATE';
		`

		// A. Before recording
		connA, dbA := withDisposableTestDB(t, baseDSN)
		execSQLFile(t, ctx, connA, dbA, filepath.Join(migrationsDir, "001_phase1_food_composition.sql"))
		execSQLFile(t, ctx, connA, dbA, filepath.Join(migrationsDir, "002_user_accounts.sql"))
		if _, err := connA.Exec(ctx, historical003Rev5b6d85aSQL); err != nil {
			t.Fatalf("apply constraint (A): %v", err)
		}
		if _, err := connA.Exec(ctx, alteredIndexSQL); err != nil {
			t.Fatalf("create altered index (A): %v", err)
		}
		err := runInit(ctx, connA, migrationsDir, seedsDir)
		if err == nil || !strings.Contains(err.Error(), "food_match_no_approved_two_cycle") {
			t.Fatalf("unrecorded altered index predicate must fail closed, got: %v", err)
		}
		if rec, _ := isMigrationRecorded(ctx, connA, "003_verification_and_match_guards.sql"); rec {
			t.Fatalf("drifted index 003 must not be recorded")
		}

		// B. After recording
		connB, _ := withDisposableTestDB(t, baseDSN)
		if err := runInit(ctx, connB, migrationsDir, seedsDir); err != nil {
			t.Fatalf("initial runInit (B): %v", err)
		}
		if _, err := connB.Exec(ctx, `DROP INDEX food_match_no_approved_two_cycle;`+alteredIndexSQL); err != nil {
			t.Fatalf("replace index (B): %v", err)
		}
		err = runInit(ctx, connB, migrationsDir, seedsDir)
		if err == nil || !strings.Contains(err.Error(), "schema drift detected") || !strings.Contains(err.Error(), "food_match_no_approved_two_cycle") {
			t.Fatalf("recorded altered index predicate must fail closed, got: %v", err)
		}
	})

	t.Run("broken_key_constraints_are_rejected", func(t *testing.T) {
		for _, test := range []struct {
			name       string
			alteration string
			wantError  string
		}{
			{
				name:       "missing_foreign_key",
				alteration: "ALTER TABLE food_composition DROP CONSTRAINT food_composition_food_id_fkey",
				wantError:  "missing constraint food_composition.food_composition_food_id_fkey",
			},
			{
				name: "unvalidated_foreign_key",
				alteration: `ALTER TABLE food_composition DROP CONSTRAINT food_composition_food_id_fkey;
					ALTER TABLE food_composition ADD CONSTRAINT food_composition_food_id_fkey
						FOREIGN KEY (food_id) REFERENCES food(id) ON DELETE RESTRICT NOT VALID`,
				wantError: "unvalidated constraint food_composition.food_composition_food_id_fkey",
			},
			{
				name: "wrong_foreign_key_delete_action",
				alteration: `ALTER TABLE food_composition DROP CONSTRAINT food_composition_food_id_fkey;
					ALTER TABLE food_composition ADD CONSTRAINT food_composition_food_id_fkey
						FOREIGN KEY (food_id) REFERENCES food(id) ON DELETE CASCADE`,
				wantError: "constraint food_composition.food_composition_food_id_fkey definition=",
			},
			{
				name:       "missing_primary_key",
				alteration: "ALTER TABLE nutrient_definition DROP CONSTRAINT nutrient_definition_pkey",
				wantError:  "missing constraint nutrient_definition.nutrient_definition_pkey",
			},
		} {
			t.Run(test.name, func(t *testing.T) {
				for _, stage := range []string{"baseline", "recorded"} {
					t.Run(stage, func(t *testing.T) {
						ctx := context.Background()
						conn, dbName := withDisposableTestDB(t, baseDSN)
						version := "001_phase1_food_composition.sql"
						if stage == "baseline" {
							execSQLFile(t, ctx, conn, dbName, filepath.Join(migrationsDir, version))
						} else if err := runInit(ctx, conn, migrationsDir, seedsDir); err != nil {
							t.Fatalf("initial runInit failed: %v", err)
						}
						if _, err := conn.Exec(ctx, test.alteration); err != nil {
							t.Fatalf("alter schema: %v", err)
						}
						if err := runInit(ctx, conn, migrationsDir, seedsDir); err == nil || !strings.Contains(err.Error(), test.wantError) {
							t.Fatalf("expected error containing %q, got %v", test.wantError, err)
						}
						recorded, err := isMigrationRecorded(ctx, conn, version)
						if err != nil || recorded != (stage == "recorded") {
							t.Fatalf("migration recorded=%t in %s check (err=%v)", recorded, stage, err)
						}
					})
				}
			})
		}
	})

	t.Run("index_with_different_collation_is_rejected_even_with_fillfactor", func(t *testing.T) {
		ctx := context.Background()
		conn, _ := withDisposableTestDB(t, baseDSN)
		if err := runInit(ctx, conn, migrationsDir, seedsDir); err != nil {
			t.Fatalf("initial runInit failed: %v", err)
		}
		if _, err := conn.Exec(ctx, `
			DROP INDEX food_name_idx;
			CREATE INDEX food_name_idx ON food (food_name COLLATE "C") WITH (fillfactor = 80)
		`); err != nil {
			t.Fatalf("replace index: %v", err)
		}
		if err := runInit(ctx, conn, migrationsDir, seedsDir); err == nil || !strings.Contains(err.Error(), "index food_name_idx keys=") {
			t.Fatalf("expected index collation drift to fail, got %v", err)
		}
	})

	t.Run("valid_schema_accepts_quoted_identifiers_setting", func(t *testing.T) {
		const version = "001_phase1_food_composition.sql"
		for _, stage := range []string{"fresh", "baseline", "recorded"} {
			t.Run(stage, func(t *testing.T) {
				ctx := context.Background()
				conn, dbName := withDisposableTestDB(t, baseDSN)
				switch stage {
				case "baseline":
					execSQLFile(t, ctx, conn, dbName, filepath.Join(migrationsDir, version))
				case "recorded":
					if err := runInit(ctx, conn, migrationsDir, seedsDir); err != nil {
						t.Fatalf("initial runInit failed: %v", err)
					}
				}
				if _, err := conn.Exec(ctx, "SET quote_all_identifiers TO on"); err != nil {
					t.Fatalf("set quote_all_identifiers: %v", err)
				}
				if err := runInit(ctx, conn, migrationsDir, seedsDir); err != nil {
					t.Fatalf("valid schema rejected: %v", err)
				}
			})
		}
	})

	t.Run("valid_schema_accepts_session_and_storage_settings", func(t *testing.T) {
		for _, test := range []struct {
			name string
			sql  string
		}{
			{name: "interval_style", sql: "SET IntervalStyle TO iso_8601"},
			{name: "index_fillfactor", sql: "ALTER INDEX food_name_idx SET (fillfactor = 80)"},
		} {
			t.Run(test.name, func(t *testing.T) {
				ctx := context.Background()
				conn, dbName := withDisposableTestDB(t, baseDSN)
				for _, version := range []string{"001_phase1_food_composition.sql", "002_user_accounts.sql"} {
					execSQLFile(t, ctx, conn, dbName, filepath.Join(migrationsDir, version))
				}
				for _, stage := range []string{"baseline", "recorded"} {
					if _, err := conn.Exec(ctx, test.sql); err != nil {
						t.Fatalf("%s: set PostgreSQL option: %v", stage, err)
					}
					if err := runInit(ctx, conn, migrationsDir, seedsDir); err != nil {
						t.Errorf("%s: valid schema rejected: %v", stage, err)
					}
				}
			})
		}
	})

	t.Run("semantic_drift_missing_uuid_default_on_food_id_fails_closed", func(t *testing.T) {
		ctx := context.Background()
		conn, _ := withDisposableTestDB(t, baseDSN)
		if err := runInit(ctx, conn, migrationsDir, seedsDir); err != nil {
			t.Fatalf("initial runInit failed: %v", err)
		}
		if _, err := conn.Exec(ctx, `ALTER TABLE food ALTER COLUMN id DROP DEFAULT`); err != nil {
			t.Fatalf("drop food.id default: %v", err)
		}
		if err := runInit(ctx, conn, migrationsDir, seedsDir); err == nil || !strings.Contains(err.Error(), "gen_random_uuid()") {
			t.Fatalf("expected failure mentioning gen_random_uuid(), got: %v", err)
		}
	})
}
