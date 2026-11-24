package service

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
)

const (
	SourceCodeTKPI   = "TKPI"
	BasisAmount      = 100.0
	BasisUnit        = "g"
	BasisDescription = "per 100 g edible portion"
)

var RequiredNutrientColumns = []string{
	"energy_kcal",
	"water_g",
	"protein_g",
	"total_fat_g",
	"carbohydrate_g",
	"fiber_g",
	"ash_g",
	"calcium_mg",
	"phosphorus_mg",
	"iron_mg",
	"sodium_mg",
	"potassium_mg",
	"copper_mg",
	"zinc_mg",
	"retinol_ug",
	"beta_carotene_ug",
	"total_carotene_ug",
	"thiamin_mg",
	"riboflavin_mg",
	"niacin_mg",
	"vitamin_c_mg",
}

type ImportRow struct {
	SourceFoodCode       string
	SourceFoodName       string
	Category             *string
	FoodState            *string
	SourceReference      *string
	EdiblePortionPercent *float64
	Nutrients            map[string]*float64
	OriginalRecordJSON   string
}

type ImportOptions struct {
	CSVPath       string
	VersionLabel  string
	ExpectedCount int
}

type ImportSummary struct {
	ReleaseID        string
	VersionLabel     string
	SourceFileSHA256 string
	RowsProcessed    int
	InsertedCount    int
	UpdatedCount     int
	TotalInRelease   int
	TotalFoods       int
	Activated        bool
}

type ExistingRelease struct {
	ID               string
	SourceFileSHA256 *string
	BasisAmount      float64
	BasisUnit        string
}

type CreateReleaseParams struct {
	DataSourceID     string
	VersionLabel     string
	SourceFileSHA256 string
	BasisAmount      float64
	BasisUnit        string
	BasisDescription string
	IsActive         bool
}

type ReleaseValidationStats struct {
	TotalRows     int
	DistinctCodes int
	NonEmptyFlags int
}

type ExistingImportRow struct {
	ExistingFoodID string
	Row            ImportRow
}

// ImportTxRepository defines persistence primitives executed inside a single transaction.
// It contains no business rules; all guards and activation decisions live in TKPIImportService.
type ImportTxRepository interface {
	LockDataSourceByCode(ctx context.Context, code string) (string, error)
	FindActiveReleaseVersion(ctx context.Context, dataSourceID string) (string, bool, error)
	FindReleaseBySourceAndVersion(ctx context.Context, dataSourceID, versionLabel string) (ExistingRelease, bool, error)
	CreateRelease(ctx context.Context, params CreateReleaseParams) (string, error)
	ListCompositionFoodIDsByRelease(ctx context.Context, releaseID string) (map[string]string, error)
	CreateFoodsAndCompositionsBatch(ctx context.Context, releaseID string, rows []ImportRow) error
	UpdateFoodsAndCompositionsBatch(ctx context.Context, releaseID string, rows []ExistingImportRow) error
	GetReleaseValidationStats(ctx context.Context, releaseID string) (ReleaseValidationStats, error)
	ActivateRelease(ctx context.Context, releaseID string) error
	CountFoods(ctx context.Context) (int, error)
}

// ImportRepository opens a transaction scope for TKPIImportService via callback.
type ImportRepository interface {
	WithTx(ctx context.Context, fn func(tx ImportTxRepository) error) error
}

// TKPIImportService owns all CSV validation, release/checksum/basis guards,
// idempotent upsert workflow, post-import verification, and activation rules.
type TKPIImportService struct {
	repo ImportRepository
}

func NewTKPIImportService(repo ImportRepository) *TKPIImportService {
	return &TKPIImportService{repo: repo}
}

func ParseAndValidateCSV(csvPath string, expectedCount int) ([]ImportRow, string, error) {
	rawBytes, err := os.ReadFile(csvPath)
	if err != nil {
		return nil, "", fmt.Errorf("read csv: %w", err)
	}
	sum := sha256.Sum256(rawBytes)
	fileSHA := hex.EncodeToString(sum[:])

	r := csv.NewReader(strings.NewReader(string(rawBytes)))
	r.FieldsPerRecord = -1

	header, err := r.Read()
	if err != nil {
		return nil, "", fmt.Errorf("read csv header: %w", err)
	}
	colIdx := make(map[string]int, len(header))
	for i, h := range header {
		colIdx[strings.TrimSpace(strings.TrimPrefix(h, "\ufeff"))] = i
	}

	requiredMeta := []string{"source_food_code", "source_food_name", "edible_portion_percent", "original_record"}
	for _, col := range append(requiredMeta, RequiredNutrientColumns...) {
		if _, ok := colIdx[col]; !ok {
			return nil, "", fmt.Errorf("missing required csv column: %s", col)
		}
	}

	seenCodes := make(map[string]int)
	var rows []ImportRow
	lineNum := 1
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, "", fmt.Errorf("read csv line %d: %w", lineNum+1, err)
		}
		lineNum++

		get := func(col string) string {
			idx, ok := colIdx[col]
			if !ok || idx >= len(rec) {
				return ""
			}
			return strings.TrimSpace(rec[idx])
		}

		code := get("source_food_code")
		if code == "" {
			return nil, "", fmt.Errorf("line %d: blank source_food_code", lineNum)
		}
		if prevLine, dup := seenCodes[code]; dup {
			return nil, "", fmt.Errorf("line %d: duplicate source_food_code %q (first seen on line %d)", lineNum, code, prevLine)
		}
		seenCodes[code] = lineNum

		name := get("source_food_name")
		if name == "" {
			return nil, "", fmt.Errorf("line %d (%s): blank source_food_name", lineNum, code)
		}

		bdd, err := parseNullableNonNegative(get("edible_portion_percent"), "edible_portion_percent")
		if err != nil {
			return nil, "", fmt.Errorf("line %d (%s): %w", lineNum, code, err)
		}
		if bdd != nil && (*bdd < 0 || *bdd > 100) {
			return nil, "", fmt.Errorf("line %d (%s): edible_portion_percent %.4f out of 0..100", lineNum, code, *bdd)
		}

		nutrients := make(map[string]*float64, len(RequiredNutrientColumns))
		for _, col := range RequiredNutrientColumns {
			val, err := parseNullableNonNegative(get(col), col)
			if err != nil {
				return nil, "", fmt.Errorf("line %d (%s): %w", lineNum, code, err)
			}
			nutrients[col] = val
		}

		origRaw := get("original_record")
		if origRaw == "" {
			return nil, "", fmt.Errorf("line %d (%s): missing original_record", lineNum, code)
		}
		var origObj map[string]any
		if err := json.Unmarshal([]byte(origRaw), &origObj); err != nil || origObj == nil {
			return nil, "", fmt.Errorf("line %d (%s): original_record must be a JSON object", lineNum, code)
		}
		origCanonical, err := json.Marshal(origObj)
		if err != nil {
			return nil, "", fmt.Errorf("line %d (%s): marshal original_record: %w", lineNum, code, err)
		}

		rows = append(rows, ImportRow{
			SourceFoodCode:       code,
			SourceFoodName:       name,
			Category:             nullableString(get("category")),
			FoodState:            nullableString(get("food_state")),
			SourceReference:      nullableString(get("source_reference")),
			EdiblePortionPercent: bdd,
			Nutrients:            nutrients,
			OriginalRecordJSON:   string(origCanonical),
		})
	}

	if len(rows) == 0 {
		return nil, "", errors.New("csv contains no food rows")
	}
	if expectedCount > 0 && len(rows) != expectedCount {
		return nil, "", fmt.Errorf("expected %d rows, got %d", expectedCount, len(rows))
	}

	return rows, fileSHA, nil
}

func (s *TKPIImportService) ImportPilotCSV(ctx context.Context, opts ImportOptions) (*ImportSummary, error) {
	if strings.TrimSpace(opts.VersionLabel) == "" {
		return nil, errors.New("version label must not be blank")
	}

	rows, fileSHA, err := ParseAndValidateCSV(opts.CSVPath, opts.ExpectedCount)
	if err != nil {
		return nil, err
	}

	var summary *ImportSummary
	err = s.repo.WithTx(ctx, func(tx ImportTxRepository) error {
		// Serialize imports for TKPI so release guards, writes, and activation stay atomic.
		dataSourceID, err := tx.LockDataSourceByCode(ctx, SourceCodeTKPI)
		if err != nil {
			return fmt.Errorf("lookup data_source %s: %w", SourceCodeTKPI, err)
		}

		// Guard: do not replace a different active TKPI release.
		activeVersion, hasActive, err := tx.FindActiveReleaseVersion(ctx, dataSourceID)
		if err != nil {
			return fmt.Errorf("check active TKPI release: %w", err)
		}
		if hasActive && activeVersion != opts.VersionLabel {
			return fmt.Errorf("active TKPI release %q already exists and differs from requested %q; aborting to preserve historical data", activeVersion, opts.VersionLabel)
		}

		// Find or create target release (inactive until post-import validation passes).
		existing, found, err := tx.FindReleaseBySourceAndVersion(ctx, dataSourceID, opts.VersionLabel)
		if err != nil {
			return fmt.Errorf("lookup dataset_release: %w", err)
		}

		var releaseID string
		if !found {
			releaseID, err = tx.CreateRelease(ctx, CreateReleaseParams{
				DataSourceID:     dataSourceID,
				VersionLabel:     opts.VersionLabel,
				SourceFileSHA256: fileSHA,
				BasisAmount:      BasisAmount,
				BasisUnit:        BasisUnit,
				BasisDescription: BasisDescription,
				IsActive:         false,
			})
			if err != nil {
				return fmt.Errorf("insert dataset_release: %w", err)
			}
		} else {
			if existing.SourceFileSHA256 == nil || !strings.EqualFold(*existing.SourceFileSHA256, fileSHA) {
				return fmt.Errorf("TKPI release %q has a different CSV checksum or no recorded checksum; re-import requires the original CSV", opts.VersionLabel)
			}
			if existing.BasisAmount != BasisAmount || existing.BasisUnit != BasisUnit {
				return fmt.Errorf("TKPI release %q has basis %g %s; expected %g %s", opts.VersionLabel, existing.BasisAmount, existing.BasisUnit, BasisAmount, BasisUnit)
			}
			releaseID = existing.ID
		}

		existingByCode, err := tx.ListCompositionFoodIDsByRelease(ctx, releaseID)
		if err != nil {
			return fmt.Errorf("list existing food_composition: %w", err)
		}

		toInsert := make([]ImportRow, 0, len(rows))
		toUpdate := make([]ExistingImportRow, 0, len(rows))
		for _, row := range rows {
			if existingFoodID, exists := existingByCode[row.SourceFoodCode]; exists {
				// Idempotent update reusing existing food_id avoids orphan food rows.
				toUpdate = append(toUpdate, ExistingImportRow{
					ExistingFoodID: existingFoodID,
					Row:            row,
				})
			} else {
				toInsert = append(toInsert, row)
			}
		}

		if len(toInsert) > 0 {
			if err := tx.CreateFoodsAndCompositionsBatch(ctx, releaseID, toInsert); err != nil {
				return err
			}
		}
		if len(toUpdate) > 0 {
			if err := tx.UpdateFoodsAndCompositionsBatch(ctx, releaseID, toUpdate); err != nil {
				return err
			}
		}
		insertedCount := len(toInsert)
		updatedCount := len(toUpdate)

		// Post-import in-transaction validation before activation.
		stats, err := tx.GetReleaseValidationStats(ctx, releaseID)
		if err != nil {
			return fmt.Errorf("post-import validation query: %w", err)
		}
		if stats.TotalRows != len(rows) || stats.DistinctCodes != len(rows) {
			return fmt.Errorf("post-import count mismatch: expected %d unique rows, got total=%d distinct=%d", len(rows), stats.TotalRows, stats.DistinctCodes)
		}
		if stats.NonEmptyFlags != 0 {
			return fmt.Errorf("post-import validation failed: %d rows have non-empty nutrient_flags", stats.NonEmptyFlags)
		}

		// Activate release only after all validations pass.
		if err := tx.ActivateRelease(ctx, releaseID); err != nil {
			return fmt.Errorf("activate dataset_release: %w", err)
		}

		totalFoods, err := tx.CountFoods(ctx)
		if err != nil {
			return fmt.Errorf("count food rows: %w", err)
		}

		summary = &ImportSummary{
			ReleaseID:        releaseID,
			VersionLabel:     opts.VersionLabel,
			SourceFileSHA256: fileSHA,
			RowsProcessed:    len(rows),
			InsertedCount:    insertedCount,
			UpdatedCount:     updatedCount,
			TotalInRelease:   stats.TotalRows,
			TotalFoods:       totalFoods,
			Activated:        true,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return summary, nil
}

func parseNullableNonNegative(s string, field string) (*float64, error) {
	if s == "" {
		return nil, nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return nil, fmt.Errorf("invalid numeric value for %s: %q", field, s)
	}
	if v < 0 {
		return nil, fmt.Errorf("negative value for %s: %v", field, v)
	}
	return &v, nil
}

func nullableString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
