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
	foods      []FoodItem
	byCode     map[string]FoodItem
	nutrients  []NutrientDefinition
	lastQuery  string
	lastCat    string
	err        error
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

func (f *fakeCatalogRepo) ListFoodsByRelease(_ context.Context, _, query, category string) ([]FoodItem, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.lastQuery = query
	f.lastCat = category
	return f.foods, nil
}

func (f *fakeCatalogRepo) FindFoodByReleaseAndCode(_ context.Context, _, code string) (FoodItem, bool, error) {
	if f.err != nil {
		return FoodItem{}, false, f.err
	}
	item, ok := f.byCode[code]
	return item, ok, nil
}

func (f *fakeCatalogRepo) ListActiveNutrientDefinitions(_ context.Context) ([]NutrientDefinition, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.nutrients, nil
}

func TestCatalogService_ReleaseSelectionAndNormalization(t *testing.T) {
	repo := &fakeCatalogRepo{
		activeRel: ReleaseInfo{ID: "rel-1", SourceCode: "TKPI", VersionLabel: "TKPI-pilot-30-v1", BasisAmount: 100, BasisUnit: "g"},
		hasActive: true,
		versionRel: map[string]ReleaseInfo{
			"TKPI-pinned": {ID: "rel-2", SourceCode: "TKPI", VersionLabel: "TKPI-pinned", BasisAmount: 100, BasisUnit: "g"},
		},
		foods: []FoodItem{{ID: "AR001", Code: "AR001", Name: "Beras giling, mentah"}},
		byCode: map[string]FoodItem{
			"AR001": {ID: "AR001", Code: "AR001", Name: "Beras giling, mentah"},
		},
	}

	svc := NewCatalogService(repo, "", "")
	resp, err := svc.ListFoods(context.Background(), "  AR001  ", "  Serealia  ")
	if err != nil {
		t.Fatalf("ListFoods: %v", err)
	}
	if resp.Release.VersionLabel != "TKPI-pilot-30-v1" || repo.lastQuery != "AR001" || repo.lastCat != "Serealia" {
		t.Fatalf("unexpected release or trimmed params: rel=%s q=%q cat=%q", resp.Release.VersionLabel, repo.lastQuery, repo.lastCat)
	}

	// Pinned release version override
	pinnedSvc := NewCatalogService(repo, "TKPI", "TKPI-pinned")
	health, err := pinnedSvc.CheckHealth(context.Background())
	if err != nil {
		t.Fatalf("CheckHealth: %v", err)
	}
	if health.Release != "TKPI-pinned" || health.FoodCount != 1 {
		t.Fatalf("unexpected health: %+v", health)
	}

	// Missing food returns ErrFoodNotFound
	_, _, err = svc.GetFoodByCode(context.Background(), "UNKNOWN")
	if !errors.Is(err, ErrFoodNotFound) {
		t.Fatalf("want ErrFoodNotFound, got %v", err)
	}

	// Missing active release returns ErrNoActiveRelease
	repo.hasActive = false
	_, err = svc.ListFoods(context.Background(), "", "")
	if !errors.Is(err, ErrNoActiveRelease) {
		t.Fatalf("want ErrNoActiveRelease, got %v", err)
	}
}
