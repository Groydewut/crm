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

var _ Store = (*Repository)(nil)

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
	p.Images, err = r.ListImages(ctx, id)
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
			err := tx.QueryRow(ctx, `SELECT TRUE, EXISTS(SELECT 1 FROM categories child WHERE child.parent_id=c.id) FROM categories c WHERE c.id=$1 AND c.is_active=TRUE FOR SHARE`, categoryID).Scan(&exists, &hasChildren)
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
	if err := tx.QueryRow(ctx, `INSERT INTO product_variants(product_id,sku_number,name_override,is_default,is_active) VALUES($1,1,NULL,TRUE,TRUE) RETURNING id`, p.ID).Scan(&variantID); err != nil {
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
	if current.Status == "archived" {
		return Product{}, fmt.Errorf("%w: archived products cannot be edited", ErrConflict)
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

func ensureProductNotArchived(ctx context.Context, tx pgx.Tx, productID string) error {
	var status string
	if err := tx.QueryRow(ctx, `SELECT status FROM products WHERE id=$1 FOR UPDATE`, productID).Scan(&status); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return fmt.Errorf("lock product before catalog mutation: %w", err)
	}
	if status == "archived" {
		return fmt.Errorf("%w: archived products cannot be changed", ErrConflict)
	}
	return nil
}

func (r *Repository) ArchiveProduct(ctx context.Context, productID string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin product archive: %w", err)
	}
	defer tx.Rollback(ctx)
	var status string
	if err := tx.QueryRow(ctx, `SELECT status FROM products WHERE id=$1 FOR UPDATE`, productID).Scan(&status); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return fmt.Errorf("lock product for archive: %w", err)
	}
	if status == "archived" {
		return fmt.Errorf("%w: product is already archived", ErrConflict)
	}
	if _, err := tx.Exec(ctx, `UPDATE products SET status='archived' WHERE id=$1`, productID); err != nil {
		return mapProductDBError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit product archive: %w", mapProductDBError(err))
	}
	return nil
}

func (r *Repository) SetCategories(ctx context.Context, productID string, in SetCategoriesInput) (Product, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Product{}, fmt.Errorf("begin category assignment: %w", err)
	}
	defer tx.Rollback(ctx)
	var status string
	if err := tx.QueryRow(ctx, `SELECT status FROM products WHERE id=$1 FOR UPDATE`, productID).Scan(&status); errors.Is(err, pgx.ErrNoRows) {
		return Product{}, ErrNotFound
	} else if err != nil {
		return Product{}, fmt.Errorf("lock product for category assignment: %w", err)
	}
	if status == "archived" {
		return Product{}, fmt.Errorf("%w: archived products cannot be changed", ErrConflict)
	}
	if len(in.CategoryIDs) > 0 {
		if err := locks.LockCategoryTree(ctx, tx); err != nil {
			return Product{}, err
		}
		for _, categoryID := range in.CategoryIDs {
			var hasChildren bool
			err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM categories child WHERE child.parent_id=c.id) FROM categories c WHERE c.id=$1 AND c.is_active=TRUE FOR SHARE`, categoryID).Scan(&hasChildren)
			if errors.Is(err, pgx.ErrNoRows) {
				return Product{}, ErrCategoryNotFound
			}
			if err != nil {
				return Product{}, fmt.Errorf("validate product category: %w", err)
			}
			if hasChildren {
				return Product{}, ErrCategoryNotLeaf
			}
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM product_categories WHERE product_id=$1`, productID); err != nil {
		return Product{}, fmt.Errorf("replace product categories: %w", err)
	}
	for _, categoryID := range in.CategoryIDs {
		primary := in.PrimaryCategoryID != nil && *in.PrimaryCategoryID == categoryID
		if _, err := tx.Exec(ctx, `INSERT INTO product_categories(product_id,category_id,is_primary) VALUES($1,$2,$3)`, productID, categoryID, primary); err != nil {
			return Product{}, mapProductDBError(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Product{}, fmt.Errorf("commit category assignment: %w", mapProductDBError(err))
	}
	return r.Get(ctx, productID)
}

func (r *Repository) ListImages(ctx context.Context, productID string) ([]ProductImage, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var exists bool
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM products WHERE id=$1)`, productID).Scan(&exists); err != nil {
		return nil, fmt.Errorf("check product before listing images: %w", err)
	}
	if !exists {
		return nil, ErrNotFound
	}
	rows, err := r.pool.Query(ctx, `SELECT id,product_id,image_url,alt_text,sort_order,is_primary,created_at FROM product_images WHERE product_id=$1 ORDER BY is_primary DESC,sort_order,created_at,id`, productID)
	if err != nil {
		return nil, fmt.Errorf("list product images: %w", err)
	}
	defer rows.Close()
	items := make([]ProductImage, 0)
	for rows.Next() {
		var item ProductImage
		if err := rows.Scan(&item.ID, &item.ProductID, &item.ImageURL, &item.AltText, &item.SortOrder, &item.IsPrimary, &item.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan product image: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate product images: %w", err)
	}
	return items, nil
}

func (r *Repository) CreateImage(ctx context.Context, productID string, in CreateImageInput) (ProductImage, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return ProductImage{}, fmt.Errorf("begin image creation: %w", err)
	}
	defer tx.Rollback(ctx)
	var status string
	if err := tx.QueryRow(ctx, `SELECT status FROM products WHERE id=$1 FOR UPDATE`, productID).Scan(&status); errors.Is(err, pgx.ErrNoRows) {
		return ProductImage{}, ErrNotFound
	} else if err != nil {
		return ProductImage{}, fmt.Errorf("lock product for image creation: %w", err)
	}
	if status == "archived" {
		return ProductImage{}, fmt.Errorf("%w: archived products cannot be changed", ErrConflict)
	}
	var hasPrimary bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM product_images WHERE product_id=$1 AND is_primary=TRUE)`, productID).Scan(&hasPrimary); err != nil {
		return ProductImage{}, fmt.Errorf("check primary product image: %w", err)
	}
	in.IsPrimary = in.IsPrimary || !hasPrimary
	if in.IsPrimary {
		if _, err := tx.Exec(ctx, `UPDATE product_images SET is_primary=FALSE WHERE product_id=$1`, productID); err != nil {
			return ProductImage{}, fmt.Errorf("clear primary image: %w", err)
		}
	}
	var item ProductImage
	err = tx.QueryRow(ctx, `INSERT INTO product_images(product_id,image_url,alt_text,sort_order,is_primary) VALUES($1,$2,$3,$4,$5) RETURNING id,product_id,image_url,alt_text,sort_order,is_primary,created_at`, productID, in.ImageURL, cleanText(in.AltText), in.SortOrder, in.IsPrimary).Scan(&item.ID, &item.ProductID, &item.ImageURL, &item.AltText, &item.SortOrder, &item.IsPrimary, &item.CreatedAt)
	if err != nil {
		return ProductImage{}, mapProductDBError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return ProductImage{}, fmt.Errorf("commit image creation: %w", mapProductDBError(err))
	}
	return item, nil
}

func (r *Repository) UpdateImage(ctx context.Context, productID, imageID string, in UpdateImageInput) (ProductImage, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return ProductImage{}, fmt.Errorf("begin image update: %w", err)
	}
	defer tx.Rollback(ctx)
	var status string
	if err := tx.QueryRow(ctx, `SELECT status FROM products WHERE id=$1 FOR UPDATE`, productID).Scan(&status); errors.Is(err, pgx.ErrNoRows) {
		return ProductImage{}, ErrNotFound
	} else if err != nil {
		return ProductImage{}, fmt.Errorf("lock product for image update: %w", err)
	}
	if status == "archived" {
		return ProductImage{}, fmt.Errorf("%w: archived products cannot be changed", ErrConflict)
	}
	var item ProductImage
	err = tx.QueryRow(ctx, `SELECT id,product_id,image_url,alt_text,sort_order,is_primary,created_at FROM product_images WHERE product_id=$1 AND id=$2 FOR UPDATE`, productID, imageID).Scan(&item.ID, &item.ProductID, &item.ImageURL, &item.AltText, &item.SortOrder, &item.IsPrimary, &item.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ProductImage{}, ErrImageNotFound
	}
	if err != nil {
		return ProductImage{}, fmt.Errorf("lock product image: %w", err)
	}
	wasPrimary := item.IsPrimary
	if in.ImageURL != nil {
		item.ImageURL = *in.ImageURL
	}
	if in.AltText.Set {
		item.AltText = in.AltText.Value
	}
	if in.SortOrder != nil {
		item.SortOrder = *in.SortOrder
	}
	if in.IsPrimary != nil {
		item.IsPrimary = *in.IsPrimary
	}
	if in.IsPrimary != nil && *in.IsPrimary {
		if _, err := tx.Exec(ctx, `UPDATE product_images SET is_primary=FALSE WHERE product_id=$1 AND id<>$2`, productID, imageID); err != nil {
			return ProductImage{}, fmt.Errorf("clear primary image: %w", err)
		}
	}
	err = tx.QueryRow(ctx, `UPDATE product_images SET image_url=$3,alt_text=$4,sort_order=$5,is_primary=$6 WHERE product_id=$1 AND id=$2 RETURNING id,product_id,image_url,alt_text,sort_order,is_primary,created_at`, productID, imageID, item.ImageURL, item.AltText, item.SortOrder, item.IsPrimary).Scan(&item.ID, &item.ProductID, &item.ImageURL, &item.AltText, &item.SortOrder, &item.IsPrimary, &item.CreatedAt)
	if err != nil {
		return ProductImage{}, mapProductDBError(err)
	}
	if wasPrimary && !item.IsPrimary {
		if _, err := tx.Exec(ctx, `UPDATE product_images SET is_primary=TRUE WHERE id=(SELECT id FROM product_images WHERE product_id=$1 AND id<>$2 ORDER BY sort_order,created_at,id LIMIT 1)`, productID, imageID); err != nil {
			return ProductImage{}, fmt.Errorf("promote replacement primary image: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return ProductImage{}, fmt.Errorf("commit image update: %w", mapProductDBError(err))
	}
	return item, nil
}

func (r *Repository) DeleteImage(ctx context.Context, productID, imageID string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin image deletion: %w", err)
	}
	defer tx.Rollback(ctx)
	var status string
	if err := tx.QueryRow(ctx, `SELECT status FROM products WHERE id=$1 FOR UPDATE`, productID).Scan(&status); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return fmt.Errorf("lock product for image deletion: %w", err)
	}
	if status == "archived" {
		return fmt.Errorf("%w: archived products cannot be changed", ErrConflict)
	}
	res, err := tx.Exec(ctx, `DELETE FROM product_images WHERE product_id=$1 AND id=$2`, productID, imageID)
	if err != nil {
		return fmt.Errorf("delete product image: %w", err)
	}
	if res.RowsAffected() == 0 {
		return ErrImageNotFound
	}
	var hasPrimary bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM product_images WHERE product_id=$1 AND is_primary=TRUE)`, productID).Scan(&hasPrimary); err != nil {
		return fmt.Errorf("check remaining primary image: %w", err)
	}
	if !hasPrimary {
		if _, err := tx.Exec(ctx, `UPDATE product_images SET is_primary=TRUE WHERE id=(SELECT id FROM product_images WHERE product_id=$1 ORDER BY sort_order,created_at,id LIMIT 1)`, productID); err != nil {
			return fmt.Errorf("promote replacement primary image: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit image deletion: %w", mapProductDBError(err))
	}
	return nil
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
	if err := ensureProductNotArchived(ctx, tx, productID); err != nil {
		return Variant{}, err
	}
	var status string
	if err := tx.QueryRow(ctx, `SELECT status FROM products WHERE id=$1`, productID).Scan(&status); err != nil {
		return Variant{}, fmt.Errorf("read product status before variant creation: %w", err)
	}
	if status == "published" {
		return Variant{}, fmt.Errorf("%w: unpublish the product before adding variants", ErrConflict)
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
	var nameOverride any
	if in.NameOverride != "" {
		nameOverride = in.NameOverride
	}
	priceAdjustment := in.PriceAdjustment
	if priceAdjustment == "" {
		priceAdjustment = "0"
	}
	if err := tx.QueryRow(ctx, `INSERT INTO product_variants(product_id,sku_number,name_override,price_adjustment,is_default,is_active) VALUES($1,$2,$3,$4::text::numeric,FALSE,TRUE) RETURNING id`, productID, nextNumber, nameOverride, priceAdjustment).Scan(&variantID); err != nil {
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
	if err := ensureProductNotArchived(ctx, tx, productID); err != nil {
		return Variant{}, err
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
	if err := ensureProductNotArchived(ctx, tx, productID); err != nil {
		return err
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

// CheckPublication returns every required characteristic that is missing from an active variant.
func (r *Repository) CheckPublication(ctx context.Context, productID string) ([]PublicationIssue, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var exists bool
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM products WHERE id=$1)`, productID).Scan(&exists); err != nil {
		return nil, fmt.Errorf("check product before publication validation: %w", err)
	}
	if !exists {
		return nil, ErrNotFound
	}
	return listPublicationIssues(ctx, r.pool, productID)
}

// Publish changes draft to published only when all required characteristics are assigned.
func (r *Repository) Publish(ctx context.Context, productID string) (Product, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Product{}, fmt.Errorf("begin product publication: %w", err)
	}
	defer tx.Rollback(ctx)

	var status string
	err = tx.QueryRow(ctx, `SELECT status FROM products WHERE id=$1 FOR UPDATE`, productID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return Product{}, ErrNotFound
	}
	if err != nil {
		return Product{}, fmt.Errorf("lock product for publication: %w", err)
	}
	if status == "archived" {
		return Product{}, fmt.Errorf("%w: archived products cannot be published", ErrConflict)
	}
	issues, err := listPublicationIssues(ctx, tx, productID)
	if err != nil {
		return Product{}, err
	}
	if len(issues) > 0 {
		return Product{}, &PublicationBlockedError{Issues: issues}
	}
	if status != "published" {
		if _, err := tx.Exec(ctx, `UPDATE products SET status='published' WHERE id=$1`, productID); err != nil {
			return Product{}, mapProductDBError(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Product{}, fmt.Errorf("commit product publication: %w", mapProductDBError(err))
	}
	return r.Get(ctx, productID)
}

// Unpublish moves a published product back to draft before structural edits.
func (r *Repository) Unpublish(ctx context.Context, productID string) (Product, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Product{}, fmt.Errorf("begin product unpublication: %w", err)
	}
	defer tx.Rollback(ctx)
	var status string
	if err := tx.QueryRow(ctx, `SELECT status FROM products WHERE id=$1 FOR UPDATE`, productID).Scan(&status); errors.Is(err, pgx.ErrNoRows) {
		return Product{}, ErrNotFound
	} else if err != nil {
		return Product{}, fmt.Errorf("lock product for unpublication: %w", err)
	}
	if status == "archived" {
		return Product{}, fmt.Errorf("%w: archived products cannot be unpublished", ErrConflict)
	}
	if status == "published" {
		if _, err := tx.Exec(ctx, `UPDATE products SET status='draft' WHERE id=$1`, productID); err != nil {
			return Product{}, mapProductDBError(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Product{}, fmt.Errorf("commit product unpublication: %w", mapProductDBError(err))
	}
	return r.Get(ctx, productID)
}

type publicationQueryer interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

type publicationTxQueryer interface {
	publicationQueryer
	QueryRow(context.Context, string, ...any) pgx.Row
}

func ensurePublishedProductValid(ctx context.Context, q publicationTxQueryer, productID string) error {
	var status string
	if err := q.QueryRow(ctx, `SELECT status FROM products WHERE id=$1`, productID).Scan(&status); err != nil {
		return fmt.Errorf("read product status during publication guard: %w", err)
	}
	if status != "published" {
		return nil
	}
	issues, err := listPublicationIssues(ctx, q, productID)
	if err != nil {
		return err
	}
	if len(issues) > 0 {
		return &PublicationBlockedError{Issues: issues}
	}
	return nil
}

func listPublicationIssues(ctx context.Context, q publicationQueryer, productID string) ([]PublicationIssue, error) {
	rows, err := q.Query(ctx, `
		SELECT pv.id, variant_sku.sku, po.id, po.name
		FROM product_variants pv
		JOIN catalog_skus variant_sku ON variant_sku.variant_id=pv.id
		JOIN product_options po ON po.product_id=pv.product_id
		  AND po.is_active=TRUE AND po.archived_at IS NULL AND po.is_required=TRUE
		LEFT JOIN product_variant_options pvo ON pvo.product_id=pv.product_id
		  AND pvo.variant_id=pv.id AND pvo.option_id=po.id
		LEFT JOIN product_option_values pov ON pov.id=pvo.option_value_id
		  AND pov.option_id=po.id AND pov.is_active=TRUE AND pov.archived_at IS NULL
		WHERE pv.product_id=$1 AND pv.is_active=TRUE AND pv.archived_at IS NULL
		  AND pov.id IS NULL
		ORDER BY pv.sku_number, po.sort_order, po.name, po.id`, productID)
	if err != nil {
		return nil, fmt.Errorf("query missing required product characteristics: %w", err)
	}
	defer rows.Close()
	issues := make([]PublicationIssue, 0)
	for rows.Next() {
		var issue PublicationIssue
		if err := rows.Scan(&issue.VariantID, &issue.VariantSKU, &issue.OptionID, &issue.OptionName); err != nil {
			return nil, fmt.Errorf("scan publication issue: %w", err)
		}
		issues = append(issues, issue)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate publication issues: %w", err)
	}
	return issues, nil
}

func (r *Repository) getVariant(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, productID, variantID string) (Variant, error) {
	var v Variant
	err := q.QueryRow(ctx, `SELECT pv.id,s.sku,pv.sku_number,
		COALESCE(
			(SELECT p.name || ' — ' || string_agg(po.name || ': ' || pov.value, ', ' ORDER BY po.sort_order,po.name,po.id)
			 FROM product_variant_options pvo
			 JOIN product_options po ON po.id=pvo.option_id
			 JOIN product_option_values pov ON pov.id=pvo.option_value_id AND pov.option_id=po.id
			 WHERE pvo.product_id=pv.product_id AND pvo.variant_id=pv.id),
			pv.name_override,p.name),
		pv.name_override,pv.price_adjustment::text,pv.is_default,pv.is_active,pv.archived_at,pv.created_at,pv.updated_at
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
	rows, err := q.Query(ctx, `SELECT pv.id,s.sku,pv.sku_number,
		COALESCE(
			(SELECT p.name || ' — ' || string_agg(po.name || ': ' || pov.value, ', ' ORDER BY po.sort_order,po.name,po.id)
			 FROM product_variant_options pvo
			 JOIN product_options po ON po.id=pvo.option_id
			 JOIN product_option_values pov ON pov.id=pvo.option_value_id AND pov.option_id=po.id
			 WHERE pvo.product_id=pv.product_id AND pvo.variant_id=pv.id),
			pv.name_override,p.name),
		pv.name_override,pv.price_adjustment::text,pv.is_default,pv.is_active,pv.archived_at,pv.created_at,pv.updated_at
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

func (r *Repository) ListHistory(ctx context.Context, productID string, limit int) ([]ProductHistoryEntry, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var exists bool
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM products WHERE id=$1)`, productID).Scan(&exists); err != nil {
		return nil, fmt.Errorf("check product before listing history: %w", err)
	}
	if !exists {
		return nil, ErrNotFound
	}
	rows, err := r.pool.Query(ctx, `SELECT id,product_id,event_type,entity_type,entity_id,old_data,new_data,created_at
		FROM product_history WHERE product_id=$1 ORDER BY created_at DESC,id DESC LIMIT $2`, productID, limit)
	if err != nil {
		return nil, fmt.Errorf("list product history: %w", err)
	}
	defer rows.Close()
	items := make([]ProductHistoryEntry, 0)
	for rows.Next() {
		var item ProductHistoryEntry
		var oldData, newData []byte
		if err := rows.Scan(&item.ID, &item.ProductID, &item.EventType, &item.EntityType, &item.EntityID, &oldData, &newData, &item.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan product history: %w", err)
		}
		item.OldData = oldData
		item.NewData = newData
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate product history: %w", err)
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

func (r *Repository) ListOptions(ctx context.Context, productID string) ([]ProductOption, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var exists bool
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM products WHERE id=$1)`, productID).Scan(&exists); err != nil {
		return nil, fmt.Errorf("check product before listing options: %w", err)
	}
	if !exists {
		return nil, ErrNotFound
	}
	rows, err := r.pool.Query(ctx, `SELECT id,product_id,name,is_required,is_active,sort_order,archived_at,created_at,updated_at FROM product_options WHERE product_id=$1 ORDER BY is_active DESC,sort_order,created_at,id`, productID)
	if err != nil {
		return nil, fmt.Errorf("list product options: %w", err)
	}
	defer rows.Close()
	items := make([]ProductOption, 0)
	for rows.Next() {
		var item ProductOption
		if err := rows.Scan(&item.ID, &item.ProductID, &item.Name, &item.IsRequired, &item.IsActive, &item.SortOrder, &item.ArchivedAt, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan product option: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate product options: %w", err)
	}
	for i := range items {
		values, err := r.listOptionValues(ctx, r.pool, productID, items[i].ID)
		if err != nil {
			return nil, err
		}
		items[i].Values = values
	}
	return items, nil
}

func (r *Repository) GetOption(ctx context.Context, productID, optionID string) (ProductOption, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	item, err := scanProductOption(r.pool.QueryRow(ctx, `SELECT id,product_id,name,is_required,is_active,sort_order,archived_at,created_at,updated_at FROM product_options WHERE product_id=$1 AND id=$2`, productID, optionID))
	if errors.Is(err, pgx.ErrNoRows) {
		var exists bool
		if e := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM products WHERE id=$1)`, productID).Scan(&exists); e != nil {
			return ProductOption{}, e
		}
		if !exists {
			return ProductOption{}, ErrNotFound
		}
		return ProductOption{}, ErrOptionNotFound
	}
	if err != nil {
		return ProductOption{}, fmt.Errorf("get product option: %w", err)
	}
	item.Values, err = r.listOptionValues(ctx, r.pool, productID, optionID)
	return item, err
}

func (r *Repository) CreateOption(ctx context.Context, productID string, in CreateOptionInput) (ProductOption, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return ProductOption{}, fmt.Errorf("begin option creation: %w", err)
	}
	defer tx.Rollback(ctx)
	var exists bool
	if err = tx.QueryRow(ctx, `SELECT TRUE FROM products WHERE id=$1 FOR UPDATE`, productID).Scan(&exists); errors.Is(err, pgx.ErrNoRows) {
		return ProductOption{}, ErrNotFound
	} else if err != nil {
		return ProductOption{}, fmt.Errorf("lock product for option creation: %w", err)
	}
	if err := ensureProductNotArchived(ctx, tx, productID); err != nil {
		return ProductOption{}, err
	}
	if in.IsRequired {
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM products WHERE id=$1`, productID).Scan(&status); err != nil {
			return ProductOption{}, fmt.Errorf("read product status before required option creation: %w", err)
		}
		if status == "published" {
			return ProductOption{}, fmt.Errorf("%w: unpublish the product before adding a required characteristic", ErrConflict)
		}
	}
	var id string
	err = tx.QueryRow(ctx, `INSERT INTO product_options(product_id,name,is_required,sort_order) VALUES($1,$2,$3,$4) RETURNING id`, productID, in.Name, in.IsRequired, in.SortOrder).Scan(&id)
	if err != nil {
		return ProductOption{}, mapOptionDBError(err)
	}
	if err = tx.Commit(ctx); err != nil {
		return ProductOption{}, mapOptionDBError(err)
	}
	return r.GetOption(ctx, productID, id)
}

func (r *Repository) UpdateOption(ctx context.Context, productID, optionID string, in UpdateOptionInput) (ProductOption, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return ProductOption{}, fmt.Errorf("begin option update: %w", err)
	}
	defer tx.Rollback(ctx)
	var exists bool
	if err = tx.QueryRow(ctx, `SELECT TRUE FROM products WHERE id=$1 FOR UPDATE`, productID).Scan(&exists); errors.Is(err, pgx.ErrNoRows) {
		return ProductOption{}, ErrNotFound
	} else if err != nil {
		return ProductOption{}, fmt.Errorf("lock product for option update: %w", err)
	}
	if err := ensureProductNotArchived(ctx, tx, productID); err != nil {
		return ProductOption{}, err
	}
	var active bool
	if err = tx.QueryRow(ctx, `SELECT is_active FROM product_options WHERE product_id=$1 AND id=$2 FOR UPDATE`, productID, optionID).Scan(&active); errors.Is(err, pgx.ErrNoRows) {
		return ProductOption{}, ErrOptionNotFound
	} else if err != nil {
		return ProductOption{}, fmt.Errorf("lock product option: %w", err)
	}
	if !active {
		return ProductOption{}, fmt.Errorf("%w: archived options cannot be edited", ErrConflict)
	}
	_, err = tx.Exec(ctx, `UPDATE product_options SET name=COALESCE($3,name),is_required=COALESCE($4,is_required),sort_order=COALESCE($5,sort_order) WHERE product_id=$1 AND id=$2`, productID, optionID, in.Name, in.IsRequired, in.SortOrder)
	if err != nil {
		return ProductOption{}, mapOptionDBError(err)
	}
	if err = ensurePublishedProductValid(ctx, tx, productID); err != nil {
		return ProductOption{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return ProductOption{}, mapOptionDBError(err)
	}
	return r.GetOption(ctx, productID, optionID)
}

func (r *Repository) ArchiveOption(ctx context.Context, productID, optionID string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin option archive: %w", err)
	}
	defer tx.Rollback(ctx)
	var exists bool
	if err = tx.QueryRow(ctx, `SELECT TRUE FROM products WHERE id=$1 FOR UPDATE`, productID).Scan(&exists); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return fmt.Errorf("lock product for option archive: %w", err)
	}
	if err := ensureProductNotArchived(ctx, tx, productID); err != nil {
		return err
	}
	var active bool
	if err = tx.QueryRow(ctx, `SELECT is_active FROM product_options WHERE product_id=$1 AND id=$2 FOR UPDATE`, productID, optionID).Scan(&active); errors.Is(err, pgx.ErrNoRows) {
		return ErrOptionNotFound
	} else if err != nil {
		return fmt.Errorf("lock option for archive: %w", err)
	}
	if !active {
		return fmt.Errorf("%w: option is already archived", ErrConflict)
	}
	if _, err = tx.Exec(ctx, `UPDATE product_option_values SET is_active=FALSE,archived_at=COALESCE(archived_at,NOW()) WHERE option_id=$1 AND is_active=TRUE`, optionID); err != nil {
		return mapOptionDBError(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE product_options SET is_active=FALSE,is_required=FALSE,archived_at=NOW() WHERE product_id=$1 AND id=$2`, productID, optionID); err != nil {
		return mapOptionDBError(err)
	}
	if err = tx.Commit(ctx); err != nil {
		return mapOptionDBError(err)
	}
	return nil
}

func (r *Repository) ListOptionValues(ctx context.Context, productID, optionID string) ([]ProductOptionValue, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var exists bool
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM product_options WHERE product_id=$1 AND id=$2)`, productID, optionID).Scan(&exists); err != nil {
		return nil, fmt.Errorf("check option before listing values: %w", err)
	}
	if !exists {
		var productExists bool
		if err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM products WHERE id=$1)`, productID).Scan(&productExists); err != nil {
			return nil, err
		}
		if !productExists {
			return nil, ErrNotFound
		}
		return nil, ErrOptionNotFound
	}
	return r.listOptionValues(ctx, r.pool, productID, optionID)
}

func (r *Repository) CreateOptionValue(ctx context.Context, productID, optionID string, in CreateOptionValueInput) (ProductOptionValue, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return ProductOptionValue{}, fmt.Errorf("begin option value creation: %w", err)
	}
	defer tx.Rollback(ctx)
	var exists bool
	if err = tx.QueryRow(ctx, `SELECT TRUE FROM products WHERE id=$1 FOR UPDATE`, productID).Scan(&exists); errors.Is(err, pgx.ErrNoRows) {
		return ProductOptionValue{}, ErrNotFound
	} else if err != nil {
		return ProductOptionValue{}, fmt.Errorf("lock product for option value creation: %w", err)
	}
	if err := ensureProductNotArchived(ctx, tx, productID); err != nil {
		return ProductOptionValue{}, err
	}
	var active bool
	if err = tx.QueryRow(ctx, `SELECT is_active FROM product_options WHERE product_id=$1 AND id=$2 FOR UPDATE`, productID, optionID).Scan(&active); errors.Is(err, pgx.ErrNoRows) {
		return ProductOptionValue{}, ErrOptionNotFound
	} else if err != nil {
		return ProductOptionValue{}, fmt.Errorf("lock option for value creation: %w", err)
	}
	if !active {
		return ProductOptionValue{}, fmt.Errorf("%w: values cannot be added to archived options", ErrConflict)
	}
	var id string
	if err = tx.QueryRow(ctx, `INSERT INTO product_option_values(option_id,value,sort_order) VALUES($1,$2,$3) RETURNING id`, optionID, in.Value, in.SortOrder).Scan(&id); err != nil {
		return ProductOptionValue{}, mapOptionDBError(err)
	}
	if err = tx.Commit(ctx); err != nil {
		return ProductOptionValue{}, mapOptionDBError(err)
	}
	return r.getOptionValue(ctx, productID, optionID, id)
}

func (r *Repository) UpdateOptionValue(ctx context.Context, productID, optionID, valueID string, in UpdateOptionValueInput) (ProductOptionValue, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return ProductOptionValue{}, fmt.Errorf("begin option value update: %w", err)
	}
	defer tx.Rollback(ctx)
	var exists bool
	if err = tx.QueryRow(ctx, `SELECT TRUE FROM products WHERE id=$1 FOR UPDATE`, productID).Scan(&exists); errors.Is(err, pgx.ErrNoRows) {
		return ProductOptionValue{}, ErrNotFound
	} else if err != nil {
		return ProductOptionValue{}, fmt.Errorf("lock product for option value update: %w", err)
	}
	if err := ensureProductNotArchived(ctx, tx, productID); err != nil {
		return ProductOptionValue{}, err
	}
	var active bool
	if err = tx.QueryRow(ctx, `SELECT po.is_active AND pov.is_active FROM product_options po JOIN product_option_values pov ON pov.option_id=po.id WHERE po.product_id=$1 AND po.id=$2 AND pov.id=$3 FOR UPDATE OF po,pov`, productID, optionID, valueID).Scan(&active); errors.Is(err, pgx.ErrNoRows) {
		return ProductOptionValue{}, ErrOptionValueNotFound
	} else if err != nil {
		return ProductOptionValue{}, fmt.Errorf("lock option value: %w", err)
	}
	if !active {
		return ProductOptionValue{}, fmt.Errorf("%w: archived values cannot be edited", ErrConflict)
	}
	if _, err = tx.Exec(ctx, `UPDATE product_option_values SET value=COALESCE($4,value),sort_order=COALESCE($5,sort_order) WHERE option_id=$2 AND id=$3 AND EXISTS(SELECT 1 FROM product_options WHERE id=$2 AND product_id=$1)`, productID, optionID, valueID, in.Value, in.SortOrder); err != nil {
		return ProductOptionValue{}, mapOptionDBError(err)
	}
	if err = tx.Commit(ctx); err != nil {
		return ProductOptionValue{}, mapOptionDBError(err)
	}
	return r.getOptionValue(ctx, productID, optionID, valueID)
}

func (r *Repository) ArchiveOptionValue(ctx context.Context, productID, optionID, valueID string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin option value archive: %w", err)
	}
	defer tx.Rollback(ctx)
	var exists bool
	if err = tx.QueryRow(ctx, `SELECT TRUE FROM products WHERE id=$1 FOR UPDATE`, productID).Scan(&exists); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return fmt.Errorf("lock product for option value archive: %w", err)
	}
	if err := ensureProductNotArchived(ctx, tx, productID); err != nil {
		return err
	}
	var active bool
	if err = tx.QueryRow(ctx, `SELECT pov.is_active FROM product_options po JOIN product_option_values pov ON pov.option_id=po.id WHERE po.product_id=$1 AND po.id=$2 AND pov.id=$3 FOR UPDATE OF po,pov`, productID, optionID, valueID).Scan(&active); errors.Is(err, pgx.ErrNoRows) {
		return ErrOptionValueNotFound
	} else if err != nil {
		return fmt.Errorf("lock option value for archive: %w", err)
	}
	if !active {
		return fmt.Errorf("%w: option value is already archived", ErrConflict)
	}
	if _, err = tx.Exec(ctx, `UPDATE product_option_values SET is_active=FALSE,archived_at=NOW() WHERE option_id=$1 AND id=$2`, optionID, valueID); err != nil {
		return mapOptionDBError(err)
	}
	if err = ensurePublishedProductValid(ctx, tx, productID); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return mapOptionDBError(err)
	}
	return nil
}

func (r *Repository) listOptionValues(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, productID, optionID string) ([]ProductOptionValue, error) {
	rows, err := q.Query(ctx, `SELECT pov.id,pov.option_id,pov.value,pov.is_active,pov.sort_order,pov.archived_at,pov.created_at,pov.updated_at FROM product_option_values pov JOIN product_options po ON po.id=pov.option_id WHERE po.product_id=$1 AND po.id=$2 ORDER BY pov.is_active DESC,pov.sort_order,pov.created_at,pov.id`, productID, optionID)
	if err != nil {
		return nil, fmt.Errorf("list option values: %w", err)
	}
	defer rows.Close()
	items := make([]ProductOptionValue, 0)
	for rows.Next() {
		var v ProductOptionValue
		if err := rows.Scan(&v.ID, &v.OptionID, &v.Value, &v.IsActive, &v.SortOrder, &v.ArchivedAt, &v.CreatedAt, &v.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan option value: %w", err)
		}
		items = append(items, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate option values: %w", err)
	}
	return items, nil
}

func (r *Repository) getOptionValue(ctx context.Context, productID, optionID, valueID string) (ProductOptionValue, error) {
	var v ProductOptionValue
	err := r.pool.QueryRow(ctx, `SELECT pov.id,pov.option_id,pov.value,pov.is_active,pov.sort_order,pov.archived_at,pov.created_at,pov.updated_at FROM product_option_values pov JOIN product_options po ON po.id=pov.option_id WHERE po.product_id=$1 AND po.id=$2 AND pov.id=$3`, productID, optionID, valueID).Scan(&v.ID, &v.OptionID, &v.Value, &v.IsActive, &v.SortOrder, &v.ArchivedAt, &v.CreatedAt, &v.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ProductOptionValue{}, ErrOptionValueNotFound
	}
	if err != nil {
		return ProductOptionValue{}, fmt.Errorf("get option value: %w", err)
	}
	return v, nil
}

func scanProductOption(row pgx.Row) (ProductOption, error) {
	var item ProductOption
	err := row.Scan(&item.ID, &item.ProductID, &item.Name, &item.IsRequired, &item.IsActive, &item.SortOrder, &item.ArchivedAt, &item.CreatedAt, &item.UpdatedAt)
	return item, err
}

func mapOptionDBError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		if pgErr.Code == "23505" {
			return fmt.Errorf("%w: option name or value already exists", ErrConflict)
		}
		if pgErr.Code == "23514" && (strings.Contains(pgErr.Message, "cannot be renamed") || strings.Contains(pgErr.Message, "prevent_used_option")) {
			return fmt.Errorf("%w: a characteristic already used by a variant cannot be renamed; archive it and create a new one", ErrConflict)
		}
	}
	return mapProductDBError(err)
}

func (r *Repository) ListVariantOptions(ctx context.Context, productID, variantID string) ([]VariantOption, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var exists bool
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM product_variants WHERE product_id=$1 AND id=$2)`, productID, variantID).Scan(&exists); err != nil {
		return nil, fmt.Errorf("check variant before listing its options: %w", err)
	}
	if !exists {
		return nil, ErrVariantNotFound
	}
	rows, err := r.pool.Query(ctx, `
		SELECT po.id,po.name,pov.id,pov.value,po.sort_order
		FROM product_variant_options pvo
		JOIN product_options po ON po.id=pvo.option_id
		JOIN product_option_values pov ON pov.id=pvo.option_value_id AND pov.option_id=po.id
		WHERE pvo.product_id=$1 AND pvo.variant_id=$2
		ORDER BY po.sort_order,po.name`, productID, variantID)
	if err != nil {
		return nil, fmt.Errorf("list variant options: %w", err)
	}
	defer rows.Close()
	items := make([]VariantOption, 0)
	for rows.Next() {
		var item VariantOption
		if err := rows.Scan(&item.OptionID, &item.OptionName, &item.ValueID, &item.Value, &item.SortOrder); err != nil {
			return nil, fmt.Errorf("scan variant option: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate variant options: %w", err)
	}
	return items, nil
}

func (r *Repository) SetVariantOption(ctx context.Context, productID, variantID string, in SetVariantOptionInput) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin variant option assignment: %w", err)
	}
	defer tx.Rollback(ctx)

	// Consistent lock order: product -> variant -> option/value.
	var productExists bool
	if err := tx.QueryRow(ctx, `SELECT TRUE FROM products WHERE id=$1 FOR UPDATE`, productID).Scan(&productExists); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return fmt.Errorf("lock product before assigning variant option: %w", err)
	}
	if err := ensureProductNotArchived(ctx, tx, productID); err != nil {
		return err
	}
	var variantActive bool
	if err := tx.QueryRow(ctx, `SELECT is_active FROM product_variants WHERE product_id=$1 AND id=$2 FOR UPDATE`, productID, variantID).Scan(&variantActive); errors.Is(err, pgx.ErrNoRows) {
		return ErrVariantNotFound
	} else if err != nil {
		return fmt.Errorf("lock variant before assigning option: %w", err)
	}
	if !variantActive {
		return fmt.Errorf("%w: archived variants cannot be changed", ErrConflict)
	}

	var optionActive bool
	if err := tx.QueryRow(ctx, `SELECT is_active FROM product_options WHERE product_id=$1 AND id=$2 FOR UPDATE`, productID, in.OptionID).Scan(&optionActive); errors.Is(err, pgx.ErrNoRows) {
		return ErrOptionNotFound
	} else if err != nil {
		return fmt.Errorf("lock product option: %w", err)
	}
	if !optionActive {
		return fmt.Errorf("%w: archived characteristics cannot be assigned to variants", ErrConflict)
	}

	var valueActive bool
	if err := tx.QueryRow(ctx, `SELECT is_active FROM product_option_values WHERE option_id=$1 AND id=$2 FOR UPDATE`, in.OptionID, in.ValueID).Scan(&valueActive); errors.Is(err, pgx.ErrNoRows) {
		return ErrOptionValueNotFound
	} else if err != nil {
		return fmt.Errorf("lock product option value: %w", err)
	}
	if !valueActive {
		return fmt.Errorf("%w: archived characteristic values cannot be assigned to variants", ErrConflict)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO product_variant_options(product_id,variant_id,option_id,option_value_id)
		VALUES($1,$2,$3,$4)
		ON CONFLICT (variant_id,option_id)
		DO UPDATE SET option_value_id=EXCLUDED.option_value_id`, productID, variantID, in.OptionID, in.ValueID); err != nil {
		return mapOptionDBError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit variant option assignment: %w", mapOptionDBError(err))
	}
	return nil
}

func (r *Repository) RemoveVariantOption(ctx context.Context, productID, variantID, optionID string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin variant option removal: %w", err)
	}
	defer tx.Rollback(ctx)

	var productExists bool
	if err := tx.QueryRow(ctx, `SELECT TRUE FROM products WHERE id=$1 FOR UPDATE`, productID).Scan(&productExists); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return fmt.Errorf("lock product before removing variant option: %w", err)
	}
	if err := ensureProductNotArchived(ctx, tx, productID); err != nil {
		return err
	}
	var variantActive bool
	if err := tx.QueryRow(ctx, `SELECT is_active FROM product_variants WHERE product_id=$1 AND id=$2 FOR UPDATE`, productID, variantID).Scan(&variantActive); errors.Is(err, pgx.ErrNoRows) {
		return ErrVariantNotFound
	} else if err != nil {
		return fmt.Errorf("lock variant before removing option: %w", err)
	}
	if !variantActive {
		return fmt.Errorf("%w: archived variants cannot be changed", ErrConflict)
	}
	var optionExists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM product_options WHERE product_id=$1 AND id=$2)`, productID, optionID).Scan(&optionExists); err != nil {
		return fmt.Errorf("check option before removing variant assignment: %w", err)
	}
	if !optionExists {
		return ErrOptionNotFound
	}
	result, err := tx.Exec(ctx, `DELETE FROM product_variant_options WHERE product_id=$1 AND variant_id=$2 AND option_id=$3`, productID, variantID, optionID)
	if err != nil {
		return mapOptionDBError(err)
	}
	if result.RowsAffected() == 0 {
		return fmt.Errorf("%w: characteristic is not assigned to this variant", ErrConflict)
	}
	if err := ensurePublishedProductValid(ctx, tx, productID); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit variant option removal: %w", mapOptionDBError(err))
	}
	return nil
}
