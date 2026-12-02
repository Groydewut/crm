package catalog

import (
	"context"
	"fmt"
	"math/big"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var catalogUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
var pricePattern = regexp.MustCompile(`^[0-9]{1,10}(\.[0-9]{1,2})?$`)
var adjustmentPattern = regexp.MustCompile(`^-?[0-9]{1,10}(\.[0-9]{1,2})?$`)
var localImageURLPattern = regexp.MustCompile(`^/media/products/[a-f0-9]{32}\.(jpg|png|webp)$`)

type Store interface {
	List(context.Context, ListFilter) ([]Product, int64, error)
	Get(context.Context, string) (Product, error)
	Create(context.Context, CreateInput) (Product, error)
	Update(context.Context, string, UpdateInput) (Product, error)
	ListVariants(context.Context, string) ([]Variant, error)
	CreateVariant(context.Context, string, CreateVariantInput) (Variant, error)
	UpdateVariant(context.Context, string, string, UpdateVariantInput) (Variant, error)
	ArchiveVariant(context.Context, string, string) error
	ListOptions(context.Context, string) ([]ProductOption, error)
	GetOption(context.Context, string, string) (ProductOption, error)
	CreateOption(context.Context, string, CreateOptionInput) (ProductOption, error)
	UpdateOption(context.Context, string, string, UpdateOptionInput) (ProductOption, error)
	ArchiveOption(context.Context, string, string) error
	ListOptionValues(context.Context, string, string) ([]ProductOptionValue, error)
	CreateOptionValue(context.Context, string, string, CreateOptionValueInput) (ProductOptionValue, error)
	UpdateOptionValue(context.Context, string, string, string, UpdateOptionValueInput) (ProductOptionValue, error)
	ArchiveOptionValue(context.Context, string, string, string) error
	ListVariantOptions(context.Context, string, string) ([]VariantOption, error)
	SetVariantOption(context.Context, string, string, SetVariantOptionInput) error
	RemoveVariantOption(context.Context, string, string, string) error
	CheckPublication(context.Context, string) ([]PublicationIssue, error)
	Publish(context.Context, string) (Product, error)
	Unpublish(context.Context, string) (Product, error)
	ListHistory(context.Context, string, int) ([]ProductHistoryEntry, error)
	ArchiveProduct(context.Context, string) error
	SetCategories(context.Context, string, SetCategoriesInput) (Product, error)
	ListImages(context.Context, string) ([]ProductImage, error)
	CreateImage(context.Context, string, CreateImageInput) (ProductImage, error)
	UpdateImage(context.Context, string, string, UpdateImageInput) (ProductImage, error)
	DeleteImage(context.Context, string, string) error
}

type Service struct{ store Store }

func NewService(store Store) *Service { return &Service{store: store} }

func (s *Service) CheckPublication(ctx context.Context, productID string) ([]PublicationIssue, error) {
	if !catalogUUIDPattern.MatchString(productID) {
		return nil, fmt.Errorf("%w: product id must be a UUID", ErrInvalid)
	}
	return s.store.CheckPublication(ctx, productID)
}

func (s *Service) Publish(ctx context.Context, productID string) (Product, error) {
	if !catalogUUIDPattern.MatchString(productID) {
		return Product{}, fmt.Errorf("%w: product id must be a UUID", ErrInvalid)
	}
	return s.store.Publish(ctx, productID)
}

func (s *Service) Unpublish(ctx context.Context, productID string) (Product, error) {
	if !catalogUUIDPattern.MatchString(productID) {
		return Product{}, fmt.Errorf("%w: product id must be a UUID", ErrInvalid)
	}
	return s.store.Unpublish(ctx, productID)
}

func (s *Service) ListHistory(ctx context.Context, productID string, limit int) ([]ProductHistoryEntry, error) {
	if !catalogUUIDPattern.MatchString(productID) {
		return nil, fmt.Errorf("%w: product id must be a UUID", ErrInvalid)
	}
	if limit < 1 || limit > 200 {
		return nil, fmt.Errorf("%w: history limit must be between 1 and 200", ErrInvalid)
	}
	return s.store.ListHistory(ctx, productID, limit)
}

func (s *Service) ArchiveProduct(ctx context.Context, productID string) error {
	if !catalogUUIDPattern.MatchString(productID) {
		return fmt.Errorf("%w: product id must be a UUID", ErrInvalid)
	}
	return s.store.ArchiveProduct(ctx, productID)
}

func (s *Service) SetCategories(ctx context.Context, productID string, in SetCategoriesInput) (Product, error) {
	if !catalogUUIDPattern.MatchString(productID) {
		return Product{}, fmt.Errorf("%w: product id must be a UUID", ErrInvalid)
	}
	seen := make(map[string]struct{}, len(in.CategoryIDs))
	for _, id := range in.CategoryIDs {
		if !catalogUUIDPattern.MatchString(id) {
			return Product{}, fmt.Errorf("%w: category_ids must contain UUIDs", ErrInvalid)
		}
		if _, ok := seen[id]; ok {
			return Product{}, fmt.Errorf("%w: duplicate category_id", ErrInvalid)
		}
		seen[id] = struct{}{}
	}
	if len(in.CategoryIDs) == 0 {
		if in.PrimaryCategoryID != nil {
			return Product{}, fmt.Errorf("%w: primary category requires at least one category", ErrInvalid)
		}
	} else {
		if in.PrimaryCategoryID == nil || !catalogUUIDPattern.MatchString(*in.PrimaryCategoryID) {
			return Product{}, fmt.Errorf("%w: primary_category_id is required and must be a UUID", ErrInvalid)
		}
		if _, ok := seen[*in.PrimaryCategoryID]; !ok {
			return Product{}, fmt.Errorf("%w: primary_category_id must be included in category_ids", ErrInvalid)
		}
	}
	return s.store.SetCategories(ctx, productID, in)
}

func (s *Service) ListImages(ctx context.Context, productID string) ([]ProductImage, error) {
	if !catalogUUIDPattern.MatchString(productID) {
		return nil, fmt.Errorf("%w: product id must be a UUID", ErrInvalid)
	}
	return s.store.ListImages(ctx, productID)
}

func (s *Service) CreateImage(ctx context.Context, productID string, in CreateImageInput) (ProductImage, error) {
	if !catalogUUIDPattern.MatchString(productID) {
		return ProductImage{}, fmt.Errorf("%w: product id must be a UUID", ErrInvalid)
	}
	if err := validateImageInput(in.ImageURL, in.AltText, in.SortOrder); err != nil {
		return ProductImage{}, err
	}
	in.ImageURL = strings.TrimSpace(in.ImageURL)
	return s.store.CreateImage(ctx, productID, in)
}

func (s *Service) UpdateImage(ctx context.Context, productID, imageID string, in UpdateImageInput) (ProductImage, error) {
	if !catalogUUIDPattern.MatchString(productID) || !catalogUUIDPattern.MatchString(imageID) {
		return ProductImage{}, fmt.Errorf("%w: product and image ids must be UUIDs", ErrInvalid)
	}
	if in.ImageURL != nil {
		v := strings.TrimSpace(*in.ImageURL)
		if err := validateImageInput(v, nil, 0); err != nil {
			return ProductImage{}, err
		}
		in.ImageURL = &v
	}
	if in.AltText.Set && in.AltText.Value != nil {
		v := strings.TrimSpace(*in.AltText.Value)
		if utf8.RuneCountInString(v) > 250 {
			return ProductImage{}, fmt.Errorf("%w: alt_text is too long", ErrInvalid)
		}
		in.AltText.Value = &v
	}
	if in.SortOrder != nil && *in.SortOrder < 0 {
		return ProductImage{}, fmt.Errorf("%w: sort_order cannot be negative", ErrInvalid)
	}
	if in.ImageURL == nil && !in.AltText.Set && in.SortOrder == nil && in.IsPrimary == nil {
		return ProductImage{}, fmt.Errorf("%w: at least one field must be provided", ErrInvalid)
	}
	return s.store.UpdateImage(ctx, productID, imageID, in)
}

func (s *Service) DeleteImage(ctx context.Context, productID, imageID string) error {
	if !catalogUUIDPattern.MatchString(productID) || !catalogUUIDPattern.MatchString(imageID) {
		return fmt.Errorf("%w: product and image ids must be UUIDs", ErrInvalid)
	}
	return s.store.DeleteImage(ctx, productID, imageID)
}

func validateImageInput(imageURL string, altText *string, sortOrder int) error {
	imageURL = strings.TrimSpace(imageURL)
	if !localImageURLPattern.MatchString(imageURL) {
		parsed, err := url.ParseRequestURI(imageURL)
		if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
			return fmt.Errorf("%w: image_url must be an absolute http/https URL or a managed local image path", ErrInvalid)
		}
	}
	if altText != nil && utf8.RuneCountInString(strings.TrimSpace(*altText)) > 250 {
		return fmt.Errorf("%w: alt_text is too long", ErrInvalid)
	}
	if sortOrder < 0 {
		return fmt.Errorf("%w: sort_order cannot be negative", ErrInvalid)
	}
	return nil
}

func (s *Service) List(ctx context.Context, f ListFilter) (ListResult, error) {
	if f.Limit == 0 {
		f.Limit = 20
	}
	if f.Limit < 1 || f.Limit > 100 {
		return ListResult{}, fmt.Errorf("%w: per_page must be between 1 and 100", ErrInvalid)
	}
	if f.Offset < 0 {
		return ListResult{}, fmt.Errorf("%w: page must be positive", ErrInvalid)
	}
	if utf8.RuneCountInString(f.Search) > 200 {
		return ListResult{}, fmt.Errorf("%w: search is too long", ErrInvalid)
	}
	if f.Status != "" && f.Status != "draft" && f.Status != "published" && f.Status != "archived" {
		return ListResult{}, fmt.Errorf("%w: unsupported status", ErrInvalid)
	}
	if f.ProductType != "" && f.ProductType != "configurable" && f.ProductType != "ready" {
		return ListResult{}, fmt.Errorf("%w: unsupported product_type", ErrInvalid)
	}
	if f.Sort != "" && f.Sort != "name" && f.Sort != "created_at" && f.Sort != "updated_at" {
		return ListResult{}, fmt.Errorf("%w: unsupported sort field", ErrInvalid)
	}
	if f.Order != "" && !strings.EqualFold(f.Order, "asc") && !strings.EqualFold(f.Order, "desc") {
		return ListResult{}, fmt.Errorf("%w: order must be asc or desc", ErrInvalid)
	}
	items, total, err := s.store.List(ctx, f)
	if err != nil {
		return ListResult{}, err
	}
	pages := int64(0)
	if total > 0 {
		pages = (total + int64(f.Limit) - 1) / int64(f.Limit)
	}
	return ListResult{Items: items, Page: f.Offset/f.Limit + 1, PerPage: f.Limit, TotalItems: total, TotalPages: pages}, nil
}

func (s *Service) Get(ctx context.Context, id string) (Product, error) {
	if !catalogUUIDPattern.MatchString(id) {
		return Product{}, fmt.Errorf("%w: id must be a UUID", ErrInvalid)
	}
	return s.store.Get(ctx, id)
}

func (s *Service) Create(ctx context.Context, in CreateInput) (Product, error) {
	in.SKU = strings.TrimSpace(in.SKU)
	in.Name = strings.TrimSpace(in.Name)
	in.Slug = strings.TrimSpace(in.Slug)
	if !validSKU(in.SKU) || utf8.RuneCountInString(in.SKU) > 76 {
		return Product{}, fmt.Errorf("%w: sku must contain 1 to 76 printable non-space characters", ErrInvalid)
	}
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 200 {
		return Product{}, fmt.Errorf("%w: name must contain 1 to 200 characters", ErrInvalid)
	}
	if in.Slug == "" || utf8.RuneCountInString(in.Slug) > 220 {
		return Product{}, fmt.Errorf("%w: slug must contain 1 to 220 characters", ErrInvalid)
	}
	if in.ProductType != "configurable" && in.ProductType != "ready" {
		return Product{}, fmt.Errorf("%w: product_type must be configurable or ready", ErrInvalid)
	}
	if in.Description != nil {
		v := strings.TrimSpace(*in.Description)
		if utf8.RuneCountInString(v) > 10000 {
			return Product{}, fmt.Errorf("%w: description is too long", ErrInvalid)
		}
		in.Description = &v
	}
	if err := validatePrice(in.BasePrice); err != nil {
		return Product{}, err
	}
	seen := make(map[string]struct{}, len(in.CategoryIDs))
	for _, id := range in.CategoryIDs {
		if !catalogUUIDPattern.MatchString(id) {
			return Product{}, fmt.Errorf("%w: category_ids must contain UUIDs", ErrInvalid)
		}
		if _, ok := seen[id]; ok {
			return Product{}, fmt.Errorf("%w: duplicate category_id", ErrInvalid)
		}
		seen[id] = struct{}{}
	}
	if in.PrimaryCategoryID != nil {
		if !catalogUUIDPattern.MatchString(*in.PrimaryCategoryID) {
			return Product{}, fmt.Errorf("%w: primary_category_id must be a UUID", ErrInvalid)
		}
		if _, ok := seen[*in.PrimaryCategoryID]; !ok {
			return Product{}, fmt.Errorf("%w: primary_category_id must be included in category_ids", ErrInvalid)
		}
	}
	if len(in.CategoryIDs) > 0 && in.PrimaryCategoryID == nil {
		return Product{}, fmt.Errorf("%w: primary_category_id is required when categories are assigned", ErrInvalid)
	}
	return s.store.Create(ctx, in)
}

func (s *Service) Update(ctx context.Context, id string, in UpdateInput) (Product, error) {
	if !catalogUUIDPattern.MatchString(id) {
		return Product{}, fmt.Errorf("%w: id must be a UUID", ErrInvalid)
	}
	if in.SKU != nil {
		v := strings.TrimSpace(*in.SKU)
		if !validSKU(v) || utf8.RuneCountInString(v) > 76 {
			return Product{}, fmt.Errorf("%w: sku must contain 1 to 76 printable non-space characters", ErrInvalid)
		}
		in.SKU = &v
	}
	if in.Name != nil {
		v := strings.TrimSpace(*in.Name)
		if v == "" || utf8.RuneCountInString(v) > 200 {
			return Product{}, fmt.Errorf("%w: name must contain 1 to 200 characters", ErrInvalid)
		}
		in.Name = &v
	}
	if in.Slug != nil {
		v := strings.TrimSpace(*in.Slug)
		if v == "" || utf8.RuneCountInString(v) > 220 {
			return Product{}, fmt.Errorf("%w: slug must contain 1 to 220 characters", ErrInvalid)
		}
		in.Slug = &v
	}
	if in.Description.Set && in.Description.Value != nil {
		v := strings.TrimSpace(*in.Description.Value)
		if utf8.RuneCountInString(v) > 10000 {
			return Product{}, fmt.Errorf("%w: description is too long", ErrInvalid)
		}
		in.Description.Value = &v
	}
	if in.BasePrice.Set {
		if err := validatePrice(in.BasePrice.Value); err != nil {
			return Product{}, err
		}
	}
	if in.SKU == nil && in.Name == nil && in.Slug == nil && !in.Description.Set && !in.BasePrice.Set {
		return Product{}, fmt.Errorf("%w: at least one field must be provided", ErrInvalid)
	}
	return s.store.Update(ctx, id, in)
}

func validSKU(value string) bool {
	if value == "" || strings.TrimSpace(value) != value {
		return false
	}
	for _, r := range value {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func validatePrice(value *string) error {
	if value == nil {
		return nil
	}
	v := strings.TrimSpace(*value)
	if !pricePattern.MatchString(v) {
		return fmt.Errorf("%w: price must be a non-negative decimal with up to two decimal places", ErrInvalid)
	}
	r := new(big.Rat)
	if _, ok := r.SetString(v); !ok || r.Sign() < 0 {
		return fmt.Errorf("%w: invalid price", ErrInvalid)
	}
	*value = v
	return nil
}

func (s *Service) ListVariants(ctx context.Context, productID string) ([]Variant, error) {
	if !catalogUUIDPattern.MatchString(productID) {
		return nil, fmt.Errorf("%w: product id must be a UUID", ErrInvalid)
	}
	return s.store.ListVariants(ctx, productID)
}

func (s *Service) CreateVariant(ctx context.Context, productID string, in CreateVariantInput) (Variant, error) {
	if !catalogUUIDPattern.MatchString(productID) {
		return Variant{}, fmt.Errorf("%w: product id must be a UUID", ErrInvalid)
	}
	in.NameOverride = strings.TrimSpace(in.NameOverride)
	if utf8.RuneCountInString(in.NameOverride) > 200 {
		return Variant{}, fmt.Errorf("%w: name_override must not exceed 200 characters", ErrInvalid)
	}
	if in.PriceAdjustment == "" {
		in.PriceAdjustment = "0"
	}
	if err := validatePriceAdjustment(&in.PriceAdjustment); err != nil {
		return Variant{}, err
	}
	return s.store.CreateVariant(ctx, productID, in)
}

func (s *Service) UpdateVariant(ctx context.Context, productID, variantID string, in UpdateVariantInput) (Variant, error) {
	if !catalogUUIDPattern.MatchString(productID) || !catalogUUIDPattern.MatchString(variantID) {
		return Variant{}, fmt.Errorf("%w: product and variant ids must be UUIDs", ErrInvalid)
	}
	if in.SKU != nil {
		v := strings.TrimSpace(*in.SKU)
		if !validSKU(v) || utf8.RuneCountInString(v) > 80 {
			return Variant{}, fmt.Errorf("%w: sku must contain 1 to 80 printable non-space characters", ErrInvalid)
		}
		in.SKU = &v
	}
	if in.NameOverride != nil {
		v := strings.TrimSpace(*in.NameOverride)
		if v == "" || utf8.RuneCountInString(v) > 200 {
			return Variant{}, fmt.Errorf("%w: name_override must contain 1 to 200 characters", ErrInvalid)
		}
		in.NameOverride = &v
	}
	if in.PriceAdjustment != nil {
		if err := validatePriceAdjustment(in.PriceAdjustment); err != nil {
			return Variant{}, err
		}
	}
	if in.IsDefault != nil && !*in.IsDefault {
		return Variant{}, fmt.Errorf("%w: is_default can only be set to true; select another default variant instead", ErrInvalid)
	}
	if in.SKU == nil && in.NameOverride == nil && in.PriceAdjustment == nil && in.IsDefault == nil {
		return Variant{}, fmt.Errorf("%w: at least one field must be provided", ErrInvalid)
	}
	return s.store.UpdateVariant(ctx, productID, variantID, in)
}

func (s *Service) ArchiveVariant(ctx context.Context, productID, variantID string) error {
	if !catalogUUIDPattern.MatchString(productID) || !catalogUUIDPattern.MatchString(variantID) {
		return fmt.Errorf("%w: product and variant ids must be UUIDs", ErrInvalid)
	}
	return s.store.ArchiveVariant(ctx, productID, variantID)
}

func validatePriceAdjustment(value *string) error {
	v := strings.TrimSpace(*value)
	if !adjustmentPattern.MatchString(v) {
		return fmt.Errorf("%w: price_adjustment must be a decimal with up to two fractional digits", ErrInvalid)
	}
	r := new(big.Rat)
	if _, ok := r.SetString(v); !ok {
		return fmt.Errorf("%w: invalid price_adjustment", ErrInvalid)
	}
	*value = v
	return nil
}

func generatedVariantSKU(productSKU string, number int) (string, error) {
	if number < 1 {
		return "", fmt.Errorf("%w: variant SKU number must be positive", ErrInvalid)
	}
	sku := fmt.Sprintf("%s-V%02d", productSKU, number)
	if utf8.RuneCountInString(sku) > 80 {
		return "", fmt.Errorf("%w: generated variant SKU exceeds 80 characters", ErrInvalid)
	}
	return sku, nil
}

func (s *Service) ListOptions(ctx context.Context, productID string) ([]ProductOption, error) {
	if !catalogUUIDPattern.MatchString(productID) {
		return nil, fmt.Errorf("%w: product id must be a UUID", ErrInvalid)
	}
	return s.store.ListOptions(ctx, productID)
}

func (s *Service) GetOption(ctx context.Context, productID, optionID string) (ProductOption, error) {
	if !catalogUUIDPattern.MatchString(productID) || !catalogUUIDPattern.MatchString(optionID) {
		return ProductOption{}, fmt.Errorf("%w: product and option ids must be UUIDs", ErrInvalid)
	}
	return s.store.GetOption(ctx, productID, optionID)
}

func (s *Service) CreateOption(ctx context.Context, productID string, in CreateOptionInput) (ProductOption, error) {
	if !catalogUUIDPattern.MatchString(productID) {
		return ProductOption{}, fmt.Errorf("%w: product id must be a UUID", ErrInvalid)
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 100 {
		return ProductOption{}, fmt.Errorf("%w: name must contain 1 to 100 characters", ErrInvalid)
	}
	if in.SortOrder < 0 {
		return ProductOption{}, fmt.Errorf("%w: sort_order cannot be negative", ErrInvalid)
	}
	return s.store.CreateOption(ctx, productID, in)
}

func (s *Service) UpdateOption(ctx context.Context, productID, optionID string, in UpdateOptionInput) (ProductOption, error) {
	if !catalogUUIDPattern.MatchString(productID) || !catalogUUIDPattern.MatchString(optionID) {
		return ProductOption{}, fmt.Errorf("%w: product and option ids must be UUIDs", ErrInvalid)
	}
	if in.Name != nil {
		v := strings.TrimSpace(*in.Name)
		if v == "" || utf8.RuneCountInString(v) > 100 {
			return ProductOption{}, fmt.Errorf("%w: name must contain 1 to 100 characters", ErrInvalid)
		}
		in.Name = &v
	}
	if in.SortOrder != nil && *in.SortOrder < 0 {
		return ProductOption{}, fmt.Errorf("%w: sort_order cannot be negative", ErrInvalid)
	}
	if in.Name == nil && in.IsRequired == nil && in.SortOrder == nil {
		return ProductOption{}, fmt.Errorf("%w: at least one field must be provided", ErrInvalid)
	}
	return s.store.UpdateOption(ctx, productID, optionID, in)
}

func (s *Service) ArchiveOption(ctx context.Context, productID, optionID string) error {
	if !catalogUUIDPattern.MatchString(productID) || !catalogUUIDPattern.MatchString(optionID) {
		return fmt.Errorf("%w: product and option ids must be UUIDs", ErrInvalid)
	}
	return s.store.ArchiveOption(ctx, productID, optionID)
}

func (s *Service) ListOptionValues(ctx context.Context, productID, optionID string) ([]ProductOptionValue, error) {
	if !catalogUUIDPattern.MatchString(productID) || !catalogUUIDPattern.MatchString(optionID) {
		return nil, fmt.Errorf("%w: product and option ids must be UUIDs", ErrInvalid)
	}
	return s.store.ListOptionValues(ctx, productID, optionID)
}

func (s *Service) CreateOptionValue(ctx context.Context, productID, optionID string, in CreateOptionValueInput) (ProductOptionValue, error) {
	if !catalogUUIDPattern.MatchString(productID) || !catalogUUIDPattern.MatchString(optionID) {
		return ProductOptionValue{}, fmt.Errorf("%w: product and option ids must be UUIDs", ErrInvalid)
	}
	in.Value = strings.TrimSpace(in.Value)
	if in.Value == "" || utf8.RuneCountInString(in.Value) > 150 {
		return ProductOptionValue{}, fmt.Errorf("%w: value must contain 1 to 150 characters", ErrInvalid)
	}
	if in.SortOrder < 0 {
		return ProductOptionValue{}, fmt.Errorf("%w: sort_order cannot be negative", ErrInvalid)
	}
	return s.store.CreateOptionValue(ctx, productID, optionID, in)
}

func (s *Service) UpdateOptionValue(ctx context.Context, productID, optionID, valueID string, in UpdateOptionValueInput) (ProductOptionValue, error) {
	if !catalogUUIDPattern.MatchString(productID) || !catalogUUIDPattern.MatchString(optionID) || !catalogUUIDPattern.MatchString(valueID) {
		return ProductOptionValue{}, fmt.Errorf("%w: product, option and value ids must be UUIDs", ErrInvalid)
	}
	if in.Value != nil {
		v := strings.TrimSpace(*in.Value)
		if v == "" || utf8.RuneCountInString(v) > 150 {
			return ProductOptionValue{}, fmt.Errorf("%w: value must contain 1 to 150 characters", ErrInvalid)
		}
		in.Value = &v
	}
	if in.SortOrder != nil && *in.SortOrder < 0 {
		return ProductOptionValue{}, fmt.Errorf("%w: sort_order cannot be negative", ErrInvalid)
	}
	if in.Value == nil && in.SortOrder == nil {
		return ProductOptionValue{}, fmt.Errorf("%w: at least one field must be provided", ErrInvalid)
	}
	return s.store.UpdateOptionValue(ctx, productID, optionID, valueID, in)
}

func (s *Service) ArchiveOptionValue(ctx context.Context, productID, optionID, valueID string) error {
	if !catalogUUIDPattern.MatchString(productID) || !catalogUUIDPattern.MatchString(optionID) || !catalogUUIDPattern.MatchString(valueID) {
		return fmt.Errorf("%w: product, option and value ids must be UUIDs", ErrInvalid)
	}
	return s.store.ArchiveOptionValue(ctx, productID, optionID, valueID)
}

func (s *Service) ListVariantOptions(ctx context.Context, productID, variantID string) ([]VariantOption, error) {
	if !catalogUUIDPattern.MatchString(productID) || !catalogUUIDPattern.MatchString(variantID) {
		return nil, fmt.Errorf("%w: product and variant ids must be UUIDs", ErrInvalid)
	}
	return s.store.ListVariantOptions(ctx, productID, variantID)
}

func (s *Service) SetVariantOption(ctx context.Context, productID, variantID string, in SetVariantOptionInput) error {
	if !catalogUUIDPattern.MatchString(productID) || !catalogUUIDPattern.MatchString(variantID) || !catalogUUIDPattern.MatchString(in.OptionID) || !catalogUUIDPattern.MatchString(in.ValueID) {
		return fmt.Errorf("%w: product, variant, option and value ids must be UUIDs", ErrInvalid)
	}
	return s.store.SetVariantOption(ctx, productID, variantID, in)
}

func (s *Service) RemoveVariantOption(ctx context.Context, productID, variantID, optionID string) error {
	if !catalogUUIDPattern.MatchString(productID) || !catalogUUIDPattern.MatchString(variantID) || !catalogUUIDPattern.MatchString(optionID) {
		return fmt.Errorf("%w: product, variant and option ids must be UUIDs", ErrInvalid)
	}
	return s.store.RemoveVariantOption(ctx, productID, variantID, optionID)
}
