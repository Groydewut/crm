package categories

import (
	"context"
	"errors"
	"testing"
)

type memoryStore struct {
	listItems []Category
	listTotal int64
	created   CreateInput
	updated   UpdateInput
	deleted   string
}

func (m *memoryStore) List(_ context.Context, f ListFilter) ([]Category, int64, error) {
	if f.Limit == 0 {
		return nil, 0, errors.New("limit was not defaulted")
	}
	return m.listItems, m.listTotal, nil
}
func (m *memoryStore) Get(_ context.Context, id string) (Category, error) {
	if id == "missing" {
		return Category{}, ErrNotFound
	}
	return Category{ID: id}, nil
}
func (m *memoryStore) Create(_ context.Context, in CreateInput) (Category, error) {
	m.created = in
	return Category{Name: in.Name, Slug: in.Slug}, nil
}
func (m *memoryStore) Update(_ context.Context, id string, in UpdateInput) (Category, error) {
	m.updated = in
	return Category{ID: id}, nil
}
func (m *memoryStore) Delete(_ context.Context, id string) error { m.deleted = id; return nil }

func TestListAppliesDefaultsAndPagination(t *testing.T) {
	store := &memoryStore{listItems: []Category{{ID: "1"}}, listTotal: 41}
	result, err := NewService(store).List(context.Background(), ListFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Page != 1 || result.PerPage != 20 || result.TotalPages != 3 || result.TotalItems != 41 {
		t.Fatalf("unexpected pagination: %+v", result)
	}
}
func TestListRejectsUnsupportedSort(t *testing.T) {
	_, err := NewService(&memoryStore{}).List(context.Background(), ListFilter{Limit: 20, Sort: "name; DROP TABLE categories"})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("error = %v, want ErrInvalid", err)
	}
}
func TestCreateValidatesRequiredFields(t *testing.T) {
	store := &memoryStore{}
	_, err := NewService(store).Create(context.Background(), CreateInput{Name: " ", Slug: "valid"})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("error = %v, want ErrInvalid", err)
	}
	if store.created.Name != "" {
		t.Fatal("invalid category reached repository")
	}
}
func TestCreatePassesValidInput(t *testing.T) {
	store := &memoryStore{}
	active := false
	_, err := NewService(store).Create(context.Background(), CreateInput{Name: " Столы ", Slug: "tables", IsActive: &active})
	if err != nil {
		t.Fatal(err)
	}
	if store.created.Name != "Столы" {
		t.Fatalf("created name=%q, want trimmed value", store.created.Name)
	}
}
func TestGetRejectsEmptyID(t *testing.T) {
	_, err := NewService(&memoryStore{}).Get(context.Background(), " ")
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("error = %v, want ErrInvalid", err)
	}
}
func TestUpdateCanExplicitlyClearParent(t *testing.T) {
	store := &memoryStore{}
	_, err := NewService(store).Update(context.Background(), "123e4567-e89b-12d3-a456-426614174000", UpdateInput{ParentID: NullableString{Set: true, Value: nil}})
	if err != nil {
		t.Fatal(err)
	}
	if !store.updated.ParentID.Set || store.updated.ParentID.Value != nil {
		t.Fatal("explicit null parent_id was not preserved")
	}
}
func TestListRejectsInvalidPageSize(t *testing.T) {
	_, err := NewService(&memoryStore{}).List(context.Background(), ListFilter{Limit: 101})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("error = %v, want ErrInvalid", err)
	}
}
