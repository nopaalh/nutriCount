package service

import (
	"context"
	"errors"
	"strings"
)

var (
	ErrNoActiveRelease     = errors.New("no active TKPI release found")
	ErrFoodNotFound        = errors.New("food not found")
	ErrSearchQueryRequired = errors.New("search query parameter 'q' is required")
	ErrBatchCodesRequired  = errors.New("query parameter 'codes' is required")
	ErrBatchLimitExceeded  = errors.New("maximum 30 codes per batch request")
)

const (
	MaxSearchLimit = 15
	MaxBatchCodes  = 30
)

type FoodSummary struct {
	ID   string `json:"id"`
	Code string `json:"code"`
	Name string `json:"name"`
}

type SearchFoodsResponse struct {
	Source  string        `json:"source"`
	Release ReleaseInfo   `json:"release"`
	Foods   []FoodSummary `json:"foods"`
}

type ReleaseInfo struct {
	ID               string  `json:"id"`
	SourceCode       string  `json:"sourceCode"`
	VersionLabel     string  `json:"versionLabel"`
	BasisAmount      float64 `json:"basisAmount"`
	BasisUnit        string  `json:"basisUnit"`
	BasisDescription string  `json:"basisDescription"`
}

type FoodItem struct {
	ID                   string   `json:"id"`
	Code                 string   `json:"code"`
	Name                 string   `json:"name"`
	Category             string   `json:"category"`
	FoodState            *string  `json:"foodState"`
	SourceReference      *string  `json:"sourceReference"`
	EdiblePortionPercent *float64 `json:"ediblePortionPercent"`

	Energy        *float64 `json:"energy"`
	Water         *float64 `json:"water"`
	Protein       *float64 `json:"protein"`
	Fat           *float64 `json:"fat"`
	Carbs         *float64 `json:"carbs"`
	Fiber         *float64 `json:"fiber"`
	Ash           *float64 `json:"ash"`
	Calcium       *float64 `json:"calcium"`
	Phosphorus    *float64 `json:"phosphorus"`
	Iron          *float64 `json:"iron"`
	Sodium        *float64 `json:"sodium"`
	Potassium     *float64 `json:"potassium"`
	Copper        *float64 `json:"copper"`
	Zinc          *float64 `json:"zinc"`
	Retinol       *float64 `json:"retinol"`
	BetaCarotene  *float64 `json:"betaCarotene"`
	TotalCarotene *float64 `json:"totalCarotene"`
	Thiamin       *float64 `json:"thiamin"`
	Riboflavin    *float64 `json:"riboflavin"`
	Niacin        *float64 `json:"niacin"`
	VitaminC      *float64 `json:"vitaminC"`
}

type NutrientDefinition struct {
	Code              string  `json:"code"`
	DisplayName       string  `json:"displayName"`
	CanonicalUnit     string  `json:"canonicalUnit"`
	CompositionColumn string  `json:"compositionColumn"`
	ScientificDef     *string `json:"scientificDefinition"`
}

type FoodsResponse struct {
	Source  string      `json:"source"`
	Release ReleaseInfo `json:"release"`
	Foods   []FoodItem  `json:"foods"`
}

type HealthStatus struct {
	Status    string `json:"status"`
	Source    string `json:"source"`
	Release   string `json:"release"`
	FoodCount int    `json:"foodCount"`
}

// CatalogRepository defines the pure persistence contract required by CatalogService.
type CatalogRepository interface {
	Ping(ctx context.Context) error
	FindActiveRelease(ctx context.Context, sourceCode string) (ReleaseInfo, bool, error)
	FindReleaseByVersion(ctx context.Context, sourceCode, versionLabel string) (ReleaseInfo, bool, error)
	CountFoodsByRelease(ctx context.Context, releaseID string) (int, error)
	SearchFoodsByRelease(ctx context.Context, releaseID, query string, limit int) ([]FoodSummary, error)
	FindFoodByReleaseAndCode(ctx context.Context, releaseID, code string) (FoodItem, bool, error)
	FindFoodsByReleaseAndCodes(ctx context.Context, releaseID string, codes []string) ([]FoodItem, error)
	ListActiveNutrientDefinitions(ctx context.Context) ([]NutrientDefinition, error)
}

// CatalogService implements read-only catalog rules and workflows, independent of HTTP and SQL.
type CatalogService struct {
	repo           CatalogRepository
	sourceCode     string
	releaseVersion string
}

func NewCatalogService(repo CatalogRepository, sourceCode, releaseVersion string) *CatalogService {
	sc := strings.TrimSpace(sourceCode)
	if sc == "" {
		sc = SourceCodeTKPI
	}
	return &CatalogService{
		repo:           repo,
		sourceCode:     sc,
		releaseVersion: strings.TrimSpace(releaseVersion),
	}
}

func (s *CatalogService) resolveRelease(ctx context.Context) (ReleaseInfo, error) {
	var (
		rel   ReleaseInfo
		found bool
		err   error
	)
	if s.releaseVersion != "" {
		rel, found, err = s.repo.FindReleaseByVersion(ctx, s.sourceCode, s.releaseVersion)
	} else {
		rel, found, err = s.repo.FindActiveRelease(ctx, s.sourceCode)
	}
	if err != nil {
		return ReleaseInfo{}, err
	}
	if !found {
		return ReleaseInfo{}, ErrNoActiveRelease
	}
	return rel, nil
}

func (s *CatalogService) CheckReadiness(ctx context.Context) error {
	return s.repo.Ping(ctx)
}

func (s *CatalogService) CheckHealth(ctx context.Context) (HealthStatus, error) {
	rel, err := s.resolveRelease(ctx)
	if err != nil {
		return HealthStatus{}, err
	}
	count, err := s.repo.CountFoodsByRelease(ctx, rel.ID)
	if err != nil {
		return HealthStatus{}, err
	}
	return HealthStatus{
		Status:    "ok",
		Source:    rel.SourceCode,
		Release:   rel.VersionLabel,
		FoodCount: count,
	}, nil
}

func (s *CatalogService) SearchFoods(ctx context.Context, query string) (SearchFoodsResponse, error) {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return SearchFoodsResponse{}, ErrSearchQueryRequired
	}
	rel, err := s.resolveRelease(ctx)
	if err != nil {
		return SearchFoodsResponse{}, err
	}
	items, err := s.repo.SearchFoodsByRelease(ctx, rel.ID, trimmed, MaxSearchLimit)
	if err != nil {
		return SearchFoodsResponse{}, err
	}
	if items == nil {
		items = []FoodSummary{}
	}
	if len(items) > MaxSearchLimit {
		items = items[:MaxSearchLimit]
	}
	return SearchFoodsResponse{
		Source:  rel.SourceCode,
		Release: rel,
		Foods:   items,
	}, nil
}

func (s *CatalogService) GetFoodByCode(ctx context.Context, code string) (FoodItem, ReleaseInfo, error) {
	normalized := strings.TrimSpace(code)
	if normalized == "" || strings.Contains(normalized, "/") {
		return FoodItem{}, ReleaseInfo{}, ErrFoodNotFound
	}
	rel, err := s.resolveRelease(ctx)
	if err != nil {
		return FoodItem{}, ReleaseInfo{}, err
	}
	item, found, err := s.repo.FindFoodByReleaseAndCode(ctx, rel.ID, normalized)
	if err != nil {
		return FoodItem{}, ReleaseInfo{}, err
	}
	if !found {
		return FoodItem{}, ReleaseInfo{}, ErrFoodNotFound
	}
	return item, rel, nil
}

func (s *CatalogService) GetFoodsByCodes(ctx context.Context, rawCodes []string) (FoodsResponse, error) {
	seen := make(map[string]struct{}, len(rawCodes))
	normalized := make([]string, 0, len(rawCodes))
	for _, raw := range rawCodes {
		code := strings.ToUpper(strings.TrimSpace(raw))
		if code == "" || strings.Contains(code, "/") {
			continue
		}
		if _, dup := seen[code]; dup {
			continue
		}
		seen[code] = struct{}{}
		normalized = append(normalized, code)
		if len(normalized) > MaxBatchCodes {
			return FoodsResponse{}, ErrBatchLimitExceeded
		}
	}
	if len(normalized) == 0 {
		return FoodsResponse{}, ErrBatchCodesRequired
	}
	rel, err := s.resolveRelease(ctx)
	if err != nil {
		return FoodsResponse{}, err
	}
	items, err := s.repo.FindFoodsByReleaseAndCodes(ctx, rel.ID, normalized)
	if err != nil {
		return FoodsResponse{}, err
	}
	if items == nil {
		items = []FoodItem{}
	}
	return FoodsResponse{
		Source:  rel.SourceCode,
		Release: rel,
		Foods:   items,
	}, nil
}

func (s *CatalogService) ListNutrientDefinitions(ctx context.Context) ([]NutrientDefinition, error) {
	defs, err := s.repo.ListActiveNutrientDefinitions(ctx)
	if err != nil {
		return nil, err
	}
	if defs == nil {
		defs = []NutrientDefinition{}
	}
	return defs, nil
}
