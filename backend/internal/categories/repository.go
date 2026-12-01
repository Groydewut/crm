package categories

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"business-management/internal/database/locks"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repository struct{ pool *pgxpool.Pool }

func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

func (r *Repository) List(ctx context.Context, f ListFilter) ([]Category, int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	where := []string{"TRUE"}
	args := make([]any, 0, 3)
	if f.Search != "" {
		args = append(args, "%"+f.Search+"%")
		where = append(where, fmt.Sprintf("(name ILIKE $%d OR slug ILIKE $%d)", len(args), len(args)))
	}
	if f.ParentIsNull {
		where = append(where, "parent_id IS NULL")
	} else if f.ParentID != nil {
		args = append(args, *f.ParentID)
		where = append(where, fmt.Sprintf("parent_id = $%d", len(args)))
	}
	if f.Active != nil {
		args = append(args, *f.Active)
		where = append(where, fmt.Sprintf("is_active = $%d", len(args)))
	}
	whereSQL := strings.Join(where, " AND ")
	var total int64
	if err := r.pool.QueryRow(ctx, "SELECT count(*) FROM categories WHERE "+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count categories: %w", err)
	}

	// Column names are selected only from this allowlist; values remain parameters.
	sortColumns := map[string]string{"name": "name", "created_at": "created_at", "updated_at": "updated_at", "sort_order": "sort_order"}
	sortColumn := sortColumns[f.Sort]
	if sortColumn == "" {
		sortColumn = "sort_order"
	}
	direction := "ASC"
	if strings.EqualFold(f.Order, "desc") {
		direction = "DESC"
	}
	args = append(args, f.Limit, f.Offset)
	query := fmt.Sprintf(`SELECT id, parent_id, name, slug, description, is_active, sort_order, created_at, updated_at
		FROM categories WHERE %s ORDER BY %s %s, name ASC, id ASC LIMIT $%d OFFSET $%d`, whereSQL, sortColumn, direction, len(args)-1, len(args))
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("list categories: %w", err)
	}
	defer rows.Close()
	items := make([]Category, 0)
	for rows.Next() {
		var c Category
		if err := rows.Scan(&c.ID, &c.ParentID, &c.Name, &c.Slug, &c.Description, &c.IsActive, &c.SortOrder, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, 0, fmt.Errorf("scan category: %w", err)
		}
		items = append(items, c)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate categories: %w", err)
	}
	return items, total, nil
}

func (r *Repository) Get(ctx context.Context, id string) (Category, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var c Category
	err := r.pool.QueryRow(ctx, `SELECT id, parent_id, name, slug, description, is_active, sort_order, created_at, updated_at FROM categories WHERE id=$1`, id).Scan(&c.ID, &c.ParentID, &c.Name, &c.Slug, &c.Description, &c.IsActive, &c.SortOrder, &c.CreatedAt, &c.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Category{}, ErrNotFound
	}
	if err != nil {
		return Category{}, fmt.Errorf("get category: %w", err)
	}
	return c, nil
}

func (r *Repository) Create(ctx context.Context, in CreateInput) (Category, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Category{}, fmt.Errorf("begin category creation: %w", err)
	}
	defer tx.Rollback(ctx)

	if err := locks.LockCategoryTree(ctx, tx); err != nil {
		return Category{}, err
	}
	if in.ParentID != nil {
		var parentParent *string
		if err := tx.QueryRow(ctx, `SELECT parent_id FROM categories WHERE id=$1 FOR UPDATE`, *in.ParentID).Scan(&parentParent); errors.Is(err, pgx.ErrNoRows) {
			return Category{}, ErrParentNotFound
		} else if err != nil {
			return Category{}, fmt.Errorf("lock parent category: %w", err)
		}
		if parentParent != nil {
			return Category{}, ErrInvalid
		}
		var linkedProducts int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM product_categories WHERE category_id=$1`, *in.ParentID).Scan(&linkedProducts); err != nil {
			return Category{}, fmt.Errorf("check parent category products: %w", err)
		}
		if linkedProducts > 0 {
			return Category{}, ErrHasProducts
		}
	}
	active := true
	if in.IsActive != nil {
		active = *in.IsActive
	}
	sortOrder := 0
	if in.SortOrder != nil {
		sortOrder = *in.SortOrder
	}
	var c Category
	err = tx.QueryRow(ctx, `INSERT INTO categories(parent_id,name,slug,description,is_active,sort_order)
		VALUES($1,$2,$3,$4,$5,$6) RETURNING id,parent_id,name,slug,description,is_active,sort_order,created_at,updated_at`, in.ParentID, strings.TrimSpace(in.Name), strings.TrimSpace(in.Slug), cleanDescription(in.Description), active, sortOrder).Scan(&c.ID, &c.ParentID, &c.Name, &c.Slug, &c.Description, &c.IsActive, &c.SortOrder, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return Category{}, mapDBError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Category{}, fmt.Errorf("commit category creation: %w", err)
	}
	return c, nil
}

func (r *Repository) Update(ctx context.Context, id string, in UpdateInput) (Category, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Category{}, fmt.Errorf("begin category update: %w", err)
	}
	defer tx.Rollback(ctx)

	if err := locks.LockCategoryTree(ctx, tx); err != nil {
		return Category{}, err
	}

	current, err := scanCategory(tx.QueryRow(ctx, `SELECT id,parent_id,name,slug,description,is_active,sort_order,created_at,updated_at FROM categories WHERE id=$1 FOR UPDATE`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Category{}, ErrNotFound
	}
	if err != nil {
		return Category{}, fmt.Errorf("lock category: %w", err)
	}
	oldParentID := current.ParentID
	if in.ParentID.Set {
		current.ParentID = in.ParentID.Value
	}
	if in.Name != nil {
		current.Name = strings.TrimSpace(*in.Name)
	}
	if in.Slug != nil {
		current.Slug = strings.TrimSpace(*in.Slug)
	}
	if in.Description.Set {
		current.Description = cleanDescription(in.Description.Value)
	}
	if in.IsActive != nil {
		current.IsActive = *in.IsActive
	}
	if in.SortOrder != nil {
		current.SortOrder = *in.SortOrder
	}
	parentChanged := !sameStringPointer(oldParentID, current.ParentID)
	if parentChanged {
		var childCount int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM categories WHERE parent_id=$1`, id).Scan(&childCount); err != nil {
			return Category{}, err
		}
		if childCount > 0 {
			return Category{}, ErrHasChildren
		}
		if current.ParentID != nil {
			var parentParent *string
			if err := tx.QueryRow(ctx, `SELECT parent_id FROM categories WHERE id=$1 FOR UPDATE`, *current.ParentID).Scan(&parentParent); errors.Is(err, pgx.ErrNoRows) {
				return Category{}, ErrParentNotFound
			} else if err != nil {
				return Category{}, err
			}
			if parentParent != nil {
				return Category{}, ErrInvalid
			}
			var parentProducts int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM product_categories WHERE category_id=$1`, *current.ParentID).Scan(&parentProducts); err != nil {
				return Category{}, fmt.Errorf("check destination parent products: %w", err)
			}
			if parentProducts > 0 {
				return Category{}, ErrHasProducts
			}
		}
	}
	var linkedProducts int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM product_categories WHERE category_id=$1`, id).Scan(&linkedProducts); err != nil {
		return Category{}, fmt.Errorf("check category products: %w", err)
	}
	if parentChanged && oldParentID != nil && current.ParentID == nil && linkedProducts > 0 {
		return Category{}, ErrHasProducts
	}

	if !current.IsActive {
		var publishedPrimary int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM product_categories pc JOIN products p ON p.id=pc.product_id WHERE pc.category_id=$1 AND pc.is_primary=TRUE AND p.status='published'`, id).Scan(&publishedPrimary); err != nil {
			return Category{}, fmt.Errorf("check published products: %w", err)
		}
		if publishedPrimary > 0 {
			return Category{}, ErrPrimaryProduct
		}
	}
	err = tx.QueryRow(ctx, `UPDATE categories SET parent_id=$2,name=$3,slug=$4,description=$5,is_active=$6,sort_order=$7 WHERE id=$1
		RETURNING id,parent_id,name,slug,description,is_active,sort_order,created_at,updated_at`, id, current.ParentID, current.Name, current.Slug, current.Description, current.IsActive, current.SortOrder).Scan(&current.ID, &current.ParentID, &current.Name, &current.Slug, &current.Description, &current.IsActive, &current.SortOrder, &current.CreatedAt, &current.UpdatedAt)
	if err != nil {
		return Category{}, mapDBError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Category{}, fmt.Errorf("commit category update: %w", err)
	}
	return current, nil
}

func (r *Repository) Delete(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin category deletion: %w", err)
	}
	defer tx.Rollback(ctx)

	if err := locks.LockCategoryTree(ctx, tx); err != nil {
		return err
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT TRUE FROM categories WHERE id=$1 FOR UPDATE`, id).Scan(&exists); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM product_categories WHERE category_id=$1`, id).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return ErrHasProducts
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM categories WHERE parent_id=$1`, id).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return ErrHasChildren
	}
	if _, err := tx.Exec(ctx, `DELETE FROM categories WHERE id=$1`, id); err != nil {
		return mapDBError(err)
	}
	return tx.Commit(ctx)
}

func scanCategory(row pgx.Row) (Category, error) {
	var c Category
	err := row.Scan(&c.ID, &c.ParentID, &c.Name, &c.Slug, &c.Description, &c.IsActive, &c.SortOrder, &c.CreatedAt, &c.UpdatedAt)
	return c, err
}
func cleanDescription(v *string) *string {
	if v == nil {
		return nil
	}
	s := strings.TrimSpace(*v)
	if s == "" {
		return nil
	}
	return &s
}
func mapDBError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return fmt.Errorf("%w: slug or another unique value already exists", ErrConflict)
		case "23503":
			return fmt.Errorf("%w: referenced category does not exist or is still in use", ErrConflict)
		case "23514", "22P02":
			return fmt.Errorf("%w: database constraint: %s", ErrInvalid, pgErr.Message)
		}
	}
	return fmt.Errorf("database operation: %w", err)
}

func sameStringPointer(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
