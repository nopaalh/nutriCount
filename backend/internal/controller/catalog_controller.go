package controller

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"

	"nutricount/backend/internal/service"
)

// CatalogService defines the service contract consumed by CatalogController.
type CatalogService interface {
	CheckReadiness(ctx context.Context) error
	CheckHealth(ctx context.Context) (service.HealthStatus, error)
	SearchFoods(ctx context.Context, query string) (service.SearchFoodsResponse, error)
	GetFoodByCode(ctx context.Context, code string) (service.FoodItem, service.ReleaseInfo, error)
	GetFoodsByCodes(ctx context.Context, codes []string) (service.FoodsResponse, error)
	ListNutrientDefinitions(ctx context.Context) ([]service.NutrientDefinition, error)
}

// CatalogController is the thin HTTP presentation layer for the read-only catalog API.
type CatalogController struct {
	svc CatalogService
}

func NewCatalogController(svc CatalogService) *CatalogController {
	return &CatalogController{svc: svc}
}

func (c *CatalogController) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/ready", c.handleReady)
	mux.HandleFunc("/api/health", c.handleHealth)
	mux.HandleFunc("/api/foods", c.handleFoods)
	mux.HandleFunc("/api/foods/batch", c.handleFoodsBatch)
	mux.HandleFunc("/api/foods/", c.handleFoodByCode)
	mux.HandleFunc("/api/nutrients", c.handleNutrients)
	return withReadOnlyAndCORS(mux)
}

func withReadOnlyAndCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{
				"error": "read-only API: only GET is allowed",
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (c *CatalogController) handleReady(w http.ResponseWriter, r *http.Request) {
	if err := c.svc.CheckReadiness(r.Context()); err != nil {
		log.Printf("readiness check failed: %v", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"status": "error",
			"error":  "database unavailable",
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"status":   "ok",
		"database": "ok",
	})
}

func (c *CatalogController) handleHealth(w http.ResponseWriter, r *http.Request) {
	status, err := c.svc.CheckHealth(r.Context())
	if err != nil {
		if errors.Is(err, service.ErrNoActiveRelease) {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{
				"status": "error",
				"error":  service.ErrNoActiveRelease.Error(),
			})
			return
		}
		log.Printf("health check failed: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"status": "error",
			"error":  "database unavailable",
		})
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (c *CatalogController) handleFoods(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	resp, err := c.svc.SearchFoods(r.Context(), q)
	if err != nil {
		if errors.Is(err, service.ErrSearchQueryRequired) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if errors.Is(err, service.ErrNoActiveRelease) {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
			return
		}
		log.Printf("search foods failed: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to search foods"})
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (c *CatalogController) handleFoodsBatch(w http.ResponseWriter, r *http.Request) {
	raw := r.URL.Query().Get("codes")
	var codes []string
	if strings.TrimSpace(raw) != "" {
		codes = strings.Split(raw, ",")
	}
	resp, err := c.svc.GetFoodsByCodes(r.Context(), codes)
	if err != nil {
		if errors.Is(err, service.ErrBatchCodesRequired) || errors.Is(err, service.ErrBatchLimitExceeded) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if errors.Is(err, service.ErrNoActiveRelease) {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
			return
		}
		log.Printf("batch foods failed: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to load foods"})
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (c *CatalogController) handleFoodByCode(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/api/foods/"))
	if code == "" || strings.Contains(code, "/") {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "food not found"})
		return
	}
	item, rel, err := c.svc.GetFoodByCode(r.Context(), code)
	if err != nil {
		if errors.Is(err, service.ErrFoodNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "food not found"})
			return
		}
		if errors.Is(err, service.ErrNoActiveRelease) {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
			return
		}
		log.Printf("get food %q failed: %v", code, err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to load food"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"source":  rel.SourceCode,
		"release": rel,
		"food":    item,
	})
}

func (c *CatalogController) handleNutrients(w http.ResponseWriter, r *http.Request) {
	defs, err := c.svc.ListNutrientDefinitions(r.Context())
	if err != nil {
		log.Printf("list nutrients failed: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to load nutrient definitions"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"nutrients": defs})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
