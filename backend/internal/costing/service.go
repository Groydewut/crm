package costing

import (
	"context"
	"regexp"
	"strings"
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type Store interface {
	GetVariantCost(context.Context, string) (CostBreakdown, error)
	GetProductCosts(context.Context, string) (ProductCosting, error)
}

type Service struct{ store Store }

func NewService(store Store) *Service { return &Service{store: store} }

func (s *Service) GetVariantCost(ctx context.Context, id string) (CostBreakdown, error) {
	if !validID(id) {
		return CostBreakdown{}, ErrInvalid
	}
	return s.store.GetVariantCost(ctx, strings.ToLower(id))
}

func (s *Service) GetProductCosts(ctx context.Context, id string) (ProductCosting, error) {
	if !validID(id) {
		return ProductCosting{}, ErrInvalid
	}
	return s.store.GetProductCosts(ctx, strings.ToLower(id))
}

func validID(id string) bool { return uuidPattern.MatchString(id) }
