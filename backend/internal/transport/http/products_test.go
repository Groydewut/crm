package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"business-management/internal/catalog"
)

type fakeProductService struct {
	created           catalog.CreateInput
	updated           catalog.UpdateInput
	createdVariant    catalog.CreateVariantInput
	updatedVariant    catalog.UpdateVariantInput
	archivedVariant   bool
	publicationIssues []catalog.PublicationIssue
	published         bool
	publishErr        error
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
func (f *fakeProductService) ListVariants(context.Context, string) ([]catalog.Variant, error) {
	return []catalog.Variant{}, nil
}
func (f *fakeProductService) CreateVariant(_ context.Context, _ string, in catalog.CreateVariantInput) (catalog.Variant, error) {
	f.createdVariant = in
	return catalog.Variant{}, nil
}
func (f *fakeProductService) UpdateVariant(_ context.Context, _, _ string, in catalog.UpdateVariantInput) (catalog.Variant, error) {
	f.updatedVariant = in
	return catalog.Variant{}, nil
}
func (f *fakeProductService) ArchiveVariant(context.Context, string, string) error {
	f.archivedVariant = true
	return nil
}
func (f *fakeProductService) ListOptions(context.Context, string) ([]catalog.ProductOption, error) {
	return []catalog.ProductOption{}, nil
}
func (f *fakeProductService) GetOption(context.Context, string, string) (catalog.ProductOption, error) {
	return catalog.ProductOption{}, nil
}
func (f *fakeProductService) CreateOption(_ context.Context, _ string, in catalog.CreateOptionInput) (catalog.ProductOption, error) {
	return catalog.ProductOption{Name: in.Name}, nil
}
func (f *fakeProductService) UpdateOption(context.Context, string, string, catalog.UpdateOptionInput) (catalog.ProductOption, error) {
	return catalog.ProductOption{}, nil
}
func (f *fakeProductService) ArchiveOption(context.Context, string, string) error { return nil }
func (f *fakeProductService) ListOptionValues(context.Context, string, string) ([]catalog.ProductOptionValue, error) {
	return []catalog.ProductOptionValue{}, nil
}
func (f *fakeProductService) CreateOptionValue(_ context.Context, _, _ string, in catalog.CreateOptionValueInput) (catalog.ProductOptionValue, error) {
	return catalog.ProductOptionValue{Value: in.Value}, nil
}
func (f *fakeProductService) UpdateOptionValue(context.Context, string, string, string, catalog.UpdateOptionValueInput) (catalog.ProductOptionValue, error) {
	return catalog.ProductOptionValue{}, nil
}
func (f *fakeProductService) ArchiveOptionValue(context.Context, string, string, string) error {
	return nil
}
func (f *fakeProductService) ListVariantOptions(context.Context, string, string) ([]catalog.VariantOption, error) {
	return []catalog.VariantOption{}, nil
}
func (f *fakeProductService) SetVariantOption(context.Context, string, string, catalog.SetVariantOptionInput) error {
	return nil
}
func (f *fakeProductService) RemoveVariantOption(context.Context, string, string, string) error {
	return nil
}
func (f *fakeProductService) CheckPublication(context.Context, string) ([]catalog.PublicationIssue, error) {
	return f.publicationIssues, nil
}
func (f *fakeProductService) Publish(_ context.Context, id string) (catalog.Product, error) {
	if f.publishErr != nil {
		return catalog.Product{}, f.publishErr
	}
	f.published = true
	return catalog.Product{ID: id, Status: "published"}, nil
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

func TestCreateProductVariantReturnsCreated(t *testing.T) {
	service := &fakeProductService{}
	mux := http.NewServeMux()
	registerProductRoutes(mux, service)
	r := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/products/123e4567-e89b-12d3-a456-426614174000/variants", strings.NewReader(`{"name_override":"Red"}`))
	mux.ServeHTTP(r, req)
	if r.Code != http.StatusCreated {
		t.Fatalf("status=%d, body=%s", r.Code, r.Body.String())
	}
	if service.createdVariant.NameOverride != "Red" {
		t.Fatalf("input=%+v", service.createdVariant)
	}
}

func TestCreateProductVariantCanOmitNameOverride(t *testing.T) {
	service := &fakeProductService{}
	mux := http.NewServeMux()
	registerProductRoutes(mux, service)
	r := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/products/123e4567-e89b-12d3-a456-426614174000/variants", strings.NewReader(`{"price_adjustment":"150.00"}`))
	mux.ServeHTTP(r, req)
	if r.Code != http.StatusCreated {
		t.Fatalf("status=%d, body=%s", r.Code, r.Body.String())
	}
	if service.createdVariant.NameOverride != "" {
		t.Fatalf("expected empty name_override, got %q", service.createdVariant.NameOverride)
	}
}

func TestCreateProductOptionReturnsCreated(t *testing.T) {
	service := &fakeProductService{}
	mux := http.NewServeMux()
	registerProductRoutes(mux, service)
	r := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/products/123e4567-e89b-12d3-a456-426614174000/options", strings.NewReader(`{"name":"Материал","is_required":true}`))
	mux.ServeHTTP(r, req)
	if r.Code != http.StatusCreated {
		t.Fatalf("status=%d, body=%s", r.Code, r.Body.String())
	}
}

func TestPutVariantOptionReturnsNoContent(t *testing.T) {
	mux := http.NewServeMux()
	registerProductRoutes(mux, &fakeProductService{})
	r := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/products/123e4567-e89b-12d3-a456-426614174000/variants/123e4567-e89b-12d3-a456-426614174001/options", strings.NewReader(`{"option_id":"123e4567-e89b-12d3-a456-426614174002","value_id":"123e4567-e89b-12d3-a456-426614174003"}`))
	mux.ServeHTTP(r, req)
	if r.Code != http.StatusNoContent {
		t.Fatalf("status=%d, body=%s", r.Code, r.Body.String())
	}
}

func TestPublicationCheckReturnsMissingRequiredOptions(t *testing.T) {
	service := &fakeProductService{publicationIssues: []catalog.PublicationIssue{{VariantSKU: "SKU-V01", OptionName: "Материал"}}}
	mux := http.NewServeMux()
	registerProductRoutes(mux, service)
	r := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/products/123e4567-e89b-12d3-a456-426614174000/publication-check", nil)
	mux.ServeHTTP(r, req)
	if r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"ready":false`) || !strings.Contains(r.Body.String(), `"option_name":"Материал"`) {
		t.Fatalf("status=%d, body=%s", r.Code, r.Body.String())
	}
}

func TestPublishProductReturnsPublishedProduct(t *testing.T) {
	service := &fakeProductService{}
	mux := http.NewServeMux()
	registerProductRoutes(mux, service)
	r := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/products/123e4567-e89b-12d3-a456-426614174000/publish", nil)
	mux.ServeHTTP(r, req)
	if r.Code != http.StatusOK || !service.published || !strings.Contains(r.Body.String(), `"status":"published"`) {
		t.Fatalf("status=%d, published=%v, body=%s", r.Code, service.published, r.Body.String())
	}
}

func TestPublishProductReturnsConflictWithMissingOptions(t *testing.T) {
	service := &fakeProductService{publishErr: &catalog.PublicationBlockedError{Issues: []catalog.PublicationIssue{{VariantSKU: "SKU-V01", OptionName: "Материал"}}}}
	mux := http.NewServeMux()
	registerProductRoutes(mux, service)
	r := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/products/123e4567-e89b-12d3-a456-426614174000/publish", nil)
	mux.ServeHTTP(r, req)
	if r.Code != http.StatusConflict || !strings.Contains(r.Body.String(), `"code":"publication_blocked"`) || !strings.Contains(r.Body.String(), `"option_name":"Материал"`) {
		t.Fatalf("status=%d, body=%s", r.Code, r.Body.String())
	}
}

func TestPublicationBlockedErrorMatchesSentinel(t *testing.T) {
	err := &catalog.PublicationBlockedError{}
	if !errors.Is(err, catalog.ErrPublicationBlocked) {
		t.Fatal("PublicationBlockedError must match ErrPublicationBlocked")
	}
}
