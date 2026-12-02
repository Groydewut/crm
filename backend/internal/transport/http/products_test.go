package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"business-management/internal/catalog"
)

type fakeProductService struct {
	created catalog.CreateInput
	updated catalog.UpdateInput
}

func (f *fakeProductService) List(_ context.Context, filter catalog.ListFilter) (catalog.ListResult, error) {
	return catalog.ListResult{Page: 1, PerPage: filter.Limit}, nil
}
func (f *fakeProductService) Get(_ context.Context, id string) (catalog.Product, error) {
	return catalog.Product{ID: id}, nil
}
func (f *fakeProductService) Create(_ context.Context, in catalog.CreateInput) (catalog.Product, error) {
	f.created = in
	return catalog.Product{Name: in.Name}, nil
}
func (f *fakeProductService) Update(_ context.Context, id string, in catalog.UpdateInput) (catalog.Product, error) {
	f.updated = in
	return catalog.Product{ID: id}, nil
}

func TestCreateProductRejectsUnknownJSONFields(t *testing.T) {
	mux := http.NewServeMux()
	registerProductRoutes(mux, &fakeProductService{})
	r := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/products", strings.NewReader(`{"sku":"SKU-1","name":"Table","slug":"table","product_type":"ready","unknown":true}`))
	mux.ServeHTTP(r, req)
	if r.Code != http.StatusBadRequest {
		t.Fatalf("status=%d, body=%s", r.Code, r.Body.String())
	}
}
func TestCreateProductReturnsCreated(t *testing.T) {
	service := &fakeProductService{}
	mux := http.NewServeMux()
	registerProductRoutes(mux, service)
	r := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/products", strings.NewReader(`{"sku":"SKU-1","name":"Table","slug":"table","product_type":"ready"}`))
	mux.ServeHTTP(r, req)
	if r.Code != http.StatusCreated {
		t.Fatalf("status=%d, body=%s", r.Code, r.Body.String())
	}
	if service.created.SKU != "SKU-1" {
		t.Fatalf("SKU=%q", service.created.SKU)
	}
}
func TestPatchProductPreservesExplicitNull(t *testing.T) {
	service := &fakeProductService{}
	mux := http.NewServeMux()
	registerProductRoutes(mux, service)
	r := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/products/123e4567-e89b-12d3-a456-426614174000", strings.NewReader(`{"description":null,"base_price":null}`))
	mux.ServeHTTP(r, req)
	if r.Code != http.StatusOK {
		t.Fatalf("status=%d, body=%s", r.Code, r.Body.String())
	}
	if !service.updated.Description.Set || !service.updated.BasePrice.Set {
		t.Fatal("explicit null fields were not preserved")
	}
}
