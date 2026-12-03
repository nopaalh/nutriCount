package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nutricount/backend/internal/service"
)

// CatalogRepository implements read-only PostgreSQL data access for CatalogService.
type CatalogRepository struct {
	pool *pgxpool.Pool
}

func NewCatalogRepository(pool *pgxpool.Pool) *CatalogRepository {
	return &CatalogRepository{pool: pool}
}

func (r *CatalogRepository) Ping(ctx context.Context) error {
	return r.pool.Ping(ctx)
}

func (r *CatalogRepository) FindActiveRelease(ctx context.Context, sourceCode string) (service.ReleaseInfo, bool, error) {
	var rel service.ReleaseInfo
	err := r.pool.QueryRow(ctx, `
		SELECT dr.id::text, ds.code, dr.version_label, dr.basis_amount::double precision, dr.basis_unit, dr.basis_description
		FROM dataset_release dr
		JOIN data_source ds ON ds.id = dr.data_source_id
		WHERE ds.code = $1 AND dr.is_active = true
	`, sourceCode).Scan(
		&rel.ID, &rel.SourceCode, &rel.VersionLabel, &rel.BasisAmount, &rel.BasisUnit, &rel.BasisDescription,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return service.ReleaseInfo{}, false, nil
	}
	if err != nil {
		return service.ReleaseInfo{}, false, fmt.Errorf("query active release: %w", err)
	}
	return rel, true, nil
}

func (r *CatalogRepository) FindReleaseByVersion(ctx context.Context, sourceCode, versionLabel string) (service.ReleaseInfo, bool, error) {
	var rel service.ReleaseInfo
	err := r.pool.QueryRow(ctx, `
		SELECT dr.id::text, ds.code, dr.version_label, dr.basis_amount::double precision, dr.basis_unit, dr.basis_description
		FROM dataset_release dr
		JOIN data_source ds ON ds.id = dr.data_source_id
		WHERE ds.code = $1 AND dr.version_label = $2
	`, sourceCode, versionLabel).Scan(
		&rel.ID, &rel.SourceCode, &rel.VersionLabel, &rel.BasisAmount, &rel.BasisUnit, &rel.BasisDescription,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return service.ReleaseInfo{}, false, nil
	}
	if err != nil {
		return service.ReleaseInfo{}, false, fmt.Errorf("query release by version: %w", err)
	}
	return rel, true, nil
}

func escapeILIKE(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

func (r *CatalogRepository) CountFoodsByRelease(ctx context.Context, releaseID string) (int, error) {
	var count int
	err := r.pool.QueryRow(ctx, `
		SELECT count(*)
		FROM food_composition
		WHERE dataset_release_id = $1::uuid
	`, releaseID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count foods: %w", err)
	}
	return count, nil
}

func (r *CatalogRepository) SearchFoodsByRelease(ctx context.Context, releaseID, query string, limit int) ([]service.FoodSummary, error) {
	if limit <= 0 || limit > service.MaxSearchLimit {
		limit = service.MaxSearchLimit
	}
	escaped := escapeILIKE(query)
	rows, err := r.pool.Query(ctx, `
		SELECT
			fc.source_food_code,
			fc.source_food_name
		FROM food_composition fc
		JOIN food f ON f.id = fc.food_id
		WHERE fc.dataset_release_id = $1::uuid
		  AND (
			fc.source_food_code ILIKE '%' || $2 || '%' ESCAPE '\'
			OR fc.source_food_name ILIKE '%' || $2 || '%' ESCAPE '\'
			OR f.food_name ILIKE '%' || $2 || '%' ESCAPE '\'
		  )
		ORDER BY
			CASE
				WHEN upper(fc.source_food_code) = upper($3) THEN 0
				WHEN fc.source_food_name ILIKE $2 || '%' ESCAPE '\' OR f.food_name ILIKE $2 || '%' ESCAPE '\' THEN 1
				WHEN fc.source_food_name ILIKE '% ' || $2 || '%' ESCAPE '\' OR f.food_name ILIKE '% ' || $2 || '%' ESCAPE '\' THEN 2
				ELSE 3
			END,
			fc.source_food_name ASC,
			fc.source_food_code ASC
		LIMIT $4
	`, releaseID, escaped, query, limit)
	if err != nil {
		return nil, fmt.Errorf("search foods: %w", err)
	}
	defer rows.Close()

	items := make([]service.FoodSummary, 0, limit)
	for rows.Next() {
		var item service.FoodSummary
		if err := rows.Scan(&item.Code, &item.Name); err != nil {
			return nil, err
		}
		item.ID = item.Code
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

func (r *CatalogRepository) FindFoodByReleaseAndCode(ctx context.Context, releaseID, code string) (service.FoodItem, bool, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT
			fc.source_food_code,
			fc.source_food_name,
			COALESCE(f.category, ''),
			f.food_state,
			fc.source_reference,
			fc.edible_portion_percent::double precision,
			fc.energy_kcal::double precision,
			fc.water_g::double precision,
			fc.protein_g::double precision,
			fc.total_fat_g::double precision,
			fc.carbohydrate_g::double precision,
			fc.fiber_g::double precision,
			fc.ash_g::double precision,
			fc.calcium_mg::double precision,
			fc.phosphorus_mg::double precision,
			fc.iron_mg::double precision,
			fc.sodium_mg::double precision,
			fc.potassium_mg::double precision,
			fc.copper_mg::double precision,
			fc.zinc_mg::double precision,
			fc.retinol_ug::double precision,
			fc.beta_carotene_ug::double precision,
			fc.total_carotene_ug::double precision,
			fc.thiamin_mg::double precision,
			fc.riboflavin_mg::double precision,
			fc.niacin_mg::double precision,
			fc.vitamin_c_mg::double precision
		FROM food_composition fc
		JOIN food f ON f.id = fc.food_id
		WHERE fc.dataset_release_id = $1::uuid
		  AND upper(fc.source_food_code) = upper($2)
	`, releaseID, code)

	item, err := scanFood(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return service.FoodItem{}, false, nil
	}
	if err != nil {
		return service.FoodItem{}, false, fmt.Errorf("query food by code: %w", err)
	}
	return item, true, nil
}

func (r *CatalogRepository) FindFoodsByReleaseAndCodes(ctx context.Context, releaseID string, codes []string) ([]service.FoodItem, error) {
	if len(codes) == 0 {
		return []service.FoodItem{}, nil
	}
	rows, err := r.pool.Query(ctx, `
		SELECT
			fc.source_food_code,
			fc.source_food_name,
			COALESCE(f.category, ''),
			f.food_state,
			fc.source_reference,
			fc.edible_portion_percent::double precision,
			fc.energy_kcal::double precision,
			fc.water_g::double precision,
			fc.protein_g::double precision,
			fc.total_fat_g::double precision,
			fc.carbohydrate_g::double precision,
			fc.fiber_g::double precision,
			fc.ash_g::double precision,
			fc.calcium_mg::double precision,
			fc.phosphorus_mg::double precision,
			fc.iron_mg::double precision,
			fc.sodium_mg::double precision,
			fc.potassium_mg::double precision,
			fc.copper_mg::double precision,
			fc.zinc_mg::double precision,
			fc.retinol_ug::double precision,
			fc.beta_carotene_ug::double precision,
			fc.total_carotene_ug::double precision,
			fc.thiamin_mg::double precision,
			fc.riboflavin_mg::double precision,
			fc.niacin_mg::double precision,
			fc.vitamin_c_mg::double precision
		FROM food_composition fc
		JOIN food f ON f.id = fc.food_id
		WHERE fc.dataset_release_id = $1::uuid
		  AND upper(fc.source_food_code) = ANY($2::text[])
		ORDER BY fc.source_food_code ASC
	`, releaseID, codes)
	if err != nil {
		return nil, fmt.Errorf("query foods by codes: %w", err)
	}
	defer rows.Close()

	items := make([]service.FoodItem, 0, len(codes))
	for rows.Next() {
		item, err := scanFood(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

func (r *CatalogRepository) ListActiveNutrientDefinitions(ctx context.Context) ([]service.NutrientDefinition, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT code, display_name, canonical_unit, composition_column, scientific_definition
		FROM nutrient_definition
		WHERE is_active = true
		ORDER BY code ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("query nutrient_definition: %w", err)
	}
	defer rows.Close()

	defs := make([]service.NutrientDefinition, 0, 21)
	for rows.Next() {
		var d service.NutrientDefinition
		if err := rows.Scan(&d.Code, &d.DisplayName, &d.CanonicalUnit, &d.CompositionColumn, &d.ScientificDef); err != nil {
			return nil, err
		}
		defs = append(defs, d)
	}
	return defs, rows.Err()
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanFood(r rowScanner) (service.FoodItem, error) {
	var item service.FoodItem
	err := r.Scan(
		&item.Code,
		&item.Name,
		&item.Category,
		&item.FoodState,
		&item.SourceReference,
		&item.EdiblePortionPercent,
		&item.Energy,
		&item.Water,
		&item.Protein,
		&item.Fat,
		&item.Carbs,
		&item.Fiber,
		&item.Ash,
		&item.Calcium,
		&item.Phosphorus,
		&item.Iron,
		&item.Sodium,
		&item.Potassium,
		&item.Copper,
		&item.Zinc,
		&item.Retinol,
		&item.BetaCarotene,
		&item.TotalCarotene,
		&item.Thiamin,
		&item.Riboflavin,
		&item.Niacin,
		&item.VitaminC,
	)
	if err != nil {
		return service.FoodItem{}, err
	}
	item.ID = item.Code
	return item, nil
}
