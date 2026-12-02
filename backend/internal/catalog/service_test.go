package catalog

import (
	"context"
	"errors"
	"strings"
	"testing"
)

var _ Store = (*memoryStore)(nil)

type memoryStore struct {
	created           CreateInput
	updated           UpdateInput
	items             []Product
	total             int64
	variantInput      CreateVariantInput
	variantUpdate     UpdateVariantInput
	optionInput       CreateOptionInput
	optionValueInput  CreateOptionValueInput
	archived          bool
	publicationIssues []PublicationIssue
	published         Product
}

func (m *memoryStore) List(_ context.Context, f ListFilter) ([]Product, int64, error) {
	return m.items, m.total, nil
}
func (m *memoryStore) Get(_ context.Context, id string) (Product, error) { return Product{ID: id}, nil }
func (m *memoryStore) Create(_ context.Context, in CreateInput) (Product, error) {
	m.created = in
	return Product{Name: in.Name, SKU: in.SKU}, nil
}
func (m *memoryStore) Update(_ context.Context, id string, in UpdateInput) (Product, error) {
	m.updated = in
	return Product{ID: id}, nil
}
func (m *memoryStore) ListVariants(context.Context, string) ([]Variant, error) { return nil, nil }
func (m *memoryStore) CreateVariant(_ context.Context, _ string, in CreateVariantInput) (Variant, error) {
	m.variantInput = in
	return Variant{}, nil
}
func (m *memoryStore) UpdateVariant(_ context.Context, _, _ string, in UpdateVariantInput) (Variant, error) {
	m.variantUpdate = in
	return Variant{}, nil
}
func (m *memoryStore) ArchiveVariant(context.Context, string, string) error {
	m.archived = true
	return nil
}
func (m *memoryStore) ListOptions(context.Context, string) ([]ProductOption, error) { return nil, nil }
func (m *memoryStore) GetOption(context.Context, string, string) (ProductOption, error) {
	return ProductOption{}, nil
}
func (m *memoryStore) CreateOption(_ context.Context, _ string, in CreateOptionInput) (ProductOption, error) {
	m.optionInput = in
	return ProductOption{Name: in.Name}, nil
}
func (m *memoryStore) UpdateOption(context.Context, string, string, UpdateOptionInput) (ProductOption, error) {
	return ProductOption{}, nil
}
func (m *memoryStore) ArchiveOption(context.Context, string, string) error { return nil }
func (m *memoryStore) ListOptionValues(context.Context, string, string) ([]ProductOptionValue, error) {
	return nil, nil
}
func (m *memoryStore) CreateOptionValue(_ context.Context, _, _ string, in CreateOptionValueInput) (ProductOptionValue, error) {
	m.optionValueInput = in
	return ProductOptionValue{Value: in.Value}, nil
}
func (m *memoryStore) UpdateOptionValue(context.Context, string, string, string, UpdateOptionValueInput) (ProductOptionValue, error) {
	return ProductOptionValue{}, nil
}
func (m *memoryStore) ArchiveOptionValue(context.Context, string, string, string) error { return nil }
func (m *memoryStore) ListVariantOptions(context.Context, string, string) ([]VariantOption, error) {
	return nil, nil
}
func (m *memoryStore) SetVariantOption(context.Context, string, string, SetVariantOptionInput) error {
	return nil
}
func (m *memoryStore) RemoveVariantOption(context.Context, string, string, string) error { return nil }
func (m *memoryStore) CheckPublication(context.Context, string) ([]PublicationIssue, error) {
	return m.publicationIssues, nil
}
func (m *memoryStore) Publish(_ context.Context, id string) (Product, error) {
	m.published = Product{ID: id, Status: "published"}
	return m.published, nil
}
func (m *memoryStore) Unpublish(_ context.Context, id string) (Product, error) {
	return Product{ID: id, Status: "draft"}, nil
}
func (m *memoryStore) ListHistory(context.Context, string, int) ([]ProductHistoryEntry, error) {
	return []ProductHistoryEntry{}, nil
}
func (m *memoryStore) ArchiveProduct(context.Context, string) error { return nil }
func (m *memoryStore) SetCategories(_ context.Context, id string, in SetCategoriesInput) (Product, error) {
	return Product{ID: id}, nil
}
func (m *memoryStore) ListImages(context.Context, string) ([]ProductImage, error) {
	return []ProductImage{}, nil
}
func (m *memoryStore) CreateImage(_ context.Context, productID string, in CreateImageInput) (ProductImage, error) {
	return ProductImage{ProductID: productID, ImageURL: in.ImageURL}, nil
}
func (m *memoryStore) UpdateImage(_ context.Context, productID, imageID string, in UpdateImageInput) (ProductImage, error) {
	return ProductImage{ProductID: productID, ID: imageID}, nil
}
func (m *memoryStore) DeleteImage(context.Context, string, string) error { return nil }

func TestCreateNormalizesAndPassesValidInput(t *testing.T) {
	store := &memoryStore{}
	_, err := NewService(store).Create(context.Background(), CreateInput{SKU: "TABLE-01", Name: " Стол ", Slug: " table ", ProductType: "ready"})
	if err != nil {
		t.Fatal(err)
	}
	if store.created.Name != "Стол" || store.created.Slug != "table" {
		t.Fatalf("input was not normalized: %+v", store.created)
	}
}
func TestCreateRequiresPrimaryCategoryWhenCategoriesAssigned(t *testing.T) {
	store := &memoryStore{}
	_, err := NewService(store).Create(context.Background(), CreateInput{SKU: "TABLE-01", Name: "Стол", Slug: "table", ProductType: "ready", CategoryIDs: []string{"123e4567-e89b-12d3-a456-426614174000"}})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("error=%v, want ErrInvalid", err)
	}
	if store.created.SKU != "" {
		t.Fatal("invalid product reached repository")
	}
}
func TestCreateRejectsProductSKUTooLongForVariantSuffix(t *testing.T) {
	store := &memoryStore{}
	_, err := NewService(store).Create(context.Background(), CreateInput{SKU: strings.Repeat("X", 77), Name: "Test", Slug: "test", ProductType: "ready"})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("error=%v, want ErrInvalid", err)
	}
}
func TestUpdateAllowsExplicitlyClearingDescription(t *testing.T) {
	store := &memoryStore{}
	id := "123e4567-e89b-12d3-a456-426614174000"
	_, err := NewService(store).Update(context.Background(), id, UpdateInput{Description: NullableString{Set: true, Value: nil}})
	if err != nil {
		t.Fatal(err)
	}
	if !store.updated.Description.Set || store.updated.Description.Value != nil {
		t.Fatal("explicit null was not preserved")
	}
}
func TestValidatePrice(t *testing.T) {
	valid := []string{"0", "12", "12.5", "9999999999.99"}
	for _, v := range valid {
		value := v
		if err := validatePrice(&value); err != nil {
			t.Errorf("validatePrice(%q): %v", v, err)
		}
	}
	invalid := []string{"-1", "1.234", "10000000000.00", "abc"}
	for _, v := range invalid {
		value := v
		if err := validatePrice(&value); !errors.Is(err, ErrInvalid) {
			t.Errorf("validatePrice(%q) error=%v, want ErrInvalid", v, err)
		}
	}
}
func TestListAppliesDefaults(t *testing.T) {
	store := &memoryStore{total: 42}
	result, err := NewService(store).List(context.Background(), ListFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Page != 1 || result.PerPage != 20 || result.TotalPages != 3 {
		t.Fatalf("unexpected pagination: %+v", result)
	}
}

func TestCreateVariantNormalizesNameAndDefaultAdjustment(t *testing.T) {
	store := &memoryStore{}
	_, err := NewService(store).CreateVariant(context.Background(), "123e4567-e89b-12d3-a456-426614174000", CreateVariantInput{NameOverride: "  Красный  "})
	if err != nil {
		t.Fatal(err)
	}
	if store.variantInput.NameOverride != "Красный" || store.variantInput.PriceAdjustment != "0" {
		t.Fatalf("unexpected normalized variant input: %+v", store.variantInput)
	}
}

func TestValidatePriceAdjustment(t *testing.T) {
	valid := []string{"0", "-10", "12.50", "9999999999.99"}
	for _, v := range valid {
		value := v
		if err := validatePriceAdjustment(&value); err != nil {
			t.Errorf("%q: %v", v, err)
		}
	}
	invalid := []string{"1.234", "10000000000", "--1", "abc"}
	for _, v := range invalid {
		value := v
		if err := validatePriceAdjustment(&value); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: error=%v", v, err)
		}
	}
}

func TestUpdateVariantCannotUnsetDefaultDirectly(t *testing.T) {
	store := &memoryStore{}
	no := false
	_, err := NewService(store).UpdateVariant(context.Background(), "123e4567-e89b-12d3-a456-426614174000", "123e4567-e89b-12d3-a456-426614174001", UpdateVariantInput{IsDefault: &no})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("error=%v, want ErrInvalid", err)
	}
}

func TestGeneratedVariantSKU(t *testing.T) {
	sku, err := generatedVariantSKU("TABLE", 2)
	if err != nil {
		t.Fatal(err)
	}
	if sku != "TABLE-V02" {
		t.Fatalf("sku=%q", sku)
	}
	if _, err := generatedVariantSKU(strings.Repeat("X", 76), 100); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected length validation error, got %v", err)
	}
}

func TestCreateOptionNormalizesName(t *testing.T) {
	store := &memoryStore{}
	_, err := NewService(store).CreateOption(context.Background(), "123e4567-e89b-12d3-a456-426614174000", CreateOptionInput{Name: "  Материал  ", SortOrder: 1})
	if err != nil {
		t.Fatal(err)
	}
	if store.optionInput.Name != "Материал" {
		t.Fatalf("name was not normalized: %q", store.optionInput.Name)
	}
}

func TestCreateOptionRejectsNegativeSortOrder(t *testing.T) {
	store := &memoryStore{}
	_, err := NewService(store).CreateOption(context.Background(), "123e4567-e89b-12d3-a456-426614174000", CreateOptionInput{Name: "Материал", SortOrder: -1})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("error=%v, want ErrInvalid", err)
	}
}

func TestCreateOptionValueRejectsEmptyValue(t *testing.T) {
	store := &memoryStore{}
	_, err := NewService(store).CreateOptionValue(context.Background(), "123e4567-e89b-12d3-a456-426614174000", "123e4567-e89b-12d3-a456-426614174001", CreateOptionValueInput{Value: "  "})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("error=%v, want ErrInvalid", err)
	}
}

func TestCreateOptionValueNormalizesValue(t *testing.T) {
	store := &memoryStore{}
	_, err := NewService(store).CreateOptionValue(context.Background(), "123e4567-e89b-12d3-a456-426614174000", "123e4567-e89b-12d3-a456-426614174001", CreateOptionValueInput{Value: "  Фанера 3 мм  "})
	if err != nil {
		t.Fatal(err)
	}
	if store.optionValueInput.Value != "Фанера 3 мм" {
		t.Fatalf("value was not normalized: %q", store.optionValueInput.Value)
	}
}

func TestSetVariantOptionRejectsInvalidIDs(t *testing.T) {
	store := &memoryStore{}
	err := NewService(store).SetVariantOption(context.Background(), "bad", "123e4567-e89b-12d3-a456-426614174000", SetVariantOptionInput{OptionID: "123e4567-e89b-12d3-a456-426614174000", ValueID: "123e4567-e89b-12d3-a456-426614174000"})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("error=%v, want ErrInvalid", err)
	}
}

func TestCreateVariantAllowsGeneratedNameWithoutOverride(t *testing.T) {
	store := &memoryStore{}
	_, err := NewService(store).CreateVariant(context.Background(), "123e4567-e89b-12d3-a456-426614174000", CreateVariantInput{})
	if err != nil {
		t.Fatalf("CreateVariant without name_override returned error: %v", err)
	}
	if store.variantInput.NameOverride != "" {
		t.Fatalf("name_override should remain empty, got %q", store.variantInput.NameOverride)
	}
}

func TestCheckPublicationRejectsInvalidProductID(t *testing.T) {
	store := &memoryStore{}
	_, err := NewService(store).CheckPublication(context.Background(), "invalid")
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("error=%v, want ErrInvalid", err)
	}
}

func TestPublishPassesValidProductIDToStore(t *testing.T) {
	store := &memoryStore{}
	id := "123e4567-e89b-12d3-a456-426614174000"
	product, err := NewService(store).Publish(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if product.ID != id || product.Status != "published" {
		t.Fatalf("unexpected product: %+v", product)
	}
}

func TestCreateImageRequiresAbsoluteHTTPURL(t *testing.T) {
	store := &memoryStore{}
	id := "123e4567-e89b-12d3-a456-426614174000"
	for _, value := range []string{"/image.jpg", "file:///tmp/image.jpg", "javascript:alert(1)"} {
		if _, err := NewService(store).CreateImage(context.Background(), id, CreateImageInput{ImageURL: value}); !errors.Is(err, ErrInvalid) {
			t.Errorf("URL %q: error=%v, want ErrInvalid", value, err)
		}
	}
}
func TestCreateImageAcceptsManagedLocalPath(t *testing.T) {
	store := &memoryStore{}
	id := "123e4567-e89b-12d3-a456-426614174000"
	_, err := NewService(store).CreateImage(context.Background(), id, CreateImageInput{ImageURL: "/media/products/0123456789abcdef0123456789abcdef.jpg"})
	if err != nil {
		t.Fatal(err)
	}
}
func TestCreateImageAcceptsHTTPSURL(t *testing.T) {
	store := &memoryStore{}
	id := "123e4567-e89b-12d3-a456-426614174000"
	got, err := NewService(store).CreateImage(context.Background(), id, CreateImageInput{ImageURL: " https://cdn.example.com/product.jpg ", AltText: ptrString(" Product ")})
	if err != nil {
		t.Fatal(err)
	}
	if got.ImageURL != "https://cdn.example.com/product.jpg" {
		t.Fatalf("image URL not normalized: %q", got.ImageURL)
	}
}
func TestSetCategoriesRequiresPrimaryCategory(t *testing.T) {
	store := &memoryStore{}
	id := "123e4567-e89b-12d3-a456-426614174000"
	cat := "123e4567-e89b-12d3-a456-426614174001"
	_, err := NewService(store).SetCategories(context.Background(), id, SetCategoriesInput{CategoryIDs: []string{cat}})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("error=%v, want ErrInvalid", err)
	}
}
func ptrString(v string) *string { return &v }

func TestListHistoryRejectsInvalidLimit(t *testing.T) {
	store := &memoryStore{}
	_, err := NewService(store).ListHistory(context.Background(), "123e4567-e89b-12d3-a456-426614174000", 201)
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("error=%v, want ErrInvalid", err)
	}
}
