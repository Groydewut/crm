package categories

import (
	"encoding/json"
	"errors"
	"time"
)

var (
	ErrNotFound       = errors.New("category not found")
	ErrParentNotFound = errors.New("parent category not found")
	ErrConflict       = errors.New("category conflicts with existing data")
	ErrInvalid        = errors.New("invalid category")
	ErrHasProducts    = errors.New("category is used by products")
	ErrHasChildren    = errors.New("category has child categories")
	ErrPrimaryProduct = errors.New("category is primary for a published product")
)

type Category struct {
	ID          string    `json:"id"`
	ParentID    *string   `json:"parent_id"`
	Name        string    `json:"name"`
	Slug        string    `json:"slug"`
	Description *string   `json:"description"`
	IsActive    bool      `json:"is_active"`
	SortOrder   int       `json:"sort_order"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type CreateInput struct {
	ParentID    *string `json:"parent_id"`
	Name        string  `json:"name"`
	Slug        string  `json:"slug"`
	Description *string `json:"description"`
	IsActive    *bool   `json:"is_active"`
	SortOrder   *int    `json:"sort_order"`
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

type UpdateInput struct {
	ParentID    NullableString `json:"parent_id"`
	Name        *string        `json:"name"`
	Slug        *string        `json:"slug"`
	Description NullableString `json:"description"`
	IsActive    *bool          `json:"is_active"`
	SortOrder   *int           `json:"sort_order"`
}

type ListFilter struct {
	Search       string
	ParentID     *string
	ParentIsNull bool
	Active       *bool
	Sort         string
	Order        string
	Limit        int
	Offset       int
}

type ListResult struct {
	Items      []Category `json:"items"`
	Page       int        `json:"page"`
	PerPage    int        `json:"per_page"`
	TotalItems int64      `json:"total_items"`
	TotalPages int64      `json:"total_pages"`
}
