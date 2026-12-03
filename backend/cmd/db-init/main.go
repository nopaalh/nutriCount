package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"nutricount/backend/internal/dbconfig"
)

const advisoryLockKey int64 = 742918341201

const legacy003MissingIndexSQL = `
CREATE UNIQUE INDEX food_match_no_approved_two_cycle
    ON food_match (
        LEAST(target_composition_id, donor_composition_id),
        GREATEST(target_composition_id, donor_composition_id)
    )
    WHERE status = 'APPROVED';
`

type columnSpec struct {
	table        string
	name         string
	fullType     string // pg_catalog.format_type(atttypid, atttypmod)
	notNull      bool
	exactDefault string // exact canonical pg_get_expr(adbin, adrelid) when required
}

type constraintSpec struct {
	table    string
	name     string
	conType  string // pg_constraint.contype
	exactDef string // exact canonical pg_get_constraintdef(con.oid)
}

type indexKey struct {
	Expression string
	OpClass    string
	Collation  string
}

type indexSpec struct {
	name      string
	table     string
	unique    bool
	keys      []indexKey
	predicate string // exact canonical pg_get_expr(indpred, indrelid)
}

type indexMetadata struct {
	table         string
	valid         bool
	unique        bool
	ordinaryBtree bool
	keys          []indexKey
	predicate     string
}

type migrationSpec struct {
	version     string
	tables      []string
	columns     []columnSpec
	constraints []constraintSpec
	indexes     []indexSpec
}

type queryRunner interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

var migrations = []migrationSpec{
	{
		version: "001_phase1_food_composition.sql",
		tables: []string{
			"food",
			"data_source",
			"dataset_release",
			"nutrient_definition",
			"food_composition",
			"food_match",
		},
		columns: []columnSpec{
			// food
			{table: "food", name: "id", fullType: "uuid", notNull: true, exactDefault: "gen_random_uuid()"},
			{table: "food", name: "food_name", fullType: "character varying(255)", notNull: true},
			{table: "food", name: "category", fullType: "character varying(100)", notNull: false},
			{table: "food", name: "food_state", fullType: "character varying(60)", notNull: false},
			{table: "food", name: "description", fullType: "text", notNull: false},
			{table: "food", name: "created_at", fullType: "timestamp with time zone", notNull: true, exactDefault: "now()"},
			// data_source
			{table: "data_source", name: "id", fullType: "uuid", notNull: true, exactDefault: "gen_random_uuid()"},
			{table: "data_source", name: "code", fullType: "character varying(30)", notNull: true},
			{table: "data_source", name: "name", fullType: "character varying(200)", notNull: true},
			{table: "data_source", name: "publisher", fullType: "character varying(200)", notNull: false},
			{table: "data_source", name: "priority_rank", fullType: "integer", notNull: true, exactDefault: "100"},
			{table: "data_source", name: "website", fullType: "text", notNull: false},
			// dataset_release
			{table: "dataset_release", name: "id", fullType: "uuid", notNull: true, exactDefault: "gen_random_uuid()"},
			{table: "dataset_release", name: "data_source_id", fullType: "uuid", notNull: true},
			{table: "dataset_release", name: "version_label", fullType: "character varying(100)", notNull: true},
			{table: "dataset_release", name: "publication_date", fullType: "date", notNull: false},
			{table: "dataset_release", name: "source_url", fullType: "text", notNull: false},
			{table: "dataset_release", name: "source_file_sha256", fullType: "character(64)", notNull: false},
			{table: "dataset_release", name: "basis_amount", fullType: "numeric(12,4)", notNull: true},
			{table: "dataset_release", name: "basis_unit", fullType: "character varying(30)", notNull: true},
			{table: "dataset_release", name: "basis_description", fullType: "character varying(160)", notNull: true},
			{table: "dataset_release", name: "imported_at", fullType: "timestamp with time zone", notNull: true, exactDefault: "now()"},
			{table: "dataset_release", name: "is_active", fullType: "boolean", notNull: true, exactDefault: "false"},
			// nutrient_definition
			{table: "nutrient_definition", name: "code", fullType: "character varying(60)", notNull: true},
			{table: "nutrient_definition", name: "display_name", fullType: "character varying(150)", notNull: true},
			{table: "nutrient_definition", name: "canonical_unit", fullType: "character varying(20)", notNull: true},
			{table: "nutrient_definition", name: "composition_column", fullType: "character varying(80)", notNull: true},
			{table: "nutrient_definition", name: "scientific_definition", fullType: "text", notNull: false},
			{table: "nutrient_definition", name: "is_active", fullType: "boolean", notNull: true, exactDefault: "true"},
			// food_composition (metadata + all 21 nutrients)
			{table: "food_composition", name: "id", fullType: "uuid", notNull: true, exactDefault: "gen_random_uuid()"},
			{table: "food_composition", name: "food_id", fullType: "uuid", notNull: true},
			{table: "food_composition", name: "dataset_release_id", fullType: "uuid", notNull: true},
			{table: "food_composition", name: "source_food_code", fullType: "character varying(100)", notNull: true},
			{table: "food_composition", name: "source_food_name", fullType: "character varying(255)", notNull: true},
			{table: "food_composition", name: "source_reference", fullType: "character varying(255)", notNull: false},
			{table: "food_composition", name: "edible_portion_percent", fullType: "numeric(7,4)", notNull: false},
			{table: "food_composition", name: "energy_kcal", fullType: "numeric(18,6)", notNull: false},
			{table: "food_composition", name: "water_g", fullType: "numeric(18,6)", notNull: false},
			{table: "food_composition", name: "protein_g", fullType: "numeric(18,6)", notNull: false},
			{table: "food_composition", name: "total_fat_g", fullType: "numeric(18,6)", notNull: false},
			{table: "food_composition", name: "carbohydrate_g", fullType: "numeric(18,6)", notNull: false},
			{table: "food_composition", name: "fiber_g", fullType: "numeric(18,6)", notNull: false},
			{table: "food_composition", name: "ash_g", fullType: "numeric(18,6)", notNull: false},
			{table: "food_composition", name: "calcium_mg", fullType: "numeric(18,6)", notNull: false},
			{table: "food_composition", name: "phosphorus_mg", fullType: "numeric(18,6)", notNull: false},
			{table: "food_composition", name: "iron_mg", fullType: "numeric(18,6)", notNull: false},
			{table: "food_composition", name: "sodium_mg", fullType: "numeric(18,6)", notNull: false},
			{table: "food_composition", name: "potassium_mg", fullType: "numeric(18,6)", notNull: false},
			{table: "food_composition", name: "copper_mg", fullType: "numeric(18,6)", notNull: false},
			{table: "food_composition", name: "zinc_mg", fullType: "numeric(18,6)", notNull: false},
			{table: "food_composition", name: "retinol_ug", fullType: "numeric(18,6)", notNull: false},
			{table: "food_composition", name: "beta_carotene_ug", fullType: "numeric(18,6)", notNull: false},
			{table: "food_composition", name: "total_carotene_ug", fullType: "numeric(18,6)", notNull: false},
			{table: "food_composition", name: "thiamin_mg", fullType: "numeric(18,6)", notNull: false},
			{table: "food_composition", name: "riboflavin_mg", fullType: "numeric(18,6)", notNull: false},
			{table: "food_composition", name: "niacin_mg", fullType: "numeric(18,6)", notNull: false},
			{table: "food_composition", name: "vitamin_c_mg", fullType: "numeric(18,6)", notNull: false},
			{table: "food_composition", name: "original_record", fullType: "jsonb", notNull: true},
			{table: "food_composition", name: "nutrient_flags", fullType: "jsonb", notNull: true, exactDefault: "'{}'::jsonb"},
			{table: "food_composition", name: "created_at", fullType: "timestamp with time zone", notNull: true, exactDefault: "now()"},
			// food_match
			{table: "food_match", name: "id", fullType: "uuid", notNull: true, exactDefault: "gen_random_uuid()"},
			{table: "food_match", name: "target_composition_id", fullType: "uuid", notNull: true},
			{table: "food_match", name: "donor_composition_id", fullType: "uuid", notNull: true},
			{table: "food_match", name: "status", fullType: "character varying(30)", notNull: true, exactDefault: "'CANDIDATE'::character varying"},
			{table: "food_match", name: "matching_method", fullType: "character varying(80)", notNull: true},
			{table: "food_match", name: "matching_rule_version", fullType: "character varying(60)", notNull: false},
			{table: "food_match", name: "eligible_nutrient_codes", fullType: "jsonb", notNull: true, exactDefault: "'[]'::jsonb"},
			{table: "food_match", name: "rationale", fullType: "text", notNull: false},
			{table: "food_match", name: "reviewed_by", fullType: "character varying(120)", notNull: false},
			{table: "food_match", name: "reviewed_at", fullType: "timestamp with time zone", notNull: false},
			{table: "food_match", name: "created_at", fullType: "timestamp with time zone", notNull: true, exactDefault: "now()"},
		},
		constraints: []constraintSpec{
			{table: "food", name: "food_pkey", conType: "p", exactDef: "PRIMARY KEY (id)"},
			{table: "data_source", name: "data_source_pkey", conType: "p", exactDef: "PRIMARY KEY (id)"},
			{table: "dataset_release", name: "dataset_release_pkey", conType: "p", exactDef: "PRIMARY KEY (id)"},
			{table: "dataset_release", name: "dataset_release_data_source_id_fkey", conType: "f", exactDef: "FOREIGN KEY (data_source_id) REFERENCES data_source(id) ON DELETE RESTRICT"},
			{table: "nutrient_definition", name: "nutrient_definition_pkey", conType: "p", exactDef: "PRIMARY KEY (code)"},
			{table: "food_composition", name: "food_composition_pkey", conType: "p", exactDef: "PRIMARY KEY (id)"},
			{table: "food_composition", name: "food_composition_food_id_fkey", conType: "f", exactDef: "FOREIGN KEY (food_id) REFERENCES food(id) ON DELETE RESTRICT"},
			{table: "food_composition", name: "food_composition_dataset_release_id_fkey", conType: "f", exactDef: "FOREIGN KEY (dataset_release_id) REFERENCES dataset_release(id) ON DELETE RESTRICT"},
			{table: "food_match", name: "food_match_pkey", conType: "p", exactDef: "PRIMARY KEY (id)"},
			{table: "food_match", name: "food_match_target_composition_id_fkey", conType: "f", exactDef: "FOREIGN KEY (target_composition_id) REFERENCES food_composition(id) ON DELETE RESTRICT"},
			{table: "food_match", name: "food_match_donor_composition_id_fkey", conType: "f", exactDef: "FOREIGN KEY (donor_composition_id) REFERENCES food_composition(id) ON DELETE RESTRICT"},
			{table: "food", name: "food_name_not_blank", conType: "c", exactDef: "CHECK ((btrim((food_name)::text) <> ''::text))"},
			{table: "data_source", name: "data_source_code_key", conType: "u", exactDef: "UNIQUE (code)"},
			{table: "data_source", name: "data_source_code_not_blank", conType: "c", exactDef: "CHECK ((btrim((code)::text) <> ''::text))"},
			{table: "data_source", name: "data_source_name_not_blank", conType: "c", exactDef: "CHECK ((btrim((name)::text) <> ''::text))"},
			{table: "data_source", name: "data_source_priority_positive", conType: "c", exactDef: "CHECK ((priority_rank > 0))"},
			{table: "dataset_release", name: "dataset_release_source_version_unique", conType: "u", exactDef: "UNIQUE (data_source_id, version_label)"},
			{table: "dataset_release", name: "dataset_release_basis_positive", conType: "c", exactDef: "CHECK ((basis_amount > (0)::numeric))"},
			{table: "dataset_release", name: "dataset_release_sha256_valid", conType: "c", exactDef: "CHECK (((source_file_sha256 IS NULL) OR (source_file_sha256 ~ '^[0-9A-Fa-f]{64}$'::text)))"},
			{table: "nutrient_definition", name: "nutrient_definition_composition_column_key", conType: "u", exactDef: "UNIQUE (composition_column)"},
			{table: "food_composition", name: "food_composition_release_code_unique", conType: "u", exactDef: "UNIQUE (dataset_release_id, source_food_code)"},
			{table: "food_composition", name: "food_composition_bdd_valid", conType: "c", exactDef: "CHECK (((edible_portion_percent >= (0)::numeric) AND (edible_portion_percent <= (100)::numeric)))"},
			{table: "food_composition", name: "food_composition_original_record_object", conType: "c", exactDef: "CHECK ((jsonb_typeof(original_record) = 'object'::text))"},
			{table: "food_composition", name: "food_composition_nutrient_flags_object", conType: "c", exactDef: "CHECK ((jsonb_typeof(nutrient_flags) = 'object'::text))"},
			{table: "food_composition", name: "food_composition_nutrients_nonnegative", conType: "c", exactDef: "CHECK (((energy_kcal >= (0)::numeric) AND (water_g >= (0)::numeric) AND (protein_g >= (0)::numeric) AND (total_fat_g >= (0)::numeric) AND (carbohydrate_g >= (0)::numeric) AND (fiber_g >= (0)::numeric) AND (ash_g >= (0)::numeric) AND (calcium_mg >= (0)::numeric) AND (phosphorus_mg >= (0)::numeric) AND (iron_mg >= (0)::numeric) AND (sodium_mg >= (0)::numeric) AND (potassium_mg >= (0)::numeric) AND (copper_mg >= (0)::numeric) AND (zinc_mg >= (0)::numeric) AND (retinol_ug >= (0)::numeric) AND (beta_carotene_ug >= (0)::numeric) AND (total_carotene_ug >= (0)::numeric) AND (thiamin_mg >= (0)::numeric) AND (riboflavin_mg >= (0)::numeric) AND (niacin_mg >= (0)::numeric) AND (vitamin_c_mg >= (0)::numeric)))"},
			{table: "food_match", name: "food_match_pair_unique", conType: "u", exactDef: "UNIQUE (target_composition_id, donor_composition_id)"},
			{table: "food_match", name: "food_match_not_self", conType: "c", exactDef: "CHECK ((target_composition_id <> donor_composition_id))"},
			{table: "food_match", name: "food_match_status_valid", conType: "c", exactDef: "CHECK (((status)::text = ANY ((ARRAY['CANDIDATE'::character varying, 'APPROVED'::character varying, 'REJECTED'::character varying])::text[])))"},
			{table: "food_match", name: "food_match_eligible_codes_array", conType: "c", exactDef: "CHECK ((jsonb_typeof(eligible_nutrient_codes) = 'array'::text))"},
		},
		indexes: []indexSpec{
			{
				name: "food_name_idx", table: "food",
				keys: []indexKey{
					{Expression: "food_name", OpClass: "pg_catalog.text_ops", Collation: "pg_catalog.\"default\""},
				},
			},
			{
				name: "dataset_release_one_active_per_source", table: "dataset_release", unique: true,
				keys: []indexKey{
					{Expression: "data_source_id", OpClass: "pg_catalog.uuid_ops"},
				},
				predicate: "(is_active = true)",
			},
			{
				name: "food_composition_food_id_idx", table: "food_composition",
				keys: []indexKey{
					{Expression: "food_id", OpClass: "pg_catalog.uuid_ops"},
				},
			},
			{
				name: "food_match_target_status_idx", table: "food_match",
				keys: []indexKey{
					{Expression: "target_composition_id", OpClass: "pg_catalog.uuid_ops"},
					{Expression: "status", OpClass: "pg_catalog.text_ops", Collation: "pg_catalog.\"default\""},
				},
			},
			{
				name: "food_match_donor_idx", table: "food_match",
				keys: []indexKey{
					{Expression: "donor_composition_id", OpClass: "pg_catalog.uuid_ops"},
				},
			},
		},
	},
	{
		version: "002_user_accounts.sql",
		tables: []string{
			"app_user",
			"email_verification_code",
		},
		columns: []columnSpec{
			{table: "app_user", name: "id", fullType: "uuid", notNull: true, exactDefault: "gen_random_uuid()"},
			{table: "app_user", name: "username", fullType: "character varying(30)", notNull: true},
			{table: "app_user", name: "email", fullType: "character varying(254)", notNull: true},
			{table: "app_user", name: "password_hash", fullType: "text", notNull: true},
			{table: "app_user", name: "email_verified_at", fullType: "timestamp with time zone", notNull: false},
			{table: "app_user", name: "created_at", fullType: "timestamp with time zone", notNull: true, exactDefault: "now()"},
			{table: "email_verification_code", name: "id", fullType: "uuid", notNull: true, exactDefault: "gen_random_uuid()"},
			{table: "email_verification_code", name: "user_id", fullType: "uuid", notNull: true},
			{table: "email_verification_code", name: "code_hash", fullType: "bytea", notNull: true},
			{table: "email_verification_code", name: "created_at", fullType: "timestamp with time zone", notNull: true, exactDefault: "now()"},
			{table: "email_verification_code", name: "expires_at", fullType: "timestamp with time zone", notNull: true, exactDefault: "(now() + '00:05:00'::interval)"},
			{table: "email_verification_code", name: "attempts", fullType: "smallint", notNull: true, exactDefault: "0"},
			{table: "email_verification_code", name: "consumed_at", fullType: "timestamp with time zone", notNull: false},
			{table: "email_verification_code", name: "revoked_at", fullType: "timestamp with time zone", notNull: false},
		},
		constraints: []constraintSpec{
			{table: "app_user", name: "app_user_pkey", conType: "p", exactDef: "PRIMARY KEY (id)"},
			{table: "email_verification_code", name: "email_verification_code_pkey", conType: "p", exactDef: "PRIMARY KEY (id)"},
			{table: "email_verification_code", name: "email_verification_code_user_id_fkey", conType: "f", exactDef: "FOREIGN KEY (user_id) REFERENCES app_user(id) ON DELETE CASCADE"},
			{table: "app_user", name: "app_user_username_format", conType: "c", exactDef: "CHECK (((username)::text ~ '^[A-Za-z0-9_]{3,30}$'::text))"},
			{table: "app_user", name: "app_user_email_not_blank", conType: "c", exactDef: "CHECK ((((email)::text = btrim((email)::text)) AND ((email)::text <> ''::text)))"},
			{table: "app_user", name: "app_user_password_hash_not_blank", conType: "c", exactDef: "CHECK ((btrim(password_hash) <> ''::text))"},
			{table: "app_user", name: "app_user_verification_after_creation", conType: "c", exactDef: "CHECK (((email_verified_at IS NULL) OR (email_verified_at >= created_at)))"},
			{table: "email_verification_code", name: "verification_code_hash_length", conType: "c", exactDef: "CHECK ((octet_length(code_hash) = 32))"},
			{table: "email_verification_code", name: "verification_code_expiry", conType: "c", exactDef: "CHECK ((expires_at = (created_at + '00:05:00'::interval)))"},
			{table: "email_verification_code", name: "verification_code_attempts", conType: "c", exactDef: "CHECK (((attempts >= 0) AND (attempts <= 5)))"},
			{table: "email_verification_code", name: "verification_code_consumed_after_creation", conType: "c", exactDef: "CHECK (((consumed_at IS NULL) OR (consumed_at >= created_at)))"},
			{table: "email_verification_code", name: "verification_code_revoked_after_creation", conType: "c", exactDef: "CHECK (((revoked_at IS NULL) OR (revoked_at >= created_at)))"},
			{table: "email_verification_code", name: "verification_code_one_final_state", conType: "c", exactDef: "CHECK (((consumed_at IS NULL) OR (revoked_at IS NULL)))"},
		},
		indexes: []indexSpec{
			{
				name: "app_user_username_unique", table: "app_user", unique: true,
				keys: []indexKey{
					{Expression: "lower(((username)::text COLLATE \"C\"))", OpClass: "pg_catalog.text_ops", Collation: "pg_catalog.\"C\""},
				},
			},
			{
				name: "app_user_email_unique", table: "app_user", unique: true,
				keys: []indexKey{
					{Expression: "lower(((email)::text COLLATE \"C\"))", OpClass: "pg_catalog.text_ops", Collation: "pg_catalog.\"C\""},
				},
			},
			{
				name: "verification_code_one_open_per_user", table: "email_verification_code", unique: true,
				keys: []indexKey{
					{Expression: "user_id", OpClass: "pg_catalog.uuid_ops"},
				},
				predicate: "((consumed_at IS NULL) AND (revoked_at IS NULL))",
			},
		},
	},
	{
		version: "003_verification_and_match_guards.sql",
		constraints: []constraintSpec{
			{
				table:    "email_verification_code",
				name:     "verification_code_consumed_before_expiry",
				conType:  "c",
				exactDef: "CHECK (((consumed_at IS NULL) OR (consumed_at <= expires_at)))",
			},
		},
		indexes: []indexSpec{
			{
				name: "food_match_no_approved_two_cycle", table: "food_match", unique: true,
				keys: []indexKey{
					{Expression: "LEAST(target_composition_id, donor_composition_id)", OpClass: "pg_catalog.uuid_ops"},
					{Expression: "GREATEST(target_composition_id, donor_composition_id)", OpClass: "pg_catalog.uuid_ops"},
				},
				predicate: "((status)::text = 'APPROVED'::text)",
			},
		},
	},
}

var seeds = []string{
	"001_data_sources.sql",
	"002_nutrient_definitions.sql",
}

func main() {
	migrationsDir := flag.String("migrations-dir", "/app/database/migrations", "Directory containing SQL migration files")
	seedsDir := flag.String("seeds-dir", "/app/database/seeds", "Directory containing SQL seed files")
	flag.Parse()

	dsn, err := dbconfig.ResolveDSN(dbconfig.Options{AllowDotEnv: false})
	if err != nil {
		fmt.Fprintf(os.Stderr, "db-init error: database connection not configured (%v; set DATABASE_URL or POSTGRES_PASSWORD)\n", err)
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		fmt.Fprintf(os.Stderr, "db-init error: connect postgres: %v\n", err)
		os.Exit(1)
	}
	defer conn.Close(ctx)

	if err := runInit(ctx, conn, *migrationsDir, *seedsDir); err != nil {
		fmt.Fprintf(os.Stderr, "db-init error: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("db-init: migrations and seeds are up to date")
}

func runInit(ctx context.Context, conn *pgx.Conn, migrationsDir, seedsDir string) error {
	if _, err := conn.Exec(ctx, "SET search_path TO public"); err != nil {
		return fmt.Errorf("set search_path: %w", err)
	}
	// Keep PostgreSQL's metadata rendering consistent with the schema contract.
	if _, err := conn.Exec(ctx, "SET IntervalStyle TO postgres"); err != nil {
		return fmt.Errorf("set IntervalStyle: %w", err)
	}
	if _, err := conn.Exec(ctx, "SET quote_all_identifiers TO off"); err != nil {
		return fmt.Errorf("set quote_all_identifiers: %w", err)
	}
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", advisoryLockKey); err != nil {
		return fmt.Errorf("acquire advisory lock: %w", err)
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = conn.Exec(unlockCtx, "SELECT pg_advisory_unlock($1)", advisoryLockKey)
	}()

	if err := ensureLedgerTables(ctx, conn); err != nil {
		return err
	}

	for _, spec := range migrations {
		recorded, err := isMigrationRecorded(ctx, conn, spec.version)
		if err != nil {
			return fmt.Errorf("check ledger for %s: %w", spec.version, err)
		}

		if recorded {
			issues, err := validateContract(ctx, conn, spec)
			if err != nil {
				return fmt.Errorf("validate recorded migration %s: %w", spec.version, err)
			}
			if len(issues) > 0 {
				return fmt.Errorf(
					"schema drift detected for recorded migration %s: %s; manual inspection required",
					spec.version,
					strings.Join(issues, "; "),
				)
			}
			fmt.Printf("db-init: migration %s already recorded and verified\n", spec.version)
			continue
		}

		presentTop, err := detectTopLevelPresence(ctx, conn, spec)
		if err != nil {
			return fmt.Errorf("inspect presence for %s: %w", spec.version, err)
		}

		if len(presentTop) == 0 {
			sqlPath := filepath.Join(migrationsDir, spec.version)
			sqlBytes, err := os.ReadFile(sqlPath)
			if err != nil {
				return fmt.Errorf("read migration %s: %w", sqlPath, err)
			}
			if err := applyMigration(ctx, conn, spec, string(sqlBytes)); err != nil {
				return fmt.Errorf("apply migration %s: %w", spec.version, err)
			}
			fmt.Printf("db-init: migration %s applied and verified\n", spec.version)
			continue
		}

		// Special case: historical 003 from commit 5b6d85a had only the exact expiry constraint
		// without food_match_no_approved_two_cycle. Upgrade cleanly in a transaction without
		// modifying existing data.
		if spec.version == "003_verification_and_match_guards.sql" {
			upgraded, err := tryUpgradeLegacy003(ctx, conn, spec)
			if err != nil {
				return err
			}
			if upgraded {
				fmt.Printf("db-init: legacy 003 (5b6d85a) upgraded with missing index and verified\n")
				continue
			}
		}

		issues, err := validateContract(ctx, conn, spec)
		if err != nil {
			return fmt.Errorf("validate existing schema for %s: %w", spec.version, err)
		}
		if len(issues) == 0 {
			if err := recordBaselinedMigration(ctx, conn, spec.version); err != nil {
				return fmt.Errorf("baseline %s: %w", spec.version, err)
			}
			fmt.Printf("db-init: migration %s verified on existing volume, baselined\n", spec.version)
			continue
		}

		return fmt.Errorf(
			"ambiguous/partial schema for migration %s: present=[%s] contract_issues=[%s]; manual inspection required",
			spec.version,
			strings.Join(presentTop, ", "),
			strings.Join(issues, "; "),
		)
	}

	for _, seedFile := range seeds {
		sqlPath := filepath.Join(seedsDir, seedFile)
		sqlBytes, err := os.ReadFile(sqlPath)
		if err != nil {
			return fmt.Errorf("read seed %s: %w", sqlPath, err)
		}
		if err := applySeed(ctx, conn, seedFile, string(sqlBytes)); err != nil {
			return fmt.Errorf("apply seed %s: %w", seedFile, err)
		}
		fmt.Printf("db-init: seed %s ensured\n", seedFile)
	}

	return nil
}

// tryUpgradeLegacy003 detects a volume that applied the earlier 5b6d85a revision of
// 003_verification_and_match_guards.sql (exact canonical expiry constraint, missing
// the 2-way borrowing cycle unique index) and adds only the missing index in a transaction.
func tryUpgradeLegacy003(ctx context.Context, conn *pgx.Conn, spec migrationSpec) (bool, error) {
	conIssues, err := validateConstraints(ctx, conn, spec.constraints)
	if err != nil {
		return false, fmt.Errorf("check legacy 003 constraint: %w", err)
	}
	if len(conIssues) > 0 {
		return false, nil
	}

	_, idxExists, err := indexState(ctx, conn, "food_match_no_approved_two_cycle")
	if err != nil {
		return false, fmt.Errorf("check legacy 003 index: %w", err)
	}
	if idxExists {
		return false, nil
	}

	tx, err := conn.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, legacy003MissingIndexSQL); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return false, fmt.Errorf(
				"cannot upgrade legacy 003 (5b6d85a): existing APPROVED rows in food_match violate the 2-way borrowing cycle uniqueness constraint (index food_match_no_approved_two_cycle); resolve conflicting approved pairs manually without dropping data: %w",
				err,
			)
		}
		return false, fmt.Errorf("upgrade legacy 003 (create index food_match_no_approved_two_cycle): %w", err)
	}

	issues, err := validateContract(ctx, tx, spec)
	if err != nil {
		return false, fmt.Errorf("validate upgraded 003 contract: %w", err)
	}
	if len(issues) > 0 {
		return false, fmt.Errorf("post-upgrade 003 contract mismatch: %s", strings.Join(issues, "; "))
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO schema_migrations (version, source)
		VALUES ($1, 'upgraded-from-5b6d85a')
	`, spec.version); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

func ensureLedgerTables(ctx context.Context, conn *pgx.Conn) error {
	_, err := conn.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT now(),
			source TEXT NOT NULL DEFAULT 'migrated'
		);
		CREATE TABLE IF NOT EXISTS schema_seeds (
			name TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
		);
	`)
	if err != nil {
		return fmt.Errorf("ensure ledger tables: %w", err)
	}
	return nil
}

func isMigrationRecorded(ctx context.Context, q queryRunner, version string) (bool, error) {
	var exists bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)`, version).Scan(&exists)
	return exists, err
}

func detectTopLevelPresence(ctx context.Context, q queryRunner, spec migrationSpec) ([]string, error) {
	var present []string
	for _, tbl := range spec.tables {
		ok, err := tableExists(ctx, q, tbl)
		if err != nil {
			return nil, err
		}
		if ok {
			present = append(present, "table:"+tbl)
		}
	}
	for _, con := range spec.constraints {
		ok, _, _, _, err := constraintState(ctx, q, con.table, con.name)
		if err != nil {
			return nil, err
		}
		if ok {
			present = append(present, fmt.Sprintf("constraint:%s.%s", con.table, con.name))
		}
	}
	for _, idx := range spec.indexes {
		_, ok, err := indexState(ctx, q, idx.name)
		if err != nil {
			return nil, err
		}
		if ok {
			present = append(present, "index:"+idx.name)
		}
	}
	return present, nil
}

func validateContract(ctx context.Context, q queryRunner, spec migrationSpec) ([]string, error) {
	var issues []string

	for _, tbl := range spec.tables {
		ok, err := tableExists(ctx, q, tbl)
		if err != nil {
			return nil, err
		}
		if !ok {
			issues = append(issues, "missing table "+tbl)
		}
	}

	for _, col := range spec.columns {
		actualType, notNull, defaultExpr, ok, err := columnMetadata(ctx, q, col.table, col.name)
		if err != nil {
			return nil, err
		}
		if !ok {
			issues = append(issues, fmt.Sprintf("missing column %s.%s", col.table, col.name))
			continue
		}
		if actualType != col.fullType {
			issues = append(issues, fmt.Sprintf("column %s.%s type=%q want=%q", col.table, col.name, actualType, col.fullType))
		}
		if notNull != col.notNull {
			issues = append(issues, fmt.Sprintf("column %s.%s not_null=%t want=%t", col.table, col.name, notNull, col.notNull))
		}
		if col.exactDefault != "" && defaultExpr != col.exactDefault {
			issues = append(issues, fmt.Sprintf("column %s.%s default=%q want=%q", col.table, col.name, defaultExpr, col.exactDefault))
		}
	}

	conIssues, err := validateConstraints(ctx, q, spec.constraints)
	if err != nil {
		return nil, err
	}
	issues = append(issues, conIssues...)

	for _, idx := range spec.indexes {
		actual, ok, err := indexState(ctx, q, idx.name)
		if err != nil {
			return nil, err
		}
		if !ok {
			issues = append(issues, "missing index "+idx.name)
			continue
		}
		if !actual.valid {
			issues = append(issues, "invalid/not-ready index "+idx.name)
		}
		if actual.table != idx.table {
			issues = append(issues, fmt.Sprintf("index %s on table %q want %q", idx.name, actual.table, idx.table))
		}
		if actual.unique != idx.unique {
			issues = append(issues, fmt.Sprintf("index %s unique=%t want=%t", idx.name, actual.unique, idx.unique))
		}
		if !actual.ordinaryBtree {
			issues = append(issues, fmt.Sprintf("index %s must use btree with default ordering and null handling, without included columns", idx.name))
		}
		if !slices.Equal(actual.keys, idx.keys) {
			issues = append(issues, fmt.Sprintf("index %s keys=%+v want=%+v", idx.name, actual.keys, idx.keys))
		}
		if actual.predicate != idx.predicate {
			issues = append(issues, fmt.Sprintf("index %s predicate=%q want=%q", idx.name, actual.predicate, idx.predicate))
		}
	}

	return issues, nil
}

func validateConstraints(ctx context.Context, q queryRunner, specs []constraintSpec) ([]string, error) {
	var issues []string
	for _, con := range specs {
		ok, validated, conType, conDef, err := constraintState(ctx, q, con.table, con.name)
		if err != nil {
			return nil, err
		}
		if !ok {
			issues = append(issues, fmt.Sprintf("missing constraint %s.%s", con.table, con.name))
			continue
		}
		if !validated {
			issues = append(issues, fmt.Sprintf("unvalidated constraint %s.%s", con.table, con.name))
		}
		if con.conType != "" && conType != con.conType {
			issues = append(issues, fmt.Sprintf("constraint %s.%s type=%q want=%q", con.table, con.name, conType, con.conType))
		}
		if conDef != con.exactDef {
			issues = append(issues, fmt.Sprintf("constraint %s.%s definition=%q want=%q", con.table, con.name, conDef, con.exactDef))
		}
	}
	return issues, nil
}

func tableExists(ctx context.Context, q queryRunner, name string) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM pg_class c
			JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = 'public' AND c.relkind = 'r' AND c.relname = $1
		)
	`, name).Scan(&ok)
	return ok, err
}

func columnMetadata(ctx context.Context, q queryRunner, tableName, colName string) (fullType string, notNull bool, defaultExpr string, exists bool, err error) {
	err = q.QueryRow(ctx, `
		SELECT
			pg_catalog.format_type(a.atttypid, a.atttypmod),
			a.attnotnull,
			COALESCE(pg_get_expr(d.adbin, d.adrelid), '')
		FROM pg_attribute a
		JOIN pg_class c ON c.oid = a.attrelid
		JOIN pg_namespace n ON n.oid = c.relnamespace
		LEFT JOIN pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
		WHERE n.nspname = 'public'
		  AND c.relkind = 'r'
		  AND c.relname = $1
		  AND a.attname = $2
		  AND a.attnum > 0
		  AND NOT a.attisdropped
	`, tableName, colName).Scan(&fullType, &notNull, &defaultExpr)
	if err == pgx.ErrNoRows {
		return "", false, "", false, nil
	}
	if err != nil {
		return "", false, "", false, err
	}
	return fullType, notNull, defaultExpr, true, nil
}

func constraintState(ctx context.Context, q queryRunner, tableName, conName string) (exists bool, validated bool, conType string, conDef string, err error) {
	err = q.QueryRow(ctx, `
		SELECT con.convalidated, con.contype::text, pg_get_constraintdef(con.oid)
		FROM pg_constraint con
		JOIN pg_class rel ON rel.oid = con.conrelid
		JOIN pg_namespace n ON n.oid = rel.relnamespace
		WHERE n.nspname = 'public' AND rel.relname = $1 AND con.conname = $2
	`, tableName, conName).Scan(&validated, &conType, &conDef)
	if err == pgx.ErrNoRows {
		return false, false, "", "", nil
	}
	if err != nil {
		return false, false, "", "", err
	}
	return true, validated, conType, conDef, nil
}

func indexState(ctx context.Context, q queryRunner, idxName string) (indexMetadata, bool, error) {
	var actual indexMetadata
	// The per-column deparser gives the expression only. Read opclasses,
	// collations and ordering separately, without physical storage options.
	err := q.QueryRow(ctx, `
		SELECT
			tbl.relname,
			(ix.indisvalid AND ix.indisready AND ix.indislive),
			ix.indisunique,
			(am.amname = 'btree' AND NOT ix.indnullsnotdistinct AND NOT ix.indisexclusion
				AND ix.indimmediate AND ix.indnkeyatts = ix.indnatts
				AND 0::smallint = ALL(ix.indoption)),
			(
				SELECT jsonb_agg(jsonb_build_object(
					'Expression', pg_get_indexdef(idx.oid, key.pos, false),
					'OpClass', CASE WHEN opc.oid IS NULL THEN '' ELSE format('%I.%I', opns.nspname, opc.opcname) END,
					'Collation', CASE WHEN coll.oid IS NULL THEN '' ELSE format('%I.%I', collns.nspname, coll.collname) END
				) ORDER BY key.pos)
				FROM generate_series(1, ix.indnatts) AS key(pos)
				LEFT JOIN pg_opclass opc ON opc.oid = ix.indclass[key.pos - 1]
				LEFT JOIN pg_namespace opns ON opns.oid = opc.opcnamespace
				LEFT JOIN pg_collation coll ON coll.oid = ix.indcollation[key.pos - 1]
				LEFT JOIN pg_namespace collns ON collns.oid = coll.collnamespace
			),
			COALESCE(pg_get_expr(ix.indpred, ix.indrelid), '')
		FROM pg_index ix
		JOIN pg_class idx ON idx.oid = ix.indexrelid
		JOIN pg_class tbl ON tbl.oid = ix.indrelid
		JOIN pg_namespace n ON n.oid = idx.relnamespace
		JOIN pg_am am ON am.oid = idx.relam
		WHERE n.nspname = 'public' AND idx.relkind = 'i' AND idx.relname = $1
	`, idxName).Scan(&actual.table, &actual.valid, &actual.unique, &actual.ordinaryBtree, &actual.keys, &actual.predicate)
	if err == pgx.ErrNoRows {
		return indexMetadata{}, false, nil
	}
	return actual, err == nil, err
}

func recordBaselinedMigration(ctx context.Context, conn *pgx.Conn, version string) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		INSERT INTO schema_migrations (version, source)
		VALUES ($1, 'baselined')
		ON CONFLICT (version) DO NOTHING
	`, version); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func applyMigration(ctx context.Context, conn *pgx.Conn, spec migrationSpec, sqlText string) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, sqlText); err != nil {
		return err
	}
	issues, err := validateContract(ctx, tx, spec)
	if err != nil {
		return fmt.Errorf("post-apply contract check failed: %w", err)
	}
	if len(issues) > 0 {
		return fmt.Errorf("post-apply contract mismatch for %s: %s", spec.version, strings.Join(issues, "; "))
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO schema_migrations (version, source)
		VALUES ($1, 'migrated')
	`, spec.version); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func applySeed(ctx context.Context, conn *pgx.Conn, name, sqlText string) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, sqlText); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO schema_seeds (name)
		VALUES ($1)
		ON CONFLICT (name) DO NOTHING
	`, name); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
