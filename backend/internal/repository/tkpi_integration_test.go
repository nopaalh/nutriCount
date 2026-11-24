package repository_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nutricount/backend/internal/controller"
	"nutricount/backend/internal/repository"
	"nutricount/backend/internal/service"
)

func TestThreeTier_ImportRollbackAndAPI_IsolatedDB(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	csvPath := strings.TrimSpace(os.Getenv("TEST_PILOT_CSV"))
	if dsn == "" || csvPath == "" {
		t.Skip("set TEST_DATABASE_URL and TEST_PILOT_CSV to run isolated DB integration test")
	}

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect test db: %v", err)
	}
	defer conn.Close(ctx)

	importRepo := repository.NewTKPIImportRepository(conn)
	importSvc := service.NewTKPIImportService(importRepo)

	// 0. Rollback test: mid-transaction error must leave 0 partial releases and 0 food rows
	err = importRepo.WithTx(ctx, func(tx service.ImportTxRepository) error {
		dsID, err := tx.LockDataSourceByCode(ctx, service.SourceCodeTKPI)
		if err != nil {
			return err
		}
		relID, err := tx.CreateRelease(ctx, service.CreateReleaseParams{
			DataSourceID:     dsID,
			VersionLabel:     "TKPI-rollback-test",
			SourceFileSHA256: strings.Repeat("a", 64),
			BasisAmount:      100,
			BasisUnit:        "g",
			BasisDescription: "rollback test",
			IsActive:         false,
		})
		if err != nil {
			return err
		}
		if err := tx.CreateFoodsAndCompositionsBatch(ctx, relID, []service.ImportRow{{
			SourceFoodCode:     "RB001",
			SourceFoodName:     "Rollback Food",
			Nutrients:          map[string]*float64{},
			OriginalRecordJSON: `{"A":"RB001"}`,
		}}); err != nil {
			return err
		}
		return errors.New("force rollback")
	})
	if err == nil {
		t.Fatal("expected rollback error")
	}
	var relCount, foodCount int
	if err := conn.QueryRow(ctx, `SELECT (SELECT count(*) FROM dataset_release), (SELECT count(*) FROM food)`).Scan(&relCount, &foodCount); err != nil {
		t.Fatal(err)
	}
	if relCount != 0 || foodCount != 0 {
		t.Fatalf("rollback leaked rows: releases=%d foods=%d", relCount, foodCount)
	}

	// 1. First import of 30 pilot foods
	sum1, err := importSvc.ImportPilotCSV(ctx, service.ImportOptions{
		CSVPath:       csvPath,
		VersionLabel:  "TKPI-pilot-30-v1",
		ExpectedCount: 30,
	})
	if err != nil {
		t.Fatalf("first import failed: %v", err)
	}
	if sum1.TotalInRelease != 30 || sum1.TotalFoods != 30 || sum1.InsertedCount != 30 || !sum1.Activated {
		t.Fatalf("unexpected first import summary: %+v", sum1)
	}

	// Verify AR001 & AR002 directly in DB + empty nutrient_flags + clean original_record
	var ar001Energy, ar001Carot *float64
	var ar001Flags, ar001Orig string
	if err := conn.QueryRow(ctx, `
		SELECT energy_kcal::double precision, total_carotene_ug::double precision, nutrient_flags::text, original_record::text
		FROM food_composition WHERE source_food_code = 'AR001'
	`).Scan(&ar001Energy, &ar001Carot, &ar001Flags, &ar001Orig); err != nil {
		t.Fatal(err)
	}
	if ar001Energy == nil || *ar001Energy != 357 || ar001Carot == nil || *ar001Carot != 0 || ar001Flags != "{}" {
		t.Fatalf("unexpected AR001 row: energy=%v carot=%v flags=%s", ar001Energy, ar001Carot, ar001Flags)
	}
	if strings.Contains(ar001Orig, "usda_ref_fdc_id") {
		t.Fatalf("original_record must not contain usda_ref_fdc_id")
	}

	// 2. Idempotent 2nd import: stays 30 foods (0 orphans) & 30 compositions
	sum2, err := importSvc.ImportPilotCSV(ctx, service.ImportOptions{
		CSVPath:       csvPath,
		VersionLabel:  "TKPI-pilot-30-v1",
		ExpectedCount: 30,
	})
	if err != nil {
		t.Fatalf("second import failed: %v", err)
	}
	if sum2.TotalInRelease != 30 || sum2.TotalFoods != 30 || sum2.InsertedCount != 0 || sum2.UpdatedCount != 30 {
		t.Fatalf("unexpected second import summary: %+v", sum2)
	}

	// 3. Modified CSV with same version_label must be rejected (checksum guard)
	origBytes, err := os.ReadFile(csvPath)
	if err != nil {
		t.Fatal(err)
	}
	modPath := filepath.Join(t.TempDir(), "modified.csv")
	if err := os.WriteFile(modPath, append(origBytes, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = importSvc.ImportPilotCSV(ctx, service.ImportOptions{
		CSVPath:       modPath,
		VersionLabel:  "TKPI-pilot-30-v1",
		ExpectedCount: 30,
	})
	if err == nil || !strings.Contains(err.Error(), "different CSV checksum") {
		t.Fatalf("expected checksum guard error, got: %v", err)
	}

	// 4. Different version_label while active release exists must be rejected
	_, err = importSvc.ImportPilotCSV(ctx, service.ImportOptions{
		CSVPath:       csvPath,
		VersionLabel:  "TKPI-pilot-30-v2-different",
		ExpectedCount: 30,
	})
	if err == nil || !strings.Contains(err.Error(), "already exists and differs") {
		t.Fatalf("expected active-release guard error, got: %v", err)
	}

	// 5. Full 3-tier HTTP E2E: Controller -> Service -> Repository -> Postgres
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	defer pool.Close()

	catRepo := repository.NewCatalogRepository(pool)
	catSvc := service.NewCatalogService(catRepo, service.SourceCodeTKPI, "")
	handler := controller.NewCatalogController(catSvc).Routes()

	// POST -> 405
	recPost := httptest.NewRecorder()
	handler.ServeHTTP(recPost, httptest.NewRequest(http.MethodPost, "/api/foods", nil))
	if recPost.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/foods want 405, got %d", recPost.Code)
	}

	// GET /api/health -> 200, foodCount=30
	recHealth := httptest.NewRecorder()
	handler.ServeHTTP(recHealth, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if recHealth.Code != http.StatusOK || !strings.Contains(recHealth.Body.String(), `"foodCount":30`) {
		t.Fatalf("GET /api/health unexpected: %d %s", recHealth.Code, recHealth.Body.String())
	}

	// GET /api/foods without q -> 400 Bad Request (no full catalog dump)
	recNoQ := httptest.NewRecorder()
	handler.ServeHTTP(recNoQ, httptest.NewRequest(http.MethodGet, "/api/foods", nil))
	if recNoQ.Code != http.StatusBadRequest {
		t.Fatalf("GET /api/foods without q want 400, got %d", recNoQ.Code)
	}

	// GET /api/foods?q=%25 (SQL wildcard) -> 200 with 0 matches (wildcard escaped)
	recWildcard := httptest.NewRecorder()
	handler.ServeHTTP(recWildcard, httptest.NewRequest(http.MethodGet, "/api/foods?q=%25", nil))
	if recWildcard.Code != http.StatusOK {
		t.Fatalf("GET /api/foods?q=%%25 want 200, got %d", recWildcard.Code)
	}
	var wildResp struct {
		Foods []map[string]any `json:"foods"`
	}
	if err := json.Unmarshal(recWildcard.Body.Bytes(), &wildResp); err != nil || len(wildResp.Foods) != 0 {
		t.Fatalf("wildcard search must return 0 foods, got err=%v len=%d", err, len(wildResp.Foods))
	}

	// GET /api/foods?q=a -> capped at 15, only id/code/name (no nutrients)
	recSearch := httptest.NewRecorder()
	handler.ServeHTTP(recSearch, httptest.NewRequest(http.MethodGet, "/api/foods?q=a", nil))
	if recSearch.Code != http.StatusOK {
		t.Fatalf("GET /api/foods?q=a want 200, got %d", recSearch.Code)
	}
	var rawResp struct {
		Source string           `json:"source"`
		Foods  []map[string]any `json:"foods"`
	}
	if err := json.Unmarshal(recSearch.Body.Bytes(), &rawResp); err != nil {
		t.Fatal(err)
	}
	if rawResp.Source != "TKPI" || len(rawResp.Foods) == 0 || len(rawResp.Foods) > service.MaxSearchLimit {
		t.Fatalf("want TKPI with 1..15 foods, got source=%s len=%d", rawResp.Source, len(rawResp.Foods))
	}
	for _, f := range rawResp.Foods {
		if len(f) != 3 || f["id"] == nil || f["code"] == nil || f["name"] == nil {
			t.Fatalf("search result must contain only id, code, name; got %+v", f)
		}
		if _, hasEnergy := f["energy"]; hasEnergy {
			t.Fatalf("search result must not expose nutrient values: %+v", f)
		}
	}

	// Search ?q=AR001 returns AR001 summary
	recQ := httptest.NewRecorder()
	handler.ServeHTTP(recQ, httptest.NewRequest(http.MethodGet, "/api/foods?q=AR001", nil))
	var qResp service.SearchFoodsResponse
	if err := json.Unmarshal(recQ.Body.Bytes(), &qResp); err != nil || len(qResp.Foods) != 1 || qResp.Foods[0].Code != "AR001" {
		t.Fatalf("search ?q=AR001 failed: err=%v len=%d", err, len(qResp.Foods))
	}

	// GET /api/foods/AR001 & /api/foods/AR002 -> full 21 nutrients, JSON 0 vs null preserved
	for _, tc := range []struct {
		code       string
		checkFn    func(t *testing.T, food map[string]any)
	}{
		{
			code: "AR001",
			checkFn: func(t *testing.T, food map[string]any) {
				if food["energy"] != float64(357) || food["totalCarotene"] != float64(0) {
					t.Fatalf("AR001 mismatch: %+v", food)
				}
			},
		},
		{
			code: "AR002",
			checkFn: func(t *testing.T, food map[string]any) {
				if food["totalCarotene"] != float64(0) {
					t.Fatalf("AR002 totalCarotene want 0, got %#v", food["totalCarotene"])
				}
				if val, exists := food["potassium"]; !exists || val != nil {
					t.Fatalf("AR002 potassium want explicit JSON null, got exists=%v val=%#v", exists, val)
				}
			},
		},
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/foods/"+tc.code, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/foods/%s want 200, got %d", tc.code, rec.Code)
		}
		var detailResp struct {
			Food map[string]any `json:"food"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &detailResp); err != nil {
			t.Fatal(err)
		}
		tc.checkFn(t, detailResp.Food)
	}

	// GET /api/foods/batch?codes=AR001,AR002 -> single batch query returning both full items
	recBatch := httptest.NewRecorder()
	handler.ServeHTTP(recBatch, httptest.NewRequest(http.MethodGet, "/api/foods/batch?codes=AR001,AR002,UNKNOWN", nil))
	if recBatch.Code != http.StatusOK {
		t.Fatalf("GET /api/foods/batch want 200, got %d", recBatch.Code)
	}
	var batchResp service.FoodsResponse
	if err := json.Unmarshal(recBatch.Body.Bytes(), &batchResp); err != nil || len(batchResp.Foods) != 2 {
		t.Fatalf("GET /api/foods/batch failed: err=%v len=%d", err, len(batchResp.Foods))
	}

	// GET /api/nutrients -> 21 definitions
	recNuts := httptest.NewRecorder()
	handler.ServeHTTP(recNuts, httptest.NewRequest(http.MethodGet, "/api/nutrients", nil))
	var nutResp struct {
		Nutrients []service.NutrientDefinition `json:"nutrients"`
	}
	if err := json.Unmarshal(recNuts.Body.Bytes(), &nutResp); err != nil || len(nutResp.Nutrients) != 21 {
		t.Fatalf("GET /api/nutrients failed: err=%v len=%d", err, len(nutResp.Nutrients))
	}
}
