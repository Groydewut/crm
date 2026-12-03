package http

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"business-management/internal/costing"
)

type costingService interface {
	GetVariantCost(context.Context, string) (costing.CostBreakdown, error)
	GetProductCosts(context.Context, string) (costing.ProductCosting, error)
}

func registerCostingRoutes(mux *http.ServeMux, s costingService) {
	mux.HandleFunc("GET /api/v1/variants/{variant_id}/costing", func(w http.ResponseWriter, r *http.Request) {
		result, err := s.GetVariantCost(r.Context(), r.PathValue("variant_id"))
		if err != nil {
			writeCostingError(w, err, r)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"data": result})
	})
	mux.HandleFunc("GET /api/v1/products/{product_id}/costing", func(w http.ResponseWriter, r *http.Request) {
		result, err := s.GetProductCosts(r.Context(), r.PathValue("product_id"))
		if err != nil {
			writeCostingError(w, err, r)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"data": result})
	})
}

func writeCostingError(w http.ResponseWriter, err error, r *http.Request) {
	if !errors.Is(err, costing.ErrNotFound) && !errors.Is(err, costing.ErrInvalid) {
		slog.ErrorContext(r.Context(), "costing request failed",
			slog.String("request_id", requestIDFromContext(r.Context())),
			slog.String("path", r.URL.Path),
			slog.Any("error", err),
		)
	}
	switch {
	case errors.Is(err, costing.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "requested product or variant was not found", requestIDFromContext(r.Context()))
	case errors.Is(err, costing.ErrInvalid):
		writeError(w, http.StatusBadRequest, "validation_error", "product_id or variant_id must be a UUID", requestIDFromContext(r.Context()))
	default:
		writeError(w, http.StatusInternalServerError, "internal_server_error", "an unexpected error occurred", requestIDFromContext(r.Context()))
	}
}
