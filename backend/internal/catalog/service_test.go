package catalog

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type memoryStore struct {
	created CreateInput
	updated UpdateInput
	items   []Product
	total   int64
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
