package materials

import (
	"encoding/json"
	"errors"
	"time"
)

var (
	ErrNotFound = errors.New("material, coating, or variant not found")
	ErrInvalid  = errors.New("invalid materials data")
	ErrConflict = errors.New("materials data conflicts with existing data")
)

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

type Material struct {
	ID                 string    `json:"id"`
	Name               string    `json:"name"`
	ThicknessMM        *string   `json:"thickness_mm"`
	WidthMM            *string   `json:"width_mm"`
	HeightMM           *string   `json:"height_mm"`
	Unit               string    `json:"unit"`
	CurrentPriceTierID *string   `json:"current_price_tier_id"`
	IsActive           bool      `json:"is_active"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

type CreateMaterialInput struct {
	Name        string  `json:"name"`
	ThicknessMM *string `json:"thickness_mm"`
	WidthMM     *string `json:"width_mm"`
	HeightMM    *string `json:"height_mm"`
	Unit        string  `json:"unit"`
}

type UpdateMaterialInput struct {
	Name        *string        `json:"name"`
	ThicknessMM NullableString `json:"thickness_mm"`
	WidthMM     NullableString `json:"width_mm"`
	HeightMM    NullableString `json:"height_mm"`
	Unit        *string        `json:"unit"`
	IsActive    *bool          `json:"is_active"`
}

type PriceTier struct {
	ID          string    `json:"id"`
	MaterialID  string    `json:"material_id"`
	MinQuantity string    `json:"min_quantity"`
	MaxQuantity *string   `json:"max_quantity"`
	UnitPrice   string    `json:"unit_price"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type PriceTierInput struct {
	MinQuantity string  `json:"min_quantity"`
	MaxQuantity *string `json:"max_quantity"`
	UnitPrice   string  `json:"unit_price"`
}

type UpdatePriceTierInput struct {
	MinQuantity *string        `json:"min_quantity"`
	MaxQuantity NullableString `json:"max_quantity"`
	UnitPrice   *string        `json:"unit_price"`
}

type MaterialPriceHistory struct {
	ID          string    `json:"id"`
	MaterialID  string    `json:"material_id"`
	PriceTierID string    `json:"price_tier_id"`
	MinQuantity string    `json:"min_quantity"`
	MaxQuantity *string   `json:"max_quantity"`
	UnitPrice   string    `json:"unit_price"`
	ChangedAt   time.Time `json:"changed_at"`
}

type Coating struct {
	ID                 string         `json:"id"`
	Name               string         `json:"name"`
	DefaultCostPerItem string         `json:"default_cost_per_item"`
	IsActive           bool           `json:"is_active"`
	CreatedAt          time.Time      `json:"created_at"`
	UpdatedAt          time.Time      `json:"updated_at"`
	Colors             []CoatingColor `json:"colors,omitempty"`
}

type CreateCoatingInput struct {
	Name               string `json:"name"`
	DefaultCostPerItem string `json:"default_cost_per_item"`
}

type UpdateCoatingInput struct {
	Name               *string `json:"name"`
	DefaultCostPerItem *string `json:"default_cost_per_item"`
	IsActive           *bool   `json:"is_active"`
}

type CoatingColor struct {
	ID        string    `json:"id"`
	CoatingID string    `json:"coating_id"`
	Name      string    `json:"name"`
	HexColor  *string   `json:"hex_color"`
	IsActive  bool      `json:"is_active"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type CreateColorInput struct {
	Name     string  `json:"name"`
	HexColor *string `json:"hex_color"`
}

type UpdateColorInput struct {
	Name     *string        `json:"name"`
	HexColor NullableString `json:"hex_color"`
	IsActive *bool          `json:"is_active"`
}

type CoatingPriceHistory struct {
	ID                 string    `json:"id"`
	CoatingID          string    `json:"coating_id"`
	DefaultCostPerItem string    `json:"default_cost_per_item"`
	ChangedAt          time.Time `json:"changed_at"`
}

type ListFilter struct {
	Search string
	Active *bool
	Limit  int
	Offset int
}

type ListResult[T any] struct {
	Items      []T   `json:"items"`
	Page       int   `json:"page"`
	PerPage    int   `json:"per_page"`
	TotalItems int64 `json:"total_items"`
	TotalPages int64 `json:"total_pages"`
}

type VariantMaterial struct {
	MaterialID   string `json:"material_id"`
	MaterialName string `json:"material_name,omitempty"`
	Unit         string `json:"unit,omitempty"`
	Consumption  string `json:"consumption"`
}

type VariantCoating struct {
	CoatingID   string  `json:"coating_id"`
	CoatingName string  `json:"coating_name,omitempty"`
	ColorID     *string `json:"color_id"`
	ColorName   *string `json:"color_name,omitempty"`
	CostPerItem string  `json:"cost_per_item"`
}

type VariantRecipe struct {
	VariantID string            `json:"variant_id"`
	Materials []VariantMaterial `json:"materials"`
	Coatings  []VariantCoating  `json:"coatings"`
}

type ReplaceVariantRecipeInput struct {
	Materials []VariantMaterialInput `json:"materials"`
	Coatings  []VariantCoatingInput  `json:"coatings"`
}

type VariantMaterialInput struct {
	MaterialID  string `json:"material_id"`
	Consumption string `json:"consumption"`
}

type VariantCoatingInput struct {
	CoatingID   string  `json:"coating_id"`
	ColorID     *string `json:"color_id"`
	CostPerItem string  `json:"cost_per_item"`
}
