package materials

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
var decimalPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]+)?$`)
var units = map[string]bool{"sheet": true, "m2": true, "meter": true, "piece": true, "gram": true}

type Store interface {
	ListMaterials(context.Context, ListFilter) ([]Material, int64, error)
	GetMaterial(context.Context, string) (Material, error)
	CreateMaterial(context.Context, CreateMaterialInput) (Material, error)
	UpdateMaterial(context.Context, string, UpdateMaterialInput) (Material, error)
	ListPriceTiers(context.Context, string) ([]PriceTier, error)
	CreatePriceTier(context.Context, string, PriceTierInput) (PriceTier, error)
	UpdatePriceTier(context.Context, string, string, UpdatePriceTierInput) (PriceTier, error)
	DeletePriceTier(context.Context, string, string) error
	SetCurrentPriceTier(context.Context, string, *string) (Material, error)
	ListMaterialPriceHistory(context.Context, string, int) ([]MaterialPriceHistory, error)
	ListCoatings(context.Context, ListFilter) ([]Coating, int64, error)
	GetCoating(context.Context, string) (Coating, error)
	CreateCoating(context.Context, CreateCoatingInput) (Coating, error)
	UpdateCoating(context.Context, string, UpdateCoatingInput) (Coating, error)
	CreateColor(context.Context, string, CreateColorInput) (CoatingColor, error)
	UpdateColor(context.Context, string, string, UpdateColorInput) (CoatingColor, error)
	ListCoatingPriceHistory(context.Context, string, int) ([]CoatingPriceHistory, error)
	GetVariantRecipe(context.Context, string) (VariantRecipe, error)
	ReplaceVariantRecipe(context.Context, string, ReplaceVariantRecipeInput) (VariantRecipe, error)
}

type Service struct{ store Store }

func NewService(store Store) *Service { return &Service{store: store} }

func (s *Service) ListMaterials(ctx context.Context, f ListFilter) (ListResult[Material], error) {
	f = normalizeFilter(f)
	if err := validateFilter(f); err != nil {
		return ListResult[Material]{}, err
	}
	items, total, err := s.store.ListMaterials(ctx, f)
	if err != nil {
		return ListResult[Material]{}, err
	}
	return pageResult(items, total, f), nil
}
func (s *Service) GetMaterial(ctx context.Context, id string) (Material, error) {
	if !validID(id) {
		return Material{}, invalid("id must be a UUID")
	}
	return s.store.GetMaterial(ctx, id)
}
func (s *Service) CreateMaterial(ctx context.Context, in CreateMaterialInput) (Material, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Unit = strings.TrimSpace(in.Unit)
	if !validName(in.Name, 150) {
		return Material{}, invalid("name must contain 1 to 150 characters")
	}
	if !units[in.Unit] {
		return Material{}, invalid("unit must be one of sheet, m2, meter, piece, gram")
	}
	if in.ThicknessMM != nil && !validNumericDecimal(*in.ThicknessMM, 8, 3, false) {
		return Material{}, invalid("thickness_mm must be positive and fit NUMERIC(8,3)")
	}
	for name, value := range map[string]*string{"width_mm": in.WidthMM, "height_mm": in.HeightMM} {
		if value != nil && !validNumericDecimal(*value, 10, 2, false) {
			return Material{}, invalid(name + " must be positive and fit NUMERIC(10,2)")
		}
	}
	return s.store.CreateMaterial(ctx, in)
}
func (s *Service) UpdateMaterial(ctx context.Context, id string, in UpdateMaterialInput) (Material, error) {
	if !validID(id) {
		return Material{}, invalid("id must be a UUID")
	}
	if in.Name == nil && !in.ThicknessMM.Set && !in.WidthMM.Set && !in.HeightMM.Set && in.Unit == nil && in.IsActive == nil {
		return Material{}, invalid("at least one field must be provided")
	}
	if in.Name != nil {
		*in.Name = strings.TrimSpace(*in.Name)
		if !validName(*in.Name, 150) {
			return Material{}, invalid("name must contain 1 to 150 characters")
		}
	}
	if in.Unit != nil {
		*in.Unit = strings.TrimSpace(*in.Unit)
		if !units[*in.Unit] {
			return Material{}, invalid("unsupported material unit")
		}
	}
	if in.ThicknessMM.Set && in.ThicknessMM.Value != nil && !validNumericDecimal(*in.ThicknessMM.Value, 8, 3, false) {
		return Material{}, invalid("thickness_mm must be positive and fit NUMERIC(8,3)")
	}
	for name, n := range map[string]NullableString{"width_mm": in.WidthMM, "height_mm": in.HeightMM} {
		if n.Set && n.Value != nil && !validNumericDecimal(*n.Value, 10, 2, false) {
			return Material{}, invalid(name + " must be positive and fit NUMERIC(10,2)")
		}
	}
	return s.store.UpdateMaterial(ctx, id, in)
}
func (s *Service) ListPriceTiers(ctx context.Context, id string) ([]PriceTier, error) {
	if !validID(id) {
		return nil, invalid("material_id must be a UUID")
	}
	return s.store.ListPriceTiers(ctx, id)
}
func (s *Service) CreatePriceTier(ctx context.Context, id string, in PriceTierInput) (PriceTier, error) {
	if !validID(id) {
		return PriceTier{}, invalid("material_id must be a UUID")
	}
	if err := validateTier(in); err != nil {
		return PriceTier{}, err
	}
	return s.store.CreatePriceTier(ctx, id, in)
}
func (s *Service) UpdatePriceTier(ctx context.Context, id, tierID string, in UpdatePriceTierInput) (PriceTier, error) {
	if !validID(id) || !validID(tierID) {
		return PriceTier{}, invalid("material and price tier IDs must be UUIDs")
	}
	if in.MinQuantity == nil && !in.MaxQuantity.Set && in.UnitPrice == nil {
		return PriceTier{}, invalid("at least one field must be provided")
	}
	if in.MinQuantity != nil && !validNumericDecimal(*in.MinQuantity, 14, 4, false) {
		return PriceTier{}, invalid("min_quantity must be positive")
	}
	if in.MaxQuantity.Set && in.MaxQuantity.Value != nil && !validNumericDecimal(*in.MaxQuantity.Value, 14, 4, false) {
		return PriceTier{}, invalid("max_quantity must be positive")
	}
	if in.UnitPrice != nil && !validNumericDecimal(*in.UnitPrice, 12, 2, true) {
		return PriceTier{}, invalid("unit_price must be a non-negative decimal number")
	}
	return s.store.UpdatePriceTier(ctx, id, tierID, in)
}
func (s *Service) DeletePriceTier(ctx context.Context, id, tierID string) error {
	if !validID(id) || !validID(tierID) {
		return invalid("material and price tier IDs must be UUIDs")
	}
	return s.store.DeletePriceTier(ctx, id, tierID)
}
func (s *Service) SetCurrentPriceTier(ctx context.Context, id string, tierID *string) (Material, error) {
	if !validID(id) {
		return Material{}, invalid("material_id must be a UUID")
	}
	if tierID != nil && !validID(*tierID) {
		return Material{}, invalid("price_tier_id must be a UUID")
	}
	return s.store.SetCurrentPriceTier(ctx, id, tierID)
}
func (s *Service) MaterialPriceHistory(ctx context.Context, id string, limit int) ([]MaterialPriceHistory, error) {
	if !validID(id) {
		return nil, invalid("material_id must be a UUID")
	}
	if limit == 0 {
		limit = 50
	}
	if limit < 1 || limit > 200 {
		return nil, invalid("limit must be between 1 and 200")
	}
	return s.store.ListMaterialPriceHistory(ctx, id, limit)
}

func (s *Service) ListCoatings(ctx context.Context, f ListFilter) (ListResult[Coating], error) {
	f = normalizeFilter(f)
	if err := validateFilter(f); err != nil {
		return ListResult[Coating]{}, err
	}
	items, total, err := s.store.ListCoatings(ctx, f)
	if err != nil {
		return ListResult[Coating]{}, err
	}
	return pageResult(items, total, f), nil
}
func (s *Service) GetCoating(ctx context.Context, id string) (Coating, error) {
	if !validID(id) {
		return Coating{}, invalid("id must be a UUID")
	}
	return s.store.GetCoating(ctx, id)
}
func (s *Service) CreateCoating(ctx context.Context, in CreateCoatingInput) (Coating, error) {
	in.Name = strings.TrimSpace(in.Name)
	if !validName(in.Name, 150) {
		return Coating{}, invalid("name must contain 1 to 150 characters")
	}
	if !validNumericDecimal(in.DefaultCostPerItem, 12, 2, true) {
		return Coating{}, invalid("default_cost_per_item must be a non-negative decimal number")
	}
	return s.store.CreateCoating(ctx, in)
}
func (s *Service) UpdateCoating(ctx context.Context, id string, in UpdateCoatingInput) (Coating, error) {
	if !validID(id) {
		return Coating{}, invalid("id must be a UUID")
	}
	if in.Name == nil && in.DefaultCostPerItem == nil && in.IsActive == nil {
		return Coating{}, invalid("at least one field must be provided")
	}
	if in.Name != nil {
		*in.Name = strings.TrimSpace(*in.Name)
		if !validName(*in.Name, 150) {
			return Coating{}, invalid("name must contain 1 to 150 characters")
		}
	}
	if in.DefaultCostPerItem != nil && !validNumericDecimal(*in.DefaultCostPerItem, 12, 2, true) {
		return Coating{}, invalid("default_cost_per_item must be a non-negative decimal number")
	}
	return s.store.UpdateCoating(ctx, id, in)
}
func (s *Service) CreateColor(ctx context.Context, id string, in CreateColorInput) (CoatingColor, error) {
	if !validID(id) {
		return CoatingColor{}, invalid("coating_id must be a UUID")
	}
	in.Name = strings.TrimSpace(in.Name)
	if !validName(in.Name, 100) {
		return CoatingColor{}, invalid("color name must contain 1 to 100 characters")
	}
	if err := validateHex(in.HexColor); err != nil {
		return CoatingColor{}, err
	}
	return s.store.CreateColor(ctx, id, in)
}
func (s *Service) UpdateColor(ctx context.Context, id, colorID string, in UpdateColorInput) (CoatingColor, error) {
	if !validID(id) || !validID(colorID) {
		return CoatingColor{}, invalid("coating and color IDs must be UUIDs")
	}
	if in.Name == nil && !in.HexColor.Set && in.IsActive == nil {
		return CoatingColor{}, invalid("at least one field must be provided")
	}
	if in.Name != nil {
		*in.Name = strings.TrimSpace(*in.Name)
		if !validName(*in.Name, 100) {
			return CoatingColor{}, invalid("color name must contain 1 to 100 characters")
		}
	}
	if in.HexColor.Set {
		if err := validateHex(in.HexColor.Value); err != nil {
			return CoatingColor{}, err
		}
	}
	return s.store.UpdateColor(ctx, id, colorID, in)
}
func (s *Service) CoatingPriceHistory(ctx context.Context, id string, limit int) ([]CoatingPriceHistory, error) {
	if !validID(id) {
		return nil, invalid("coating_id must be a UUID")
	}
	if limit == 0 {
		limit = 50
	}
	if limit < 1 || limit > 200 {
		return nil, invalid("limit must be between 1 and 200")
	}
	return s.store.ListCoatingPriceHistory(ctx, id, limit)
}
func (s *Service) GetVariantRecipe(ctx context.Context, id string) (VariantRecipe, error) {
	if !validID(id) {
		return VariantRecipe{}, invalid("variant_id must be a UUID")
	}
	return s.store.GetVariantRecipe(ctx, id)
}
func (s *Service) ReplaceVariantRecipe(ctx context.Context, id string, in ReplaceVariantRecipeInput) (VariantRecipe, error) {
	if !validID(id) {
		return VariantRecipe{}, invalid("variant_id must be a UUID")
	}
	seenM := map[string]bool{}
	for _, v := range in.Materials {
		if !validID(v.MaterialID) || !validNumericDecimal(v.Consumption, 14, 4, false) {
			return VariantRecipe{}, invalid("each material requires a UUID and positive consumption")
		}
		if seenM[v.MaterialID] {
			return VariantRecipe{}, invalid("duplicate material in recipe")
		}
		seenM[v.MaterialID] = true
	}
	seenC := map[string]bool{}
	for _, v := range in.Coatings {
		if !validID(v.CoatingID) || !validNumericDecimal(v.CostPerItem, 12, 2, true) || (v.ColorID != nil && !validID(*v.ColorID)) {
			return VariantRecipe{}, invalid("each coating requires valid IDs and a non-negative cost")
		}
		key := v.CoatingID + ":"
		if v.ColorID != nil {
			key += *v.ColorID
		}
		if seenC[key] {
			return VariantRecipe{}, invalid("duplicate coating and color in recipe")
		}
		seenC[key] = true
	}
	return s.store.ReplaceVariantRecipe(ctx, id, in)
}

func normalizeFilter(f ListFilter) ListFilter {
	if f.Limit == 0 {
		f.Limit = 20
	}
	return f
}
func validateFilter(f ListFilter) error {
	if f.Limit < 1 || f.Limit > 100 {
		return invalid("per_page must be between 1 and 100")
	}
	if f.Offset < 0 {
		return invalid("page must be positive")
	}
	if utf8.RuneCountInString(f.Search) > 200 {
		return invalid("search is too long")
	}
	return nil
}
func pageResult[T any](items []T, total int64, f ListFilter) ListResult[T] {
	pages := int64(0)
	if total > 0 {
		pages = (total + int64(f.Limit) - 1) / int64(f.Limit)
	}
	return ListResult[T]{Items: items, Page: f.Offset/f.Limit + 1, PerPage: f.Limit, TotalItems: total, TotalPages: pages}
}
func validID(v string) bool              { return uuidPattern.MatchString(v) }
func validName(v string, max int) bool   { return v != "" && utf8.RuneCountInString(v) <= max }
func validDecimal(v string) bool         { return decimalPattern.MatchString(v) }
func validPositiveDecimal(v string) bool { return validDecimal(v) && strings.Trim(v, "0.") != "" }

// validNumericDecimal prevents PostgreSQL NUMERIC(p,s) from silently rounding
// values whose scale exceeds the destination column.
func validNumericDecimal(value string, precision, scale int, allowZero bool) bool {
	if !validDecimal(value) {
		return false
	}
	parts := strings.SplitN(value, ".", 2)
	integerDigits := strings.TrimLeft(parts[0], "0")
	if integerDigits == "" {
		integerDigits = "0"
	}
	fractionDigits := ""
	if len(parts) == 2 {
		fractionDigits = parts[1]
	}
	if len(fractionDigits) > scale || len(integerDigits) > precision-scale {
		return false
	}
	if !allowZero && strings.Trim(value, "0.") == "" {
		return false
	}
	return true
}
func validateTier(v PriceTierInput) error {
	if !validNumericDecimal(v.MinQuantity, 14, 4, false) || !validNumericDecimal(v.UnitPrice, 12, 2, true) {
		return invalid("min_quantity must be positive and unit_price non-negative")
	}
	if v.MaxQuantity != nil {
		if !validNumericDecimal(*v.MaxQuantity, 14, 4, false) {
			return invalid("max_quantity must be positive")
		}
		if compareDecimal(*v.MaxQuantity, v.MinQuantity) <= 0 {
			return invalid("max_quantity must be greater than min_quantity")
		}
	}
	return nil
}
func compareDecimal(a, b string) int { // Decimal values are normalized through integer/fraction string comparison; sufficient for bounded numeric input.
	parts := func(v string) (string, string) {
		p := strings.SplitN(v, ".", 2)
		frac := ""
		if len(p) == 2 {
			frac = p[1]
		}
		return strings.TrimLeft(p[0], "0"), strings.TrimRight(frac, "0")
	}
	ai, af := parts(a)
	bi, bf := parts(b)
	if len(ai) < len(bi) {
		return -1
	}
	if len(ai) > len(bi) {
		return 1
	}
	if ai < bi {
		return -1
	}
	if ai > bi {
		return 1
	}
	n := len(af)
	if len(bf) > n {
		n = len(bf)
	}
	af += strings.Repeat("0", n-len(af))
	bf += strings.Repeat("0", n-len(bf))
	if af < bf {
		return -1
	}
	if af > bf {
		return 1
	}
	return 0
}
func validateHex(v *string) error {
	if v == nil {
		return nil
	}
	if len(*v) != 7 || (*v)[0] != '#' {
		return invalid("hex_color must use #RRGGBB format")
	}
	for _, c := range (*v)[1:] {
		if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
			return invalid("hex_color must use #RRGGBB format")
		}
	}
	return nil
}
func invalid(message string) error { return fmt.Errorf("%w: %s", ErrInvalid, message) }
