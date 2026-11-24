package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"nutricount/backend/internal/service"
)

// TKPIImportRepository implements transactional PostgreSQL persistence for TKPIImportService.
// It contains zero business rules; validation, guards, and activation timing live in service.
type TKPIImportRepository struct {
	conn *pgx.Conn
}

func NewTKPIImportRepository(conn *pgx.Conn) *TKPIImportRepository {
	return &TKPIImportRepository{conn: conn}
}

func (r *TKPIImportRepository) WithTx(ctx context.Context, fn func(tx service.ImportTxRepository) error) error {
	pgTx, err := r.conn.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() {
		_ = pgTx.Rollback(ctx)
	}()

	if err := fn(&tkpiImportTxRepository{tx: pgTx}); err != nil {
		return err
	}
	if err := pgTx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	return nil
}

type tkpiImportTxRepository struct {
	tx pgx.Tx
}

func (r *tkpiImportTxRepository) LockDataSourceByCode(ctx context.Context, code string) (string, error) {
	var dataSourceID string
	err := r.tx.QueryRow(ctx, `SELECT id::text FROM data_source WHERE code = $1 FOR UPDATE`, code).Scan(&dataSourceID)
	if err != nil {
		return "", err
	}
	return dataSourceID, nil
}

func (r *tkpiImportTxRepository) FindActiveReleaseVersion(ctx context.Context, dataSourceID string) (string, bool, error) {
	var activeVersion string
	err := r.tx.QueryRow(ctx, `
		SELECT version_label
		FROM dataset_release
		WHERE data_source_id = $1::uuid AND is_active = true
	`, dataSourceID).Scan(&activeVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return activeVersion, true, nil
}

func (r *tkpiImportTxRepository) FindReleaseBySourceAndVersion(ctx context.Context, dataSourceID, versionLabel string) (service.ExistingRelease, bool, error) {
	var rel service.ExistingRelease
	err := r.tx.QueryRow(ctx, `
		SELECT id::text, source_file_sha256, basis_amount::double precision, basis_unit
		FROM dataset_release
		WHERE data_source_id = $1::uuid AND version_label = $2
	`, dataSourceID, versionLabel).Scan(&rel.ID, &rel.SourceFileSHA256, &rel.BasisAmount, &rel.BasisUnit)
	if errors.Is(err, pgx.ErrNoRows) {
		return service.ExistingRelease{}, false, nil
	}
	if err != nil {
		return service.ExistingRelease{}, false, err
	}
	return rel, true, nil
}

func (r *tkpiImportTxRepository) CreateRelease(ctx context.Context, params service.CreateReleaseParams) (string, error) {
	var releaseID string
	err := r.tx.QueryRow(ctx, `
		INSERT INTO dataset_release (
			data_source_id,
			version_label,
			source_file_sha256,
			basis_amount,
			basis_unit,
			basis_description,
			is_active
		)
		VALUES ($1::uuid, $2, $3, $4, $5, $6, $7)
		RETURNING id::text
	`,
		params.DataSourceID,
		params.VersionLabel,
		params.SourceFileSHA256,
		params.BasisAmount,
		params.BasisUnit,
		params.BasisDescription,
		params.IsActive,
	).Scan(&releaseID)
	if err != nil {
		return "", err
	}
	return releaseID, nil
}

func (r *tkpiImportTxRepository) ListCompositionFoodIDsByRelease(ctx context.Context, releaseID string) (map[string]string, error) {
	rows, err := r.tx.Query(ctx, `
		SELECT source_food_code, food_id::text
		FROM food_composition
		WHERE dataset_release_id = $1::uuid
	`, releaseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]string)
	for rows.Next() {
		var code, foodID string
		if err := rows.Scan(&code, &foodID); err != nil {
			return nil, err
		}
		out[code] = foodID
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *tkpiImportTxRepository) CreateFoodsAndCompositionsBatch(ctx context.Context, releaseID string, rows []service.ImportRow) error {
	if len(rows) == 0 {
		return nil
	}

	foodBatch := &pgx.Batch{}
	for _, row := range rows {
		foodBatch.Queue(`
			INSERT INTO food (food_name, category, food_state)
			VALUES ($1, $2, $3)
			RETURNING id::text
		`, row.SourceFoodName, row.Category, row.FoodState)
	}

	foodIDs := make([]string, len(rows))
	br := r.tx.SendBatch(ctx, foodBatch)
	for i, row := range rows {
		if err := br.QueryRow().Scan(&foodIDs[i]); err != nil {
			_ = br.Close()
			return fmt.Errorf("insert food %s: %w", row.SourceFoodCode, err)
		}
	}
	if err := br.Close(); err != nil {
		return fmt.Errorf("close food insert batch: %w", err)
	}

	compBatch := &pgx.Batch{}
	for i, row := range rows {
		compBatch.Queue(`
			INSERT INTO food_composition (
				food_id,
				dataset_release_id,
				source_food_code,
				source_food_name,
				source_reference,
				edible_portion_percent,
				energy_kcal, water_g, protein_g, total_fat_g, carbohydrate_g, fiber_g, ash_g,
				calcium_mg, phosphorus_mg, iron_mg, sodium_mg, potassium_mg, copper_mg, zinc_mg,
				retinol_ug, beta_carotene_ug, total_carotene_ug,
				thiamin_mg, riboflavin_mg, niacin_mg, vitamin_c_mg,
				original_record,
				nutrient_flags
			)
			VALUES (
				$1::uuid, $2::uuid, $3, $4, $5, $6,
				$7, $8, $9, $10, $11, $12, $13,
				$14, $15, $16, $17, $18, $19, $20,
				$21, $22, $23,
				$24, $25, $26, $27,
				$28::jsonb,
				'{}'::jsonb
			)
		`,
			foodIDs[i], releaseID, row.SourceFoodCode, row.SourceFoodName, row.SourceReference, row.EdiblePortionPercent,
			row.Nutrients["energy_kcal"], row.Nutrients["water_g"], row.Nutrients["protein_g"], row.Nutrients["total_fat_g"],
			row.Nutrients["carbohydrate_g"], row.Nutrients["fiber_g"], row.Nutrients["ash_g"],
			row.Nutrients["calcium_mg"], row.Nutrients["phosphorus_mg"], row.Nutrients["iron_mg"], row.Nutrients["sodium_mg"],
			row.Nutrients["potassium_mg"], row.Nutrients["copper_mg"], row.Nutrients["zinc_mg"],
			row.Nutrients["retinol_ug"], row.Nutrients["beta_carotene_ug"], row.Nutrients["total_carotene_ug"],
			row.Nutrients["thiamin_mg"], row.Nutrients["riboflavin_mg"], row.Nutrients["niacin_mg"], row.Nutrients["vitamin_c_mg"],
			row.OriginalRecordJSON,
		)
	}

	cbr := r.tx.SendBatch(ctx, compBatch)
	for _, row := range rows {
		if _, err := cbr.Exec(); err != nil {
			_ = cbr.Close()
			return fmt.Errorf("insert food_composition %s: %w", row.SourceFoodCode, err)
		}
	}
	if err := cbr.Close(); err != nil {
		return fmt.Errorf("close food_composition insert batch: %w", err)
	}
	return nil
}

func (r *tkpiImportTxRepository) UpdateFoodsAndCompositionsBatch(ctx context.Context, releaseID string, items []service.ExistingImportRow) error {
	if len(items) == 0 {
		return nil
	}

	batch := &pgx.Batch{}
	for _, item := range items {
		row := item.Row
		batch.Queue(`
			UPDATE food
			SET food_name = $2,
				category = $3,
				food_state = $4
			WHERE id = $1::uuid
		`, item.ExistingFoodID, row.SourceFoodName, row.Category, row.FoodState)

		batch.Queue(`
			UPDATE food_composition
			SET source_food_name = $3,
				source_reference = $4,
				edible_portion_percent = $5,
				energy_kcal = $6, water_g = $7, protein_g = $8, total_fat_g = $9, carbohydrate_g = $10, fiber_g = $11, ash_g = $12,
				calcium_mg = $13, phosphorus_mg = $14, iron_mg = $15, sodium_mg = $16, potassium_mg = $17, copper_mg = $18, zinc_mg = $19,
				retinol_ug = $20, beta_carotene_ug = $21, total_carotene_ug = $22,
				thiamin_mg = $23, riboflavin_mg = $24, niacin_mg = $25, vitamin_c_mg = $26,
				original_record = $27::jsonb,
				nutrient_flags = '{}'::jsonb
			WHERE dataset_release_id = $1::uuid AND source_food_code = $2
		`,
			releaseID, row.SourceFoodCode, row.SourceFoodName, row.SourceReference, row.EdiblePortionPercent,
			row.Nutrients["energy_kcal"], row.Nutrients["water_g"], row.Nutrients["protein_g"], row.Nutrients["total_fat_g"],
			row.Nutrients["carbohydrate_g"], row.Nutrients["fiber_g"], row.Nutrients["ash_g"],
			row.Nutrients["calcium_mg"], row.Nutrients["phosphorus_mg"], row.Nutrients["iron_mg"], row.Nutrients["sodium_mg"],
			row.Nutrients["potassium_mg"], row.Nutrients["copper_mg"], row.Nutrients["zinc_mg"],
			row.Nutrients["retinol_ug"], row.Nutrients["beta_carotene_ug"], row.Nutrients["total_carotene_ug"],
			row.Nutrients["thiamin_mg"], row.Nutrients["riboflavin_mg"], row.Nutrients["niacin_mg"], row.Nutrients["vitamin_c_mg"],
			row.OriginalRecordJSON,
		)
	}

	br := r.tx.SendBatch(ctx, batch)
	for _, item := range items {
		if _, err := br.Exec(); err != nil {
			_ = br.Close()
			return fmt.Errorf("update food %s: %w", item.Row.SourceFoodCode, err)
		}
		if _, err := br.Exec(); err != nil {
			_ = br.Close()
			return fmt.Errorf("update food_composition %s: %w", item.Row.SourceFoodCode, err)
		}
	}
	if err := br.Close(); err != nil {
		return fmt.Errorf("close update batch: %w", err)
	}
	return nil
}

func (r *tkpiImportTxRepository) GetReleaseValidationStats(ctx context.Context, releaseID string) (service.ReleaseValidationStats, error) {
	var stats service.ReleaseValidationStats
	err := r.tx.QueryRow(ctx, `
		SELECT
			count(*),
			count(DISTINCT source_food_code),
			count(*) FILTER (WHERE nutrient_flags <> '{}'::jsonb)
		FROM food_composition
		WHERE dataset_release_id = $1::uuid
	`, releaseID).Scan(&stats.TotalRows, &stats.DistinctCodes, &stats.NonEmptyFlags)
	if err != nil {
		return service.ReleaseValidationStats{}, err
	}
	return stats, nil
}

func (r *tkpiImportTxRepository) ActivateRelease(ctx context.Context, releaseID string) error {
	_, err := r.tx.Exec(ctx, `UPDATE dataset_release SET is_active = true WHERE id = $1::uuid`, releaseID)
	return err
}

func (r *tkpiImportTxRepository) CountFoods(ctx context.Context) (int, error) {
	var total int
	err := r.tx.QueryRow(ctx, `SELECT count(*) FROM food`).Scan(&total)
	return total, err
}
