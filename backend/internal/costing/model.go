package costing

import (
	"errors"
	"time"
)

var (
	ErrNotFound = errors.New("product or variant not found")
	ErrInvalid  = errors.New("invalid costing request")
)

const (
	StatusComplete   = "complete"
	StatusIncomplete = "incomplete"
)

type MaterialLine struct {
	MaterialID   string  `json:"material_id"`
	Name         string  `json:"name"`
	Unit         string  `json:"unit"`
	Consumption  string  `json:"consumption"`
	UnitPrice    *string `json:"unit_price"`
	LineTotal    *string `json:"line_total"`
	IsActive     bool    `json:"is_active"`
	MissingPrice bool    `json:"missing_price"`
}

type CoatingLine struct {
	CoatingID     string  `json:"coating_id"`
	Name          string  `json:"name"`
	ColorID       *string `json:"color_id"`
	ColorName     *string `json:"color_name"`
	ColorIsActive *bool   `json:"color_is_active"`
	CostPerItem   string  `json:"cost_per_item"`
	IsActive      bool    `json:"is_active"`
}

type CostingIssue struct {
	EntityType string `json:"entity_type"`
	EntityID   string `json:"entity_id"`
	Name       string `json:"name"`
	Reason     string `json:"reason"`
}

type CostBreakdown struct {
	VariantID       string         `json:"variant_id"`
	ProductID       string         `json:"product_id"`
	ProductName     string         `json:"product_name"`
	ProductSKU      string         `json:"product_sku"`
	VariantSKU      string         `json:"variant_sku"`
	VariantIsActive bool           `json:"variant_is_active"`
	CalculatedAt    time.Time      `json:"calculated_at"`
	Status          string         `json:"status"`
	MaterialsCost   string         `json:"materials_cost"`
	CoatingsCost    string         `json:"coatings_cost"`
	PartialTotal    string         `json:"partial_total"`
	Materials       []MaterialLine `json:"materials"`
	Coatings        []CoatingLine  `json:"coatings"`
	Issues          []CostingIssue `json:"issues"`
}

type ProductCosting struct {
	ProductID string          `json:"product_id"`
	Items     []CostBreakdown `json:"items"`
}
