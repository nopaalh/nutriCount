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
	health    service.HealthStatus
	foodsResp service.FoodsResponse
	food      service.FoodItem
	release   service.ReleaseInfo
	nutrients []service.NutrientDefinition
	err       error
}

func (s stubCatalogService) CheckHealth(context.Context) (service.HealthStatus, error) {
	return s.health, s.err
}
func (s stubCatalogService) ListFoods(context.Context, string, string) (service.FoodsResponse, error) {
	return s.foodsResp, s.err
}
func (s stubCatalogService) GetFoodByCode(context.Context, string) (service.FoodItem, service.ReleaseInfo, error) {
	return s.food, s.release, s.err
}
func (s stubCatalogService) ListNutrientDefinitions(context.Context) ([]service.NutrientDefinition, error) {
	return s.nutrients, s.err
}

func TestCatalogController_ReadOnlyAndHealthRedaction(t *testing.T) {
	// 1. Read-only enforcement on mutating methods
	h := NewCatalogController(stubCatalogService{}).Routes()
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, "/api/foods", nil))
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

	// 4. ErrNoActiveRelease maps to 503 on /api/health and /api/foods
	h503 := NewCatalogController(stubCatalogService{err: service.ErrNoActiveRelease}).Routes()
	for _, path := range []string{"/api/health", "/api/foods", "/api/foods/AR001"} {
		rec := httptest.NewRecorder()
		h503.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("GET %s want 503, got %d", path, rec.Code)
		}
	}

	// 5. ErrFoodNotFound maps to 404
	h404 := NewCatalogController(stubCatalogService{err: service.ErrFoodNotFound}).Routes()
	rec404 := httptest.NewRecorder()
	h404.ServeHTTP(rec404, httptest.NewRequest(http.MethodGet, "/api/foods/NOPE", nil))
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("GET /api/foods/NOPE want 404, got %d", rec404.Code)
	}
}
