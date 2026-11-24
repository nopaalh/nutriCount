package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseAndValidateCSV_Errors(t *testing.T) {
	header := "source_food_code,source_food_name,category,food_state,source_reference,edible_portion_percent," +
		strings.Join(RequiredNutrientColumns, ",") + ",original_record\n"

	validNutrients := strings.Repeat("1,", len(RequiredNutrientColumns))
	validOrig := `"{""A"":""AR001""}"`

	cases := []struct {
		name     string
		body     string
		expected int
		wantErr  string
	}{
		{
			name:     "duplicate code",
			body:     header + "AR001,Beras,Serealia,raw,TKPI,100," + validNutrients + validOrig + "\n" + "AR001,Beras 2,Serealia,raw,TKPI,100," + validNutrients + validOrig + "\n",
			expected: 0,
			wantErr:  "duplicate source_food_code",
		},
		{
			name:     "negative nutrient",
			body:     header + "AR001,Beras,Serealia,raw,TKPI,100,-5," + strings.Repeat("1,", len(RequiredNutrientColumns)-1) + validOrig + "\n",
			expected: 0,
			wantErr:  "negative value",
		},
		{
			name:     "bdd over 100",
			body:     header + "AR001,Beras,Serealia,raw,TKPI,105," + validNutrients + validOrig + "\n",
			expected: 0,
			wantErr:  "out of 0..100",
		},
		{
			name:     "expected count mismatch",
			body:     header + "AR001,Beras,Serealia,raw,TKPI,100," + validNutrients + validOrig + "\n",
			expected: 30,
			wantErr:  "expected 30 rows, got 1",
		},
		{
			name:     "invalid original_record json",
			body:     header + "AR001,Beras,Serealia,raw,TKPI,100," + validNutrients + "not-json\n",
			expected: 0,
			wantErr:  "must be a JSON object",
		},
	}

	dir := t.TempDir()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(dir, strings.ReplaceAll(tc.name, " ", "_")+".csv")
			if err := os.WriteFile(p, []byte(tc.body), 0o600); err != nil {
				t.Fatal(err)
			}
			_, _, err := ParseAndValidateCSV(p, tc.expected)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got %q", tc.wantErr, err.Error())
			}
		})
	}
}

type fakeImportRepo struct {
	tx        *fakeImportTx
	committed bool
	rolledBk  bool
}

func (r *fakeImportRepo) WithTx(_ context.Context, fn func(tx ImportTxRepository) error) error {
	err := fn(r.tx)
	if err != nil {
		r.rolledBk = true
		return err
	}
	r.committed = true
	return nil
}

type fakeImportTx struct {
	activeVersion  string
	hasActive      bool
	existing       *ExistingRelease
	compositions   map[string]string
	foodsCount     int
	activated      bool
	nonEmptyFlags  int
	failOnCreateAt int
	createCalls    int
}

func (f *fakeImportTx) LockDataSourceByCode(_ context.Context, _ string) (string, error) {
	return "ds-tkpi", nil
}
func (f *fakeImportTx) FindActiveReleaseVersion(_ context.Context, _ string) (string, bool, error) {
	return f.activeVersion, f.hasActive, nil
}
func (f *fakeImportTx) FindReleaseBySourceAndVersion(_ context.Context, _, _ string) (ExistingRelease, bool, error) {
	if f.existing == nil {
		return ExistingRelease{}, false, nil
	}
	return *f.existing, true, nil
}
func (f *fakeImportTx) CreateRelease(_ context.Context, _ CreateReleaseParams) (string, error) {
	return "rel-new", nil
}
func (f *fakeImportTx) ListCompositionFoodIDsByRelease(_ context.Context, _ string) (map[string]string, error) {
	out := make(map[string]string, len(f.compositions))
	for k, v := range f.compositions {
		out[k] = v
	}
	return out, nil
}
func (f *fakeImportTx) CreateFoodsAndCompositionsBatch(_ context.Context, _ string, rows []ImportRow) error {
	for _, row := range rows {
		f.createCalls++
		if f.failOnCreateAt > 0 && f.createCalls == f.failOnCreateAt {
			return errors.New("simulated db write error")
		}
		f.foodsCount++
		f.compositions[row.SourceFoodCode] = "food-" + row.SourceFoodCode
	}
	return nil
}
func (f *fakeImportTx) UpdateFoodsAndCompositionsBatch(_ context.Context, _ string, _ []ExistingImportRow) error {
	return nil
}
func (f *fakeImportTx) GetReleaseValidationStats(_ context.Context, _ string) (ReleaseValidationStats, error) {
	return ReleaseValidationStats{
		TotalRows:     len(f.compositions),
		DistinctCodes: len(f.compositions),
		NonEmptyFlags: f.nonEmptyFlags,
	}, nil
}
func (f *fakeImportTx) ActivateRelease(_ context.Context, _ string) error {
	f.activated = true
	return nil
}
func (f *fakeImportTx) CountFoods(_ context.Context) (int, error) {
	return f.foodsCount, nil
}

func writeSampleCSV(t *testing.T, dir string) string {
	t.Helper()
	header := "source_food_code,source_food_name,category,food_state,source_reference,edible_portion_percent," +
		strings.Join(RequiredNutrientColumns, ",") + ",original_record\n"
	validNutrients := strings.Repeat("1,", len(RequiredNutrientColumns))
	row1 := `AR001,Beras giling,Serealia,raw,TKPI,100,` + validNutrients + `"{""A"":""AR001""}"` + "\n"
	p := filepath.Join(dir, "sample.csv")
	if err := os.WriteFile(p, []byte(header+row1), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestTKPIImportService_BusinessRulesAndRollback(t *testing.T) {
	csvPath := writeSampleCSV(t, t.TempDir())
	_, sha, err := ParseAndValidateCSV(csvPath, 1)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("rejects different active release and rolls back", func(t *testing.T) {
		tx := &fakeImportTx{activeVersion: "TKPI-other", hasActive: true, compositions: map[string]string{}}
		repo := &fakeImportRepo{tx: tx}
		svc := NewTKPIImportService(repo)
		_, err := svc.ImportPilotCSV(context.Background(), ImportOptions{CSVPath: csvPath, VersionLabel: "TKPI-v1", ExpectedCount: 1})
		if err == nil || !strings.Contains(err.Error(), "already exists and differs") {
			t.Fatalf("expected active release guard error, got: %v", err)
		}
		if !repo.rolledBk || tx.activated {
			t.Fatalf("expected rollback without activation: rolledBack=%v activated=%v", repo.rolledBk, tx.activated)
		}
	})

	t.Run("rejects checksum mismatch on existing release", func(t *testing.T) {
		otherSHA := strings.Repeat("0", 64)
		tx := &fakeImportTx{
			existing:     &ExistingRelease{ID: "rel-1", SourceFileSHA256: &otherSHA, BasisAmount: 100, BasisUnit: "g"},
			compositions: map[string]string{},
		}
		repo := &fakeImportRepo{tx: tx}
		svc := NewTKPIImportService(repo)
		_, err := svc.ImportPilotCSV(context.Background(), ImportOptions{CSVPath: csvPath, VersionLabel: "TKPI-v1", ExpectedCount: 1})
		if err == nil || !strings.Contains(err.Error(), "different CSV checksum") {
			t.Fatalf("expected checksum mismatch error, got: %v", err)
		}
		if !repo.rolledBk || tx.activated {
			t.Fatalf("expected rollback without activation")
		}
	})

	t.Run("rejects basis mismatch on existing release", func(t *testing.T) {
		tx := &fakeImportTx{
			existing:     &ExistingRelease{ID: "rel-1", SourceFileSHA256: &sha, BasisAmount: 50, BasisUnit: "g"},
			compositions: map[string]string{},
		}
		repo := &fakeImportRepo{tx: tx}
		svc := NewTKPIImportService(repo)
		_, err := svc.ImportPilotCSV(context.Background(), ImportOptions{CSVPath: csvPath, VersionLabel: "TKPI-v1", ExpectedCount: 1})
		if err == nil || !strings.Contains(err.Error(), "has basis 50 g") {
			t.Fatalf("expected basis mismatch error, got: %v", err)
		}
	})

	t.Run("rolls back and skips activation when post-import flags check fails", func(t *testing.T) {
		tx := &fakeImportTx{compositions: map[string]string{}, nonEmptyFlags: 1}
		repo := &fakeImportRepo{tx: tx}
		svc := NewTKPIImportService(repo)
		_, err := svc.ImportPilotCSV(context.Background(), ImportOptions{CSVPath: csvPath, VersionLabel: "TKPI-v1", ExpectedCount: 1})
		if err == nil || !strings.Contains(err.Error(), "non-empty nutrient_flags") {
			t.Fatalf("expected non-empty flags error, got: %v", err)
		}
		if !repo.rolledBk || tx.activated {
			t.Fatalf("must not activate when validation fails")
		}
	})

	t.Run("rolls back on mid-transaction write failure", func(t *testing.T) {
		tx := &fakeImportTx{compositions: map[string]string{}, failOnCreateAt: 1}
		repo := &fakeImportRepo{tx: tx}
		svc := NewTKPIImportService(repo)
		_, err := svc.ImportPilotCSV(context.Background(), ImportOptions{CSVPath: csvPath, VersionLabel: "TKPI-v1", ExpectedCount: 1})
		if err == nil || !strings.Contains(err.Error(), "simulated db write error") {
			t.Fatalf("expected write error, got: %v", err)
		}
		if !repo.rolledBk || tx.activated {
			t.Fatalf("expected rollback without activation")
		}
	})

	t.Run("activates release only after validation passes and reuses food_id on re-import", func(t *testing.T) {
		tx := &fakeImportTx{
			existing:     &ExistingRelease{ID: "rel-1", SourceFileSHA256: &sha, BasisAmount: 100, BasisUnit: "g"},
			compositions: map[string]string{"AR001": "food-AR001"},
			foodsCount:   1,
		}
		repo := &fakeImportRepo{tx: tx}
		svc := NewTKPIImportService(repo)
		sum, err := svc.ImportPilotCSV(context.Background(), ImportOptions{CSVPath: csvPath, VersionLabel: "TKPI-v1", ExpectedCount: 1})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !repo.committed || !tx.activated || sum.InsertedCount != 0 || sum.UpdatedCount != 1 || sum.TotalFoods != 1 {
			t.Fatalf("unexpected idempotent summary: %+v", sum)
		}
	})
}
