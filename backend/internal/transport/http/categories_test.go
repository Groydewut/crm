package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"business-management/internal/categories"
)

type fakeCategoryService struct {
	created categories.CreateInput
	updated categories.UpdateInput
	deleted bool
}

func (f *fakeCategoryService) List(_ context.Context, filter categories.ListFilter) (categories.ListResult, error) {
	return categories.ListResult{Page: 1, PerPage: filter.Limit}, nil
}
func (f *fakeCategoryService) Get(_ context.Context, id string) (categories.Category, error) {
	return categories.Category{ID: id}, nil
}
func (f *fakeCategoryService) Create(_ context.Context, input categories.CreateInput) (categories.Category, error) {
	f.created = input
	return categories.Category{Name: input.Name, Slug: input.Slug}, nil
}
func (f *fakeCategoryService) Update(_ context.Context, id string, input categories.UpdateInput) (categories.Category, error) {
	f.updated = input
	return categories.Category{ID: id}, nil
}
func (f *fakeCategoryService) Delete(_ context.Context, id string) error {
	f.deleted = true
	return nil
}

func TestCreateCategoryRejectsUnknownJSONFields(t *testing.T) {
	service := &fakeCategoryService{}
	mux := http.NewServeMux()
	registerCategoryRoutes(mux, service)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/categories", strings.NewReader(`{"name":"Tables","slug":"tables","unexpected":true}`))
	mux.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status=%d, want %d", recorder.Code, http.StatusBadRequest)
	}
}
func TestCreateCategoryReturnsCreated(t *testing.T) {
	service := &fakeCategoryService{}
	mux := http.NewServeMux()
	registerCategoryRoutes(mux, service)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/categories", strings.NewReader(`{"name":"Tables","slug":"tables"}`))
	mux.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("status=%d, want %d: %s", recorder.Code, http.StatusCreated, recorder.Body.String())
	}
	if service.created.Name != "Tables" {
		t.Fatalf("created name=%q", service.created.Name)
	}
}
func TestListCategoriesParsesRootFilter(t *testing.T) {
	service := &fakeCategoryService{}
	mux := http.NewServeMux()
	registerCategoryRoutes(mux, service)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/categories?parent_id=root&page=2&per_page=10", nil)
	mux.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status=%d, want %d", recorder.Code, http.StatusOK)
	}
}

type missingParentCategoryService struct{ fakeCategoryService }

func (f *missingParentCategoryService) Create(_ context.Context, _ categories.CreateInput) (categories.Category, error) {
	return categories.Category{}, categories.ErrParentNotFound
}

func TestCreateCategoryReturnsNotFoundWhenParentDoesNotExist(t *testing.T) {
	service := &missingParentCategoryService{}
	mux := http.NewServeMux()
	registerCategoryRoutes(mux, service)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/categories", strings.NewReader(`{"parent_id":"123e4567-e89b-12d3-a456-426614174000","name":"Tables","slug":"tables"}`))
	mux.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status=%d, want %d: %s", recorder.Code, http.StatusNotFound, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "parent category not found") {
		t.Fatalf("response should identify missing parent: %s", recorder.Body.String())
	}
}
