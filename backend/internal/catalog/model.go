package catalog

import (
	"encoding/json"
	"errors"
	"time"
)

var (
	ErrNotFound         = errors.New("product not found")
	ErrInvalid          = errors.New("invalid product")
	ErrConflict         = errors.New("product conflicts with existing data")
	ErrCategoryNotFound = errors.New("one or more categories not found")
	ErrCategoryNotLeaf  = errors.New("products can only be assigned to leaf categories")
	ErrVariantNotFound  = errors.New("product variant not found")
)

type Product struct {
	ID          string            `json:"id"`
	SKU         string            `json:"sku"`
	Name        string            `json:"name"`
	Slug        string            `json:"slug"`
	Description *string           `json:"description"`
	ProductType string            `json:"product_type"`
	Status      string            `json:"status"`
	BasePrice   *string           `json:"base_price"`
	CreatedAt   time.Time         `json:"created_at"`
	UpdatedAt   time.Time         `json:"updated_at"`
	Categories  []ProductCategory `json:"categories,omitempty"`
	Variants    []Variant         `json:"variants,omitempty"`
}

type ProductCategory struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Slug      string `json:"slug"`
	IsPrimary bool   `json:"is_primary"`
}

type Variant struct {
	ID              string     `json:"id"`
	SKU             string     `json:"sku"`
	SKUNumber       int        `json:"sku_number"`
	Name            string     `json:"name"`
	NameOverride    *string    `json:"name_override"`
	PriceAdjustment string     `json:"price_adjustment"`
	IsDefault       bool       `json:"is_default"`
	IsActive        bool       `json:"is_active"`
	ArchivedAt      *time.Time `json:"archived_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

type CreateInput struct {
	SKU               string   `json:"sku"`
	Name              string   `json:"name"`
	Slug              string   `json:"slug"`
	Description       *string  `json:"description"`
	ProductType       string   `json:"product_type"`
	BasePrice         *string  `json:"base_price"`
	CategoryIDs       []string `json:"category_ids"`
	PrimaryCategoryID *string  `json:"primary_category_id"`
}

type UpdateInput struct {
	SKU         *string        `json:"sku"`
	Name        *string        `json:"name"`
	Slug        *string        `json:"slug"`
	Description NullableString `json:"description"`
	BasePrice   NullableString `json:"base_price"`
}

type NullableString struct {
	Set   bool
	Value *string
}

func (n *NullableString) UnmarshalJSON(data []byte) error {
	n.Set = true
	if string(data) == "null" {
		n.Value = nil
		return nil
	}
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	n.Value = &value
	return nil
}

type ListFilter struct {
	Search      string
	Status      string
	ProductType string
	Limit       int
	Offset      int
	Sort        string
	Order       string
}

type ListResult struct {
	Items      []Product `json:"items"`
	Page       int       `json:"page"`
	PerPage    int       `json:"per_page"`
	TotalItems int64     `json:"total_items"`
	TotalPages int64     `json:"total_pages"`
}

// CreateVariantInput describes a new product variant. SKU is generated from the product SKU.
type CreateVariantInput struct {
	NameOverride    string `json:"name_override"`
	PriceAdjustment string `json:"price_adjustment"`
}

// UpdateVariantInput contains only fields that may be changed after creation.
type UpdateVariantInput struct {
	SKU             *string `json:"sku"`
	NameOverride    *string `json:"name_override"`
	PriceAdjustment *string `json:"price_adjustment"`
	IsDefault       *bool   `json:"is_default"`
}
