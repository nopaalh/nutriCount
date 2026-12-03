package service

import (
	"context"
	"errors"
	"testing"
)

type fakeCatalogRepo struct {
	activeRel  ReleaseInfo
	hasActive  bool
	versionRel map[string]ReleaseInfo
	foodCount  int
	summaries  []FoodSummary
	byCode     map[string]FoodItem
	nutrients  []NutrientDefinition
	lastQuery  string
	lastLimit  int
	err        error
}

func (f *fakeCatalogRepo) Ping(_ context.Context) error {
	return f.err
}

func (f *fakeCatalogRepo) FindActiveRelease(_ context.Context, _ string) (ReleaseInfo, bool, error) {
	if f.err != nil {
		return ReleaseInfo{}, false, f.err
	}
	return f.activeRel, f.hasActive, nil
}

func (f *fakeCatalogRepo) FindReleaseByVersion(_ context.Context, _, versionLabel string) (ReleaseInfo, bool, error) {
	if f.err != nil {
		return ReleaseInfo{}, false, f.err
	}
	rel, ok := f.versionRel[versionLabel]
	return rel, ok, nil
}

func (f *fakeCatalogRepo) CountFoodsByRelease(_ context.Context, _ string) (int, error) {
	if f.err != nil {
		return 0, f.err
	}
	return f.foodCount, nil
}

func (f *fakeCatalogRepo) SearchFoodsByRelease(_ context.Context, _, query string, limit int) ([]FoodSummary, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.lastQuery = query
	f.lastLimit = limit
	return f.summaries, nil
}

func (f *fakeCatalogRepo) FindFoodByReleaseAndCode(_ context.Context, _, code string) (FoodItem, bool, error) {
	if f.err != nil {
		return FoodItem{}, false, f.err
	}
	item, ok := f.byCode[code]
	return item, ok, nil
}

func (f *fakeCatalogRepo) FindFoodsByReleaseAndCodes(_ context.Context, _ string, codes []string) ([]FoodItem, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := make([]FoodItem, 0, len(codes))
	for _, code := range codes {
		if item, ok := f.byCode[code]; ok {
			out = append(out, item)
		}
	}
	return out, nil
}

func (f *fakeCatalogRepo) ListActiveNutrientDefinitions(_ context.Context) ([]NutrientDefinition, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.nutrients, nil
}

func TestCatalogService_ReleaseSelectionSearchAndCaps(t *testing.T) {
	many := make([]FoodSummary, 20)
	for i := range many {
		many[i] = FoodSummary{ID: "AR001", Code: "AR001", Name: "Beras giling, mentah"}
	}
	repo := &fakeCatalogRepo{
		activeRel: ReleaseInfo{ID: "rel-1", SourceCode: "TKPI", VersionLabel: "TKPI-pilot-30-v1", BasisAmount: 100, BasisUnit: "g"},
		hasActive: true,
		versionRel: map[string]ReleaseInfo{
			"TKPI-pinned": {ID: "rel-2", SourceCode: "TKPI", VersionLabel: "TKPI-pinned", BasisAmount: 100, BasisUnit: "g"},
		},
		foodCount: 30,
		summaries: many,
		byCode: map[string]FoodItem{
			"AR001": {ID: "AR001", Code: "AR001", Name: "Beras giling, mentah"},
		},
	}

	svc := NewCatalogService(repo, "", "")

	// Empty or whitespace search query must be rejected
	for _, q := range []string{"", "   "} {
		if _, err := svc.SearchFoods(context.Background(), q); !errors.Is(err, ErrSearchQueryRequired) {
			t.Fatalf("SearchFoods(%q) want ErrSearchQueryRequired, got %v", q, err)
		}
	}

	// Non-empty query trims input, requests MaxSearchLimit, and caps results at 15
	resp, err := svc.SearchFoods(context.Background(), "  AR001  ")
	if err != nil {
		t.Fatalf("SearchFoods: %v", err)
	}
	if resp.Release.VersionLabel != "TKPI-pilot-30-v1" || repo.lastQuery != "AR001" || repo.lastLimit != MaxSearchLimit {
		t.Fatalf("unexpected release or params: rel=%s q=%q limit=%d", resp.Release.VersionLabel, repo.lastQuery, repo.lastLimit)
	}
	if len(resp.Foods) != MaxSearchLimit {
		t.Fatalf("expected search results capped at %d, got %d", MaxSearchLimit, len(resp.Foods))
	}

	// Pinned release version override & CheckHealth count
	pinnedSvc := NewCatalogService(repo, "TKPI", "TKPI-pinned")
	health, err := pinnedSvc.CheckHealth(context.Background())
	if err != nil {
		t.Fatalf("CheckHealth: %v", err)
	}
	if health.Release != "TKPI-pinned" || health.FoodCount != 30 {
		t.Fatalf("unexpected health: %+v", health)
	}

	// Missing food returns ErrFoodNotFound
	_, _, err = svc.GetFoodByCode(context.Background(), "UNKNOWN")
	if !errors.Is(err, ErrFoodNotFound) {
		t.Fatalf("want ErrFoodNotFound, got %v", err)
	}

	// Batch lookup: empty returns ErrBatchCodesRequired, > MaxBatchCodes returns ErrBatchLimitExceeded, valid deduplicates
	if _, err := svc.GetFoodsByCodes(context.Background(), nil); !errors.Is(err, ErrBatchCodesRequired) {
		t.Fatalf("empty batch want ErrBatchCodesRequired, got %v", err)
	}
	tooMany := make([]string, MaxBatchCodes+1)
	for i := range tooMany {
		tooMany[i] = "C" + string(rune('A'+i/26)) + string(rune('A'+i%26))
	}
	if _, err := svc.GetFoodsByCodes(context.Background(), tooMany); !errors.Is(err, ErrBatchLimitExceeded) {
		t.Fatalf("oversized batch want ErrBatchLimitExceeded, got %v", err)
	}
	batchResp, err := svc.GetFoodsByCodes(context.Background(), []string{" ar001 ", "AR001", "UNKNOWN"})
	if err != nil || len(batchResp.Foods) != 1 || batchResp.Foods[0].Code != "AR001" {
		t.Fatalf("unexpected batch response: err=%v foods=%+v", err, batchResp.Foods)
	}

	// Missing active release returns ErrNoActiveRelease
	repo.hasActive = false
	_, err = svc.SearchFoods(context.Background(), "beras")
	if !errors.Is(err, ErrNoActiveRelease) {
		t.Fatalf("want ErrNoActiveRelease, got %v", err)
	}
}
