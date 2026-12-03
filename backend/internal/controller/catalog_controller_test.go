package controller

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"nutricount/backend/internal/service"
)

type stubCatalogService struct {
	health     service.HealthStatus
	searchResp service.SearchFoodsResponse
	batchResp  service.FoodsResponse
	food       service.FoodItem
	release    service.ReleaseInfo
	nutrients  []service.NutrientDefinition
	err        error
}

func (s stubCatalogService) CheckReadiness(context.Context) error {
	return s.err
}
func (s stubCatalogService) CheckHealth(context.Context) (service.HealthStatus, error) {
	return s.health, s.err
}
func (s stubCatalogService) SearchFoods(context.Context, string) (service.SearchFoodsResponse, error) {
	return s.searchResp, s.err
}
func (s stubCatalogService) GetFoodByCode(context.Context, string) (service.FoodItem, service.ReleaseInfo, error) {
	return s.food, s.release, s.err
}
func (s stubCatalogService) GetFoodsByCodes(context.Context, []string) (service.FoodsResponse, error) {
	return s.batchResp, s.err
}
func (s stubCatalogService) ListNutrientDefinitions(context.Context) ([]service.NutrientDefinition, error) {
	return s.nutrients, s.err
}

func TestCatalogController_ReadOnlyAndHealthRedaction(t *testing.T) {
	// 1. Read-only enforcement on mutating methods
	h := NewCatalogController(stubCatalogService{}).Routes()
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, "/api/foods?q=beras", nil))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s /api/foods want 405, got %d", method, rec.Code)
		}
	}

	// 2. OPTIONS preflight returns 204
	recOpt := httptest.NewRecorder()
	h.ServeHTTP(recOpt, httptest.NewRequest(http.MethodOptions, "/api/foods", nil))
	if recOpt.Code != http.StatusNoContent {
		t.Fatalf("OPTIONS /api/foods want 204, got %d", recOpt.Code)
	}

	// 3. /api/health redacts internal DB errors on 500
	h500 := NewCatalogController(stubCatalogService{err: errors.New("dial tcp 127.0.0.1:5432: secret host detail")}).Routes()
	rec500 := httptest.NewRecorder()
	h500.ServeHTTP(rec500, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if rec500.Code != http.StatusInternalServerError {
		t.Fatalf("want 500, got %d", rec500.Code)
	}
	body := rec500.Body.String()
	if strings.Contains(body, "127.0.0.1") || strings.Contains(body, "secret host detail") {
		t.Fatalf("internal error leaked in /api/health response: %s", body)
	}
	if !strings.Contains(body, "database unavailable") {
		t.Fatalf("expected generic error message, got: %s", body)
	}

	// 4. ErrSearchQueryRequired and batch errors map to 400
	h400 := NewCatalogController(stubCatalogService{err: service.ErrSearchQueryRequired}).Routes()
	rec400 := httptest.NewRecorder()
	h400.ServeHTTP(rec400, httptest.NewRequest(http.MethodGet, "/api/foods", nil))
	if rec400.Code != http.StatusBadRequest {
		t.Fatalf("GET /api/foods without q want 400, got %d", rec400.Code)
	}
	hBatch400 := NewCatalogController(stubCatalogService{err: service.ErrBatchLimitExceeded}).Routes()
	recBatch400 := httptest.NewRecorder()
	hBatch400.ServeHTTP(recBatch400, httptest.NewRequest(http.MethodGet, "/api/foods/batch?codes=AR001", nil))
	if recBatch400.Code != http.StatusBadRequest {
		t.Fatalf("GET /api/foods/batch ErrBatchLimitExceeded want 400, got %d", recBatch400.Code)
	}

	// 5. ErrNoActiveRelease maps to 503 on /api/health, /api/foods?q=beras, /api/foods/batch, and /api/foods/AR001
	h503 := NewCatalogController(stubCatalogService{err: service.ErrNoActiveRelease}).Routes()
	for _, path := range []string{"/api/health", "/api/foods?q=beras", "/api/foods/batch?codes=AR001", "/api/foods/AR001"} {
		rec := httptest.NewRecorder()
		h503.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("GET %s want 503, got %d", path, rec.Code)
		}
	}

	// 6. ErrFoodNotFound maps to 404
	h404 := NewCatalogController(stubCatalogService{err: service.ErrFoodNotFound}).Routes()
	rec404 := httptest.NewRecorder()
	h404.ServeHTTP(rec404, httptest.NewRequest(http.MethodGet, "/api/foods/NOPE", nil))
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("GET /api/foods/NOPE want 404, got %d", rec404.Code)
	}

	// 7. /api/ready returns 200 when DB is reachable and 503 with redacted error on DB failure
	recReadyOK := httptest.NewRecorder()
	h.ServeHTTP(recReadyOK, httptest.NewRequest(http.MethodGet, "/api/ready", nil))
	if recReadyOK.Code != http.StatusOK {
		t.Fatalf("GET /api/ready want 200, got %d", recReadyOK.Code)
	}
	recReadyErr := httptest.NewRecorder()
	h500.ServeHTTP(recReadyErr, httptest.NewRequest(http.MethodGet, "/api/ready", nil))
	if recReadyErr.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET /api/ready on DB error want 503, got %d", recReadyErr.Code)
	}
	if strings.Contains(recReadyErr.Body.String(), "secret host detail") {
		t.Fatalf("internal error leaked in /api/ready response: %s", recReadyErr.Body.String())
	}
}
