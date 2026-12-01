package categories

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

type Store interface {
	List(context.Context, ListFilter) ([]Category, int64, error)
	Get(context.Context, string) (Category, error)
	Create(context.Context, CreateInput) (Category, error)
	Update(context.Context, string, UpdateInput) (Category, error)
	Delete(context.Context, string) error
}

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type Service struct{ store Store }

func NewService(store Store) *Service { return &Service{store: store} }

func (s *Service) List(ctx context.Context, f ListFilter) (ListResult, error) {
	if f.Limit == 0 {
		f.Limit = 20
	}
	if f.Limit < 1 || f.Limit > 100 {
		return ListResult{}, fmt.Errorf("%w: per_page must be between 1 and 100", ErrInvalid)
	}
	if f.ParentID != nil && !uuidPattern.MatchString(*f.ParentID) {
		return ListResult{}, fmt.Errorf("%w: parent_id must be a UUID", ErrInvalid)
	}
	if utf8.RuneCountInString(f.Search) > 200 {
		return ListResult{}, fmt.Errorf("%w: search is too long", ErrInvalid)
	}
	if f.Offset < 0 {
		return ListResult{}, fmt.Errorf("%w: page must be positive", ErrInvalid)
	}
	if f.Sort != "" && f.Sort != "name" && f.Sort != "created_at" && f.Sort != "updated_at" && f.Sort != "sort_order" {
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
func (s *Service) Get(ctx context.Context, id string) (Category, error) {
	if !uuidPattern.MatchString(id) {
		return Category{}, fmt.Errorf("%w: id must be a UUID", ErrInvalid)
	}
	return s.store.Get(ctx, id)
}
func (s *Service) Create(ctx context.Context, in CreateInput) (Category, error) {
	if in.ParentID != nil && !uuidPattern.MatchString(*in.ParentID) {
		return Category{}, fmt.Errorf("%w: parent_id must be a UUID", ErrInvalid)
	}
	if err := validateNameSlug(in.Name, in.Slug); err != nil {
		return Category{}, err
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Slug = strings.TrimSpace(in.Slug)
	if in.Description != nil {
		value := strings.TrimSpace(*in.Description)
		in.Description = &value
	}
	if in.SortOrder != nil && *in.SortOrder < 0 {
		return Category{}, fmt.Errorf("%w: sort_order cannot be negative", ErrInvalid)
	}
	if in.Description != nil && utf8.RuneCountInString(*in.Description) > 10000 {
		return Category{}, fmt.Errorf("%w: description is too long", ErrInvalid)
	}
	return s.store.Create(ctx, in)
}
func (s *Service) Update(ctx context.Context, id string, in UpdateInput) (Category, error) {
	if !uuidPattern.MatchString(id) {
		return Category{}, fmt.Errorf("%w: id must be a UUID", ErrInvalid)
	}
	if in.ParentID.Set && in.ParentID.Value != nil && !uuidPattern.MatchString(*in.ParentID.Value) {
		return Category{}, fmt.Errorf("%w: parent_id must be a UUID", ErrInvalid)
	}
	if in.Name != nil && (strings.TrimSpace(*in.Name) == "" || utf8.RuneCountInString(strings.TrimSpace(*in.Name)) > 150) {
		return Category{}, fmt.Errorf("%w: name must contain 1 to 150 characters", ErrInvalid)
	}
	if in.Name != nil {
		value := strings.TrimSpace(*in.Name)
		in.Name = &value
	}
	if in.Slug != nil && (strings.TrimSpace(*in.Slug) == "" || utf8.RuneCountInString(strings.TrimSpace(*in.Slug)) > 180) {
		return Category{}, fmt.Errorf("%w: slug must contain 1 to 180 characters", ErrInvalid)
	}
	if in.Slug != nil {
		value := strings.TrimSpace(*in.Slug)
		in.Slug = &value
	}
	if in.SortOrder != nil && *in.SortOrder < 0 {
		return Category{}, fmt.Errorf("%w: sort_order cannot be negative", ErrInvalid)
	}
	if in.Description.Set && in.Description.Value != nil && utf8.RuneCountInString(*in.Description.Value) > 10000 {
		return Category{}, fmt.Errorf("%w: description is too long", ErrInvalid)
	}
	if in.Description.Set && in.Description.Value != nil {
		value := strings.TrimSpace(*in.Description.Value)
		in.Description.Value = &value
	}
	if in.ParentID.Set == false && in.Name == nil && in.Slug == nil && !in.Description.Set && in.IsActive == nil && in.SortOrder == nil {
		return Category{}, fmt.Errorf("%w: at least one field must be provided", ErrInvalid)
	}
	return s.store.Update(ctx, id, in)
}
func (s *Service) Delete(ctx context.Context, id string) error {
	if !uuidPattern.MatchString(id) {
		return fmt.Errorf("%w: id must be a UUID", ErrInvalid)
	}
	return s.store.Delete(ctx, id)
}
func validateNameSlug(name, slug string) error {
	if strings.TrimSpace(name) == "" || utf8.RuneCountInString(strings.TrimSpace(name)) > 150 {
		return fmt.Errorf("%w: name must contain 1 to 150 characters", ErrInvalid)
	}
	if strings.TrimSpace(slug) == "" || utf8.RuneCountInString(strings.TrimSpace(slug)) > 180 {
		return fmt.Errorf("%w: slug must contain 1 to 180 characters", ErrInvalid)
	}
	return nil
}
