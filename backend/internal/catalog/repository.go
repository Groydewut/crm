package catalog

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

const productColumns = `p.id, s.sku, p.name, p.slug, p.description, p.product_type, p.status, p.base_price::text, p.created_at, p.updated_at`

func (r *Repository) List(ctx context.Context, f ListFilter) ([]Product, int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	where := []string{"TRUE"}
	args := make([]any, 0, 5)
	if f.Search != "" {
		args = append(args, "%"+f.Search+"%")
		where = append(where, fmt.Sprintf("(p.name ILIKE $%d OR p.slug ILIKE $%d OR s.sku ILIKE $%d)", len(args), len(args), len(args)))
	}
	if f.Status != "" {
		args = append(args, f.Status)
		where = append(where, fmt.Sprintf("p.status=$%d", len(args)))
	}
	if f.ProductType != "" {
		args = append(args, f.ProductType)
		where = append(where, fmt.Sprintf("p.product_type=$%d", len(args)))
	}
	whereSQL := strings.Join(where, " AND ")
	var total int64
	countQuery := `SELECT count(*) FROM products p JOIN catalog_skus s ON s.product_id=p.id WHERE ` + whereSQL
	if err := r.pool.QueryRow(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count products: %w", err)
	}
	sortColumns := map[string]string{"name": "p.name", "created_at": "p.created_at", "updated_at": "p.updated_at"}
	sortColumn := sortColumns[f.Sort]
	if sortColumn == "" {
		sortColumn = "p.created_at"
	}
	direction := "DESC"
	if strings.EqualFold(f.Order, "asc") {
		direction = "ASC"
	}
	args = append(args, f.Limit, f.Offset)
	query := fmt.Sprintf(`SELECT %s FROM products p JOIN catalog_skus s ON s.product_id=p.id WHERE %s ORDER BY %s %s, p.id LIMIT $%d OFFSET $%d`, productColumns, whereSQL, sortColumn, direction, len(args)-1, len(args))
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("list products: %w", err)
	}
	defer rows.Close()
	items := make([]Product, 0)
	for rows.Next() {
		p, err := scanProduct(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scan product: %w", err)
		}
		items = append(items, p)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate products: %w", err)
	}
	return items, total, nil
}

func (r *Repository) Get(ctx context.Context, id string) (Product, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	p, err := scanProduct(r.pool.QueryRow(ctx, `SELECT `+productColumns+` FROM products p JOIN catalog_skus s ON s.product_id=p.id WHERE p.id=$1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Product{}, ErrNotFound
	}
	if err != nil {
		return Product{}, fmt.Errorf("get product: %w", err)
	}
	p.Categories, err = r.getCategories(ctx, r.pool, id)
	if err != nil {
		return Product{}, err
	}
	p.Variants, err = r.getVariants(ctx, r.pool, id)
	if err != nil {
		return Product{}, err
	}
	return p, nil
}

func (r *Repository) Create(ctx context.Context, in CreateInput) (Product, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Product{}, fmt.Errorf("begin product creation: %w", err)
	}
	defer tx.Rollback(ctx)
	if len(in.CategoryIDs) > 0 {
		if err := locks.LockCategoryTree(ctx, tx); err != nil {
			return Product{}, err
		}
		for _, categoryID := range in.CategoryIDs {
			var exists, hasChildren bool
			err := tx.QueryRow(ctx, `SELECT TRUE, EXISTS(SELECT 1 FROM categories child WHERE child.parent_id=c.id) FROM categories c WHERE c.id=$1 FOR SHARE`, categoryID).Scan(&exists, &hasChildren)
			if errors.Is(err, pgx.ErrNoRows) {
				return Product{}, ErrCategoryNotFound
			}
			if err != nil {
				return Product{}, fmt.Errorf("check product category: %w", err)
			}
			if hasChildren {
				return Product{}, ErrCategoryNotLeaf
			}
		}
	}
	var p Product
	err = tx.QueryRow(ctx, `INSERT INTO products(name,slug,description,product_type,base_price) VALUES($1,$2,$3,$4,$5::text::numeric)
		RETURNING id,name,slug,description,product_type,status,base_price::text,created_at,updated_at`, in.Name, in.Slug, cleanText(in.Description), in.ProductType, nullableString(in.BasePrice)).Scan(&p.ID, &p.Name, &p.Slug, &p.Description, &p.ProductType, &p.Status, &p.BasePrice, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return Product{}, mapProductDBError(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO catalog_skus(sku,product_id) VALUES($1,$2)`, in.SKU, p.ID); err != nil {
		return Product{}, mapProductDBError(err)
	}
	var variantID string
	if err := tx.QueryRow(ctx, `INSERT INTO product_variants(product_id,sku_number,name_override,is_default,is_active) VALUES($1,1,$2,TRUE,TRUE) RETURNING id`, p.ID, p.Name).Scan(&variantID); err != nil {
		return Product{}, mapProductDBError(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO catalog_skus(sku,variant_id) VALUES($1,$2)`, in.SKU+"-V01", variantID); err != nil {
		return Product{}, mapProductDBError(err)
	}
	for _, categoryID := range in.CategoryIDs {
		primary := in.PrimaryCategoryID != nil && *in.PrimaryCategoryID == categoryID
		if _, err := tx.Exec(ctx, `INSERT INTO product_categories(product_id,category_id,is_primary) VALUES($1,$2,$3)`, p.ID, categoryID, primary); err != nil {
			return Product{}, mapProductDBError(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Product{}, fmt.Errorf("commit product creation: %w", mapProductDBError(err))
	}
	return r.Get(ctx, p.ID)
}

func (r *Repository) Update(ctx context.Context, id string, in UpdateInput) (Product, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Product{}, fmt.Errorf("begin product update: %w", err)
	}
	defer tx.Rollback(ctx)
	var current Product
	err = tx.QueryRow(ctx, `SELECT p.id,s.sku,p.name,p.slug,p.description,p.product_type,p.status,p.base_price::text,p.created_at,p.updated_at
		FROM products p JOIN catalog_skus s ON s.product_id=p.id WHERE p.id=$1 FOR UPDATE OF p,s`, id).Scan(&current.ID, &current.SKU, &current.Name, &current.Slug, &current.Description, &current.ProductType, &current.Status, &current.BasePrice, &current.CreatedAt, &current.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Product{}, ErrNotFound
	}
	if err != nil {
		return Product{}, fmt.Errorf("lock product: %w", err)
	}
	if in.SKU != nil {
		current.SKU = *in.SKU
	}
	if in.Name != nil {
		current.Name = *in.Name
	}
	oldSlug := current.Slug
	if in.Slug != nil {
		current.Slug = *in.Slug
	}
	if in.Description.Set {
		current.Description = cleanText(in.Description.Value)
	}
	if in.BasePrice.Set {
		current.BasePrice = in.BasePrice.Value
	}
	_, err = tx.Exec(ctx, `UPDATE products SET name=$2,slug=$3,description=$4,base_price=$5::text::numeric WHERE id=$1`, id, current.Name, current.Slug, current.Description, nullableString(current.BasePrice))
	if err != nil {
		return Product{}, mapProductDBError(err)
	}
	if in.SKU != nil {
		if _, err := tx.Exec(ctx, `UPDATE catalog_skus SET sku=$2 WHERE product_id=$1`, id, current.SKU); err != nil {
			return Product{}, mapProductDBError(err)
		}
	}
	if current.Status == "published" && oldSlug != current.Slug {
		if _, err := tx.Exec(ctx, `INSERT INTO product_slug_history(product_id,old_slug) VALUES($1,$2)`, id, oldSlug); err != nil {
			return Product{}, mapProductDBError(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Product{}, fmt.Errorf("commit product update: %w", mapProductDBError(err))
	}
	return r.Get(ctx, id)
}

func (r *Repository) ListVariants(ctx context.Context, productID string) ([]Variant, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var exists bool
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM products WHERE id=$1)`, productID).Scan(&exists); err != nil {
		return nil, fmt.Errorf("check product before listing variants: %w", err)
	}
	if !exists {
		return nil, ErrNotFound
	}
	return r.getVariants(ctx, r.pool, productID)
}

func (r *Repository) CreateVariant(ctx context.Context, productID string, in CreateVariantInput) (Variant, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Variant{}, fmt.Errorf("begin variant creation: %w", err)
	}
	defer tx.Rollback(ctx)

	// Блокировка строки товара сериализует выдачу следующего номера SKU.
	var productSKU string
	if err := tx.QueryRow(ctx, `SELECT s.sku FROM products p JOIN catalog_skus s ON s.product_id=p.id WHERE p.id=$1 FOR UPDATE OF p,s`, productID).Scan(&productSKU); errors.Is(err, pgx.ErrNoRows) {
		return Variant{}, ErrNotFound
	} else if err != nil {
		return Variant{}, fmt.Errorf("lock product for variant creation: %w", err)
	}
	var nextNumber int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(sku_number),0)+1 FROM product_variants WHERE product_id=$1`, productID).Scan(&nextNumber); err != nil {
		return Variant{}, fmt.Errorf("get next variant SKU number: %w", err)
	}
	variantSKU, err := generatedVariantSKU(productSKU, nextNumber)
	if err != nil {
		return Variant{}, err
	}
	var variantID string
	if err := tx.QueryRow(ctx, `INSERT INTO product_variants(product_id,sku_number,name_override,price_adjustment,is_default,is_active) VALUES($1,$2,$3,$4::text::numeric,FALSE,TRUE) RETURNING id`, productID, nextNumber, in.NameOverride, in.PriceAdjustment).Scan(&variantID); err != nil {
		return Variant{}, mapProductDBError(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO catalog_skus(sku,variant_id) VALUES($1,$2)`, variantSKU, variantID); err != nil {
		return Variant{}, mapProductDBError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Variant{}, fmt.Errorf("commit variant creation: %w", mapProductDBError(err))
	}
	return r.getVariant(ctx, r.pool, productID, variantID)
}

func (r *Repository) UpdateVariant(ctx context.Context, productID, variantID string, in UpdateVariantInput) (Variant, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Variant{}, fmt.Errorf("begin variant update: %w", err)
	}
	defer tx.Rollback(ctx)
	// Все операции изменения вариантов блокируют товар первой строкой.
	// Это сериализует смену default и не допускает двух default при гонке.
	var productExists bool
	if err := tx.QueryRow(ctx, `SELECT TRUE FROM products WHERE id=$1 FOR UPDATE`, productID).Scan(&productExists); errors.Is(err, pgx.ErrNoRows) {
		return Variant{}, ErrNotFound
	} else if err != nil {
		return Variant{}, fmt.Errorf("lock product before variant update: %w", err)
	}
	var currentSKU string
	var active bool
	if err := tx.QueryRow(ctx, `SELECT s.sku,pv.is_active FROM product_variants pv JOIN catalog_skus s ON s.variant_id=pv.id WHERE pv.product_id=$1 AND pv.id=$2 FOR UPDATE OF pv,s`, productID, variantID).Scan(&currentSKU, &active); errors.Is(err, pgx.ErrNoRows) {
		return Variant{}, ErrVariantNotFound
	} else if err != nil {
		return Variant{}, fmt.Errorf("lock variant for update: %w", err)
	}
	if !active {
		return Variant{}, fmt.Errorf("%w: archived variants cannot be edited", ErrConflict)
	}
	if in.IsDefault != nil && *in.IsDefault {
		if _, err := tx.Exec(ctx, `UPDATE product_variants SET is_default=FALSE WHERE product_id=$1 AND is_default=TRUE`, productID); err != nil {
			return Variant{}, mapProductDBError(err)
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE product_variants SET name_override=COALESCE($3,name_override),price_adjustment=COALESCE($4::text::numeric,price_adjustment),is_default=CASE WHEN $5 THEN TRUE ELSE is_default END WHERE product_id=$1 AND id=$2`, productID, variantID, in.NameOverride, nullableString(in.PriceAdjustment), in.IsDefault != nil && *in.IsDefault); err != nil {
		return Variant{}, mapProductDBError(err)
	}
	if in.SKU != nil && *in.SKU != currentSKU {
		if _, err := tx.Exec(ctx, `UPDATE catalog_skus SET sku=$2 WHERE variant_id=$1`, variantID, *in.SKU); err != nil {
			return Variant{}, mapProductDBError(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Variant{}, fmt.Errorf("commit variant update: %w", mapProductDBError(err))
	}
	return r.getVariant(ctx, r.pool, productID, variantID)
}

func (r *Repository) ArchiveVariant(ctx context.Context, productID, variantID string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin variant archive: %w", err)
	}
	defer tx.Rollback(ctx)
	// Тот же порядок блокировок, что и при создании/изменении варианта.
	var productExists bool
	if err := tx.QueryRow(ctx, `SELECT TRUE FROM products WHERE id=$1 FOR UPDATE`, productID).Scan(&productExists); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return fmt.Errorf("lock product before variant archive: %w", err)
	}
	var isDefault, isActive bool
	if err := tx.QueryRow(ctx, `SELECT is_default,is_active FROM product_variants WHERE product_id=$1 AND id=$2 FOR UPDATE`, productID, variantID).Scan(&isDefault, &isActive); errors.Is(err, pgx.ErrNoRows) {
		return ErrVariantNotFound
	} else if err != nil {
		return fmt.Errorf("lock variant for archive: %w", err)
	}
	if !isActive {
		return fmt.Errorf("%w: variant is already archived", ErrConflict)
	}
	if isDefault {
		return fmt.Errorf("%w: select another default variant before archiving this one", ErrConflict)
	}
	if _, err := tx.Exec(ctx, `UPDATE product_variants SET is_active=FALSE,archived_at=NOW() WHERE product_id=$1 AND id=$2`, productID, variantID); err != nil {
		return mapProductDBError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit variant archive: %w", mapProductDBError(err))
	}
	return nil
}

func (r *Repository) getVariant(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, productID, variantID string) (Variant, error) {
	var v Variant
	err := q.QueryRow(ctx, `SELECT pv.id,s.sku,pv.sku_number,COALESCE(pv.name_override,p.name),pv.name_override,pv.price_adjustment::text,pv.is_default,pv.is_active,pv.archived_at,pv.created_at,pv.updated_at
		FROM product_variants pv JOIN products p ON p.id=pv.product_id JOIN catalog_skus s ON s.variant_id=pv.id WHERE pv.product_id=$1 AND pv.id=$2`, productID, variantID).Scan(&v.ID, &v.SKU, &v.SKUNumber, &v.Name, &v.NameOverride, &v.PriceAdjustment, &v.IsDefault, &v.IsActive, &v.ArchivedAt, &v.CreatedAt, &v.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Variant{}, ErrVariantNotFound
	}
	if err != nil {
		return Variant{}, fmt.Errorf("get product variant: %w", err)
	}
	return v, nil
}

func (r *Repository) getCategories(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, productID string) ([]ProductCategory, error) {
	rows, err := q.Query(ctx, `SELECT c.id,c.name,c.slug,pc.is_primary FROM product_categories pc JOIN categories c ON c.id=pc.category_id WHERE pc.product_id=$1 ORDER BY pc.is_primary DESC,c.name`, productID)
	if err != nil {
		return nil, fmt.Errorf("get product categories: %w", err)
	}
	defer rows.Close()
	items := make([]ProductCategory, 0)
	for rows.Next() {
		var c ProductCategory
		if err := rows.Scan(&c.ID, &c.Name, &c.Slug, &c.IsPrimary); err != nil {
			return nil, fmt.Errorf("scan product category: %w", err)
		}
		items = append(items, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate product categories: %w", err)
	}
	return items, nil
}

func (r *Repository) getVariants(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, productID string) ([]Variant, error) {
	rows, err := q.Query(ctx, `SELECT pv.id,s.sku,pv.sku_number,COALESCE(pv.name_override,p.name),pv.name_override,pv.price_adjustment::text,pv.is_default,pv.is_active,pv.archived_at,pv.created_at,pv.updated_at
		FROM product_variants pv JOIN products p ON p.id=pv.product_id JOIN catalog_skus s ON s.variant_id=pv.id WHERE pv.product_id=$1 ORDER BY pv.is_default DESC,pv.sku_number`, productID)
	if err != nil {
		return nil, fmt.Errorf("get product variants: %w", err)
	}
	defer rows.Close()
	items := make([]Variant, 0)
	for rows.Next() {
		var v Variant
		if err := rows.Scan(&v.ID, &v.SKU, &v.SKUNumber, &v.Name, &v.NameOverride, &v.PriceAdjustment, &v.IsDefault, &v.IsActive, &v.ArchivedAt, &v.CreatedAt, &v.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan product variant: %w", err)
		}
		items = append(items, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate product variants: %w", err)
	}
	return items, nil
}

func scanProduct(row pgx.Row) (Product, error) {
	var p Product
	err := row.Scan(&p.ID, &p.SKU, &p.Name, &p.Slug, &p.Description, &p.ProductType, &p.Status, &p.BasePrice, &p.CreatedAt, &p.UpdatedAt)
	return p, err
}
func cleanText(v *string) *string {
	if v == nil {
		return nil
	}
	s := strings.TrimSpace(*v)
	if s == "" {
		return nil
	}
	return &s
}
func nullableString(v *string) any {
	if v == nil {
		return nil
	}
	return *v
}
func mapProductDBError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return fmt.Errorf("%w: SKU, slug or another unique value already exists", ErrConflict)
		case "23503":
			return fmt.Errorf("%w: referenced record does not exist or is still in use", ErrConflict)
		case "23514", "22P02":
			return fmt.Errorf("%w: database constraint: %s", ErrInvalid, pgErr.Message)
		}
	}
	return fmt.Errorf("database operation: %w", err)
}
