package http

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"business-management/internal/catalog"
)

type productService interface {
	List(context.Context, catalog.ListFilter) (catalog.ListResult, error)
	Get(context.Context, string) (catalog.Product, error)
	Create(context.Context, catalog.CreateInput) (catalog.Product, error)
	Update(context.Context, string, catalog.UpdateInput) (catalog.Product, error)
	ListVariants(context.Context, string) ([]catalog.Variant, error)
	CreateVariant(context.Context, string, catalog.CreateVariantInput) (catalog.Variant, error)
	UpdateVariant(context.Context, string, string, catalog.UpdateVariantInput) (catalog.Variant, error)
	ArchiveVariant(context.Context, string, string) error
}

func registerProductRoutes(mux *http.ServeMux, service productService) {
	mux.HandleFunc("GET /api/v1/products", func(w http.ResponseWriter, r *http.Request) { listProducts(w, r, service) })
	mux.HandleFunc("POST /api/v1/products", func(w http.ResponseWriter, r *http.Request) { createProduct(w, r, service) })
	mux.HandleFunc("GET /api/v1/products/{id}", func(w http.ResponseWriter, r *http.Request) { getProduct(w, r, service) })
	mux.HandleFunc("PATCH /api/v1/products/{id}", func(w http.ResponseWriter, r *http.Request) { updateProduct(w, r, service) })
	mux.HandleFunc("GET /api/v1/products/{id}/variants", func(w http.ResponseWriter, r *http.Request) { listProductVariants(w, r, service) })
	mux.HandleFunc("POST /api/v1/products/{id}/variants", func(w http.ResponseWriter, r *http.Request) { createProductVariant(w, r, service) })
	mux.HandleFunc("PATCH /api/v1/products/{id}/variants/{variantId}", func(w http.ResponseWriter, r *http.Request) { updateProductVariant(w, r, service) })
	mux.HandleFunc("DELETE /api/v1/products/{id}/variants/{variantId}", func(w http.ResponseWriter, r *http.Request) { archiveProductVariant(w, r, service) })
}

func listProducts(w http.ResponseWriter, r *http.Request, s productService) {
	q := r.URL.Query()
	page, err := queryInt(q.Get("page"), 1)
	if err != nil || page < 1 {
		writeError(w, http.StatusBadRequest, "invalid_query", "page must be a positive integer", requestIDFromContext(r.Context()))
		return
	}
	perPage, err := queryInt(q.Get("per_page"), 20)
	if err != nil || perPage < 1 || perPage > 100 {
		writeError(w, http.StatusBadRequest, "invalid_query", "per_page must be between 1 and 100", requestIDFromContext(r.Context()))
		return
	}
	if page > int(^uint(0)>>1)/perPage {
		writeError(w, http.StatusBadRequest, "invalid_query", "page is too large", requestIDFromContext(r.Context()))
		return
	}
	filter := catalog.ListFilter{Search: strings.TrimSpace(q.Get("search")), Status: q.Get("status"), ProductType: q.Get("product_type"), Sort: q.Get("sort"), Order: q.Get("order"), Limit: perPage, Offset: (page - 1) * perPage}
	result, err := s.List(r.Context(), filter)
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": result})
}

func getProduct(w http.ResponseWriter, r *http.Request, s productService) {
	item, err := s.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": item})
}

func createProduct(w http.ResponseWriter, r *http.Request, s productService) {
	var input catalog.CreateInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	item, err := s.Create(r.Context(), input)
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"data": item})
}

func updateProduct(w http.ResponseWriter, r *http.Request, s productService) {
	var input catalog.UpdateInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	item, err := s.Update(r.Context(), r.PathValue("id"), input)
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": item})
}

func listProductVariants(w http.ResponseWriter, r *http.Request, s productService) {
	items, err := s.ListVariants(r.Context(), r.PathValue("id"))
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": items})
}

func createProductVariant(w http.ResponseWriter, r *http.Request, s productService) {
	var input catalog.CreateVariantInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	item, err := s.CreateVariant(r.Context(), r.PathValue("id"), input)
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"data": item})
}

func updateProductVariant(w http.ResponseWriter, r *http.Request, s productService) {
	var input catalog.UpdateVariantInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	item, err := s.UpdateVariant(r.Context(), r.PathValue("id"), r.PathValue("variantId"), input)
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": item})
}

func archiveProductVariant(w http.ResponseWriter, r *http.Request, s productService) {
	if err := s.ArchiveVariant(r.Context(), r.PathValue("id"), r.PathValue("variantId")); err != nil {
		writeProductError(w, err, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeProductError(w http.ResponseWriter, err error, r *http.Request) {
	switch {
	case errors.Is(err, catalog.ErrNotFound), errors.Is(err, catalog.ErrVariantNotFound), errors.Is(err, catalog.ErrCategoryNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error(), requestIDFromContext(r.Context()))
	case errors.Is(err, catalog.ErrInvalid):
		writeError(w, http.StatusBadRequest, "validation_error", err.Error(), requestIDFromContext(r.Context()))
	case errors.Is(err, catalog.ErrConflict), errors.Is(err, catalog.ErrCategoryNotLeaf):
		writeError(w, http.StatusConflict, "conflict", err.Error(), requestIDFromContext(r.Context()))
	default:
		writeError(w, http.StatusInternalServerError, "internal_server_error", "an unexpected error occurred", requestIDFromContext(r.Context()))
	}
}
