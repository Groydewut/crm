package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"business-management/internal/categories"
)

type categoryService interface {
	List(ctx context.Context, filter categories.ListFilter) (categories.ListResult, error)
	Get(ctx context.Context, id string) (categories.Category, error)
	Create(ctx context.Context, input categories.CreateInput) (categories.Category, error)
	Update(ctx context.Context, id string, input categories.UpdateInput) (categories.Category, error)
	Delete(ctx context.Context, id string) error
}

func registerCategoryRoutes(mux *http.ServeMux, service categoryService) {
	mux.HandleFunc("GET /api/v1/categories", func(w http.ResponseWriter, r *http.Request) { listCategories(w, r, service) })
	mux.HandleFunc("POST /api/v1/categories", func(w http.ResponseWriter, r *http.Request) { createCategory(w, r, service) })
	mux.HandleFunc("GET /api/v1/categories/{id}", func(w http.ResponseWriter, r *http.Request) { getCategory(w, r, service) })
	mux.HandleFunc("PATCH /api/v1/categories/{id}", func(w http.ResponseWriter, r *http.Request) { updateCategory(w, r, service) })
	mux.HandleFunc("DELETE /api/v1/categories/{id}", func(w http.ResponseWriter, r *http.Request) { deleteCategory(w, r, service) })
}

func listCategories(w http.ResponseWriter, r *http.Request, s categoryService) {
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
	filter := categories.ListFilter{Search: strings.TrimSpace(q.Get("search")), Sort: q.Get("sort"), Order: q.Get("order"), Limit: perPage, Offset: (page - 1) * perPage}
	if raw, ok := q["parent_id"]; ok {
		if len(raw) == 0 || raw[0] == "" {
			writeError(w, http.StatusBadRequest, "invalid_query", "parent_id cannot be empty; use parent_id=root for root categories", requestIDFromContext(r.Context()))
			return
		}
		if raw[0] != "root" {
			filter.ParentID = &raw[0]
		} else {
			filter.ParentIsNull = true
		}
	}
	if raw := q.Get("is_active"); raw != "" {
		value, err := strconv.ParseBool(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_query", "is_active must be true or false", requestIDFromContext(r.Context()))
			return
		}
		filter.Active = &value
	}
	result, err := s.List(r.Context(), filter)
	if err != nil {
		writeCategoryError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": result})
}
func getCategory(w http.ResponseWriter, r *http.Request, s categoryService) {
	item, err := s.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		writeCategoryError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": item})
}
func createCategory(w http.ResponseWriter, r *http.Request, s categoryService) {
	var input categories.CreateInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	item, err := s.Create(r.Context(), input)
	if err != nil {
		writeCategoryError(w, err, r)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"data": item})
}
func updateCategory(w http.ResponseWriter, r *http.Request, s categoryService) {
	var input categories.UpdateInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	item, err := s.Update(r.Context(), r.PathValue("id"), input)
	if err != nil {
		writeCategoryError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": item})
}
func deleteCategory(w http.ResponseWriter, r *http.Request, s categoryService) {
	if err := s.Delete(r.Context(), r.PathValue("id")); err != nil {
		writeCategoryError(w, err, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("request body must contain a single JSON object")
	}
	return nil
}
func queryInt(raw string, fallback int) (int, error) {
	if raw == "" {
		return fallback, nil
	}
	return strconv.Atoi(raw)
}
func writeCategoryError(w http.ResponseWriter, err error, r *http.Request) {
	switch {
	case errors.Is(err, categories.ErrParentNotFound):
		writeError(w, http.StatusNotFound, "not_found", "parent category not found", requestIDFromContext(r.Context()))
	case errors.Is(err, categories.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "category not found", requestIDFromContext(r.Context()))
	case errors.Is(err, categories.ErrInvalid):
		writeError(w, http.StatusBadRequest, "validation_error", err.Error(), requestIDFromContext(r.Context()))
	case errors.Is(err, categories.ErrConflict), errors.Is(err, categories.ErrHasProducts), errors.Is(err, categories.ErrHasChildren), errors.Is(err, categories.ErrPrimaryProduct):
		writeError(w, http.StatusConflict, "conflict", err.Error(), requestIDFromContext(r.Context()))
	default:
		writeError(w, http.StatusInternalServerError, "internal_server_error", "an unexpected error occurred", requestIDFromContext(r.Context()))
	}
}
