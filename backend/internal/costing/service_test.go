package costing

import (
	"context"
	"errors"
	"testing"
)

type fakeStore struct {
	variantID string
	productID string
}

func (f *fakeStore) GetVariantCost(_ context.Context, id string) (CostBreakdown, error) {
	f.variantID = id
	return CostBreakdown{VariantID: id, Status: StatusComplete}, nil
}
func (f *fakeStore) GetProductCosts(_ context.Context, id string) (ProductCosting, error) {
	f.productID = id
	return ProductCosting{ProductID: id, Items: []CostBreakdown{}}, nil
}

func TestGetVariantCostValidatesUUID(t *testing.T) {
	store := &fakeStore{}
	svc := NewService(store)
	if _, err := svc.GetVariantCost(context.Background(), "not-a-uuid"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected ErrInvalid, got %v", err)
	}
	if store.variantID != "" {
		t.Fatal("store must not be called for invalid UUID")
	}
}

func TestGetVariantCostNormalizesUUID(t *testing.T) {
	store := &fakeStore{}
	svc := NewService(store)
	id := "A1B2C3D4-E5F6-4789-ABCD-0123456789AB"
	if _, err := svc.GetVariantCost(context.Background(), id); err != nil {
		t.Fatalf("GetVariantCost returned error: %v", err)
	}
	if store.variantID != "a1b2c3d4-e5f6-4789-abcd-0123456789ab" {
		t.Fatalf("unexpected ID passed to store: %q", store.variantID)
	}
}

func TestGetProductCostsValidatesUUID(t *testing.T) {
	store := &fakeStore{}
	svc := NewService(store)
	if _, err := svc.GetProductCosts(context.Background(), "bad"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected ErrInvalid, got %v", err)
	}
}
