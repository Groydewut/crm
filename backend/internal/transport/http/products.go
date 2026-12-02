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
	ListOptions(context.Context, string) ([]catalog.ProductOption, error)
	GetOption(context.Context, string, string) (catalog.ProductOption, error)
	CreateOption(context.Context, string, catalog.CreateOptionInput) (catalog.ProductOption, error)
	UpdateOption(context.Context, string, string, catalog.UpdateOptionInput) (catalog.ProductOption, error)
	ArchiveOption(context.Context, string, string) error
	ListOptionValues(context.Context, string, string) ([]catalog.ProductOptionValue, error)
	CreateOptionValue(context.Context, string, string, catalog.CreateOptionValueInput) (catalog.ProductOptionValue, error)
	UpdateOptionValue(context.Context, string, string, string, catalog.UpdateOptionValueInput) (catalog.ProductOptionValue, error)
	ArchiveOptionValue(context.Context, string, string, string) error
	ListVariantOptions(context.Context, string, string) ([]catalog.VariantOption, error)
	SetVariantOption(context.Context, string, string, catalog.SetVariantOptionInput) error
	RemoveVariantOption(context.Context, string, string, string) error
	CheckPublication(context.Context, string) ([]catalog.PublicationIssue, error)
	Publish(context.Context, string) (catalog.Product, error)
}

func registerProductRoutes(mux *http.ServeMux, service productService) {
	mux.HandleFunc("GET /api/v1/products", func(w http.ResponseWriter, r *http.Request) { listProducts(w, r, service) })
	mux.HandleFunc("POST /api/v1/products", func(w http.ResponseWriter, r *http.Request) { createProduct(w, r, service) })
	mux.HandleFunc("GET /api/v1/products/{id}", func(w http.ResponseWriter, r *http.Request) { getProduct(w, r, service) })
	mux.HandleFunc("PATCH /api/v1/products/{id}", func(w http.ResponseWriter, r *http.Request) { updateProduct(w, r, service) })
	mux.HandleFunc("GET /api/v1/products/{id}/publication-check", func(w http.ResponseWriter, r *http.Request) { checkProductPublication(w, r, service) })
	mux.HandleFunc("POST /api/v1/products/{id}/publish", func(w http.ResponseWriter, r *http.Request) { publishProduct(w, r, service) })
	mux.HandleFunc("GET /api/v1/products/{id}/variants", func(w http.ResponseWriter, r *http.Request) { listProductVariants(w, r, service) })
	mux.HandleFunc("POST /api/v1/products/{id}/variants", func(w http.ResponseWriter, r *http.Request) { createProductVariant(w, r, service) })
	mux.HandleFunc("PATCH /api/v1/products/{id}/variants/{variantId}", func(w http.ResponseWriter, r *http.Request) { updateProductVariant(w, r, service) })
	mux.HandleFunc("DELETE /api/v1/products/{id}/variants/{variantId}", func(w http.ResponseWriter, r *http.Request) { archiveProductVariant(w, r, service) })
	mux.HandleFunc("GET /api/v1/products/{id}/variants/{variantId}/options", func(w http.ResponseWriter, r *http.Request) { listVariantOptions(w, r, service) })
	mux.HandleFunc("PUT /api/v1/products/{id}/variants/{variantId}/options", func(w http.ResponseWriter, r *http.Request) { setVariantOption(w, r, service) })
	mux.HandleFunc("DELETE /api/v1/products/{id}/variants/{variantId}/options/{optionId}", func(w http.ResponseWriter, r *http.Request) { removeVariantOption(w, r, service) })
	mux.HandleFunc("GET /api/v1/products/{id}/options", func(w http.ResponseWriter, r *http.Request) { listProductOptions(w, r, service) })
	mux.HandleFunc("POST /api/v1/products/{id}/options", func(w http.ResponseWriter, r *http.Request) { createProductOption(w, r, service) })
	mux.HandleFunc("GET /api/v1/products/{id}/options/{optionId}", func(w http.ResponseWriter, r *http.Request) { getProductOption(w, r, service) })
	mux.HandleFunc("PATCH /api/v1/products/{id}/options/{optionId}", func(w http.ResponseWriter, r *http.Request) { updateProductOption(w, r, service) })
	mux.HandleFunc("DELETE /api/v1/products/{id}/options/{optionId}", func(w http.ResponseWriter, r *http.Request) { archiveProductOption(w, r, service) })
	mux.HandleFunc("GET /api/v1/products/{id}/options/{optionId}/values", func(w http.ResponseWriter, r *http.Request) { listProductOptionValues(w, r, service) })
	mux.HandleFunc("POST /api/v1/products/{id}/options/{optionId}/values", func(w http.ResponseWriter, r *http.Request) { createProductOptionValue(w, r, service) })
	mux.HandleFunc("PATCH /api/v1/products/{id}/options/{optionId}/values/{valueId}", func(w http.ResponseWriter, r *http.Request) { updateProductOptionValue(w, r, service) })
	mux.HandleFunc("DELETE /api/v1/products/{id}/options/{optionId}/values/{valueId}", func(w http.ResponseWriter, r *http.Request) { archiveProductOptionValue(w, r, service) })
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

func checkProductPublication(w http.ResponseWriter, r *http.Request, s productService) {
	issues, err := s.CheckPublication(r.Context(), r.PathValue("id"))
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"ready": len(issues) == 0, "issues": issues}})
}

func publishProduct(w http.ResponseWriter, r *http.Request, s productService) {
	item, err := s.Publish(r.Context(), r.PathValue("id"))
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
	var blocked *catalog.PublicationBlockedError
	if errors.As(err, &blocked) {
		payload := map[string]any{"error": map[string]any{"code": "publication_blocked", "message": err.Error(), "issues": blocked.Issues}}
		if requestID := requestIDFromContext(r.Context()); requestID != "" {
			payload["request_id"] = requestID
		}
		writeJSON(w, http.StatusConflict, payload)
		return
	}
	switch {
	case errors.Is(err, catalog.ErrNotFound), errors.Is(err, catalog.ErrVariantNotFound), errors.Is(err, catalog.ErrCategoryNotFound), errors.Is(err, catalog.ErrOptionNotFound), errors.Is(err, catalog.ErrOptionValueNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error(), requestIDFromContext(r.Context()))
	case errors.Is(err, catalog.ErrInvalid):
		writeError(w, http.StatusBadRequest, "validation_error", err.Error(), requestIDFromContext(r.Context()))
	case errors.Is(err, catalog.ErrConflict), errors.Is(err, catalog.ErrCategoryNotLeaf):
		writeError(w, http.StatusConflict, "conflict", err.Error(), requestIDFromContext(r.Context()))
	default:
		writeError(w, http.StatusInternalServerError, "internal_server_error", "an unexpected error occurred", requestIDFromContext(r.Context()))
	}
}

func listProductOptions(w http.ResponseWriter, r *http.Request, s productService) {
	items, err := s.ListOptions(r.Context(), r.PathValue("id"))
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": items})
}
func getProductOption(w http.ResponseWriter, r *http.Request, s productService) {
	item, err := s.GetOption(r.Context(), r.PathValue("id"), r.PathValue("optionId"))
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": item})
}
func createProductOption(w http.ResponseWriter, r *http.Request, s productService) {
	var input catalog.CreateOptionInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	item, err := s.CreateOption(r.Context(), r.PathValue("id"), input)
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"data": item})
}
func updateProductOption(w http.ResponseWriter, r *http.Request, s productService) {
	var input catalog.UpdateOptionInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	item, err := s.UpdateOption(r.Context(), r.PathValue("id"), r.PathValue("optionId"), input)
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": item})
}
func archiveProductOption(w http.ResponseWriter, r *http.Request, s productService) {
	if err := s.ArchiveOption(r.Context(), r.PathValue("id"), r.PathValue("optionId")); err != nil {
		writeProductError(w, err, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func listProductOptionValues(w http.ResponseWriter, r *http.Request, s productService) {
	items, err := s.ListOptionValues(r.Context(), r.PathValue("id"), r.PathValue("optionId"))
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": items})
}
func createProductOptionValue(w http.ResponseWriter, r *http.Request, s productService) {
	var input catalog.CreateOptionValueInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	item, err := s.CreateOptionValue(r.Context(), r.PathValue("id"), r.PathValue("optionId"), input)
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"data": item})
}
func updateProductOptionValue(w http.ResponseWriter, r *http.Request, s productService) {
	var input catalog.UpdateOptionValueInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	item, err := s.UpdateOptionValue(r.Context(), r.PathValue("id"), r.PathValue("optionId"), r.PathValue("valueId"), input)
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": item})
}
func archiveProductOptionValue(w http.ResponseWriter, r *http.Request, s productService) {
	if err := s.ArchiveOptionValue(r.Context(), r.PathValue("id"), r.PathValue("optionId"), r.PathValue("valueId")); err != nil {
		writeProductError(w, err, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func listVariantOptions(w http.ResponseWriter, r *http.Request, s productService) {
	items, err := s.ListVariantOptions(r.Context(), r.PathValue("id"), r.PathValue("variantId"))
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": items})
}

func setVariantOption(w http.ResponseWriter, r *http.Request, s productService) {
	var input catalog.SetVariantOptionInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	if err := s.SetVariantOption(r.Context(), r.PathValue("id"), r.PathValue("variantId"), input); err != nil {
		writeProductError(w, err, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func removeVariantOption(w http.ResponseWriter, r *http.Request, s productService) {
	if err := s.RemoveVariantOption(r.Context(), r.PathValue("id"), r.PathValue("variantId"), r.PathValue("optionId")); err != nil {
		writeProductError(w, err, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
