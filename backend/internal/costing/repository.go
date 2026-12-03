package costing

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repository struct{ pool *pgxpool.Pool }

func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

func (r *Repository) GetVariantCost(ctx context.Context, variantID string) (CostBreakdown, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return CostBreakdown{}, fmt.Errorf("begin costing transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	result, err := calculateVariant(ctx, tx, variantID)
	if err != nil {
		return CostBreakdown{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return CostBreakdown{}, fmt.Errorf("commit costing transaction: %w", err)
	}
	return result, nil
}

func (r *Repository) GetProductCosts(ctx context.Context, productID string) (ProductCosting, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return ProductCosting{}, fmt.Errorf("begin product costing transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM products WHERE id=$1)`, productID).Scan(&exists); err != nil {
		return ProductCosting{}, fmt.Errorf("check product: %w", err)
	}
	if !exists {
		return ProductCosting{}, ErrNotFound
	}

	rows, err := tx.Query(ctx, `SELECT id FROM product_variants WHERE product_id=$1 AND archived_at IS NULL ORDER BY sku_number`, productID)
	if err != nil {
		return ProductCosting{}, fmt.Errorf("list product variants for costing: %w", err)
	}
	variantIDs := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return ProductCosting{}, fmt.Errorf("scan product variant: %w", err)
		}
		variantIDs = append(variantIDs, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return ProductCosting{}, fmt.Errorf("iterate product variants: %w", err)
	}
	rows.Close()

	out := ProductCosting{ProductID: productID, Items: make([]CostBreakdown, 0, len(variantIDs))}
	for _, id := range variantIDs {
		item, err := calculateVariant(ctx, tx, id)
		if err != nil {
			return ProductCosting{}, err
		}
		out.Items = append(out.Items, item)
	}
	if err := tx.Commit(ctx); err != nil {
		return ProductCosting{}, fmt.Errorf("commit product costing transaction: %w", err)
	}
	return out, nil
}

func calculateVariant(ctx context.Context, tx pgx.Tx, variantID string) (CostBreakdown, error) {
	out := CostBreakdown{
		Materials: make([]MaterialLine, 0),
		Coatings:  make([]CoatingLine, 0),
		Issues:    make([]CostingIssue, 0),
		Status:    StatusComplete,
	}
	err := tx.QueryRow(ctx, `
		SELECT pv.id, p.id, p.name, product_sku.sku, variant_sku.sku, pv.is_active
		FROM product_variants pv
		JOIN products p ON p.id=pv.product_id
		JOIN catalog_skus product_sku ON product_sku.product_id=p.id
		JOIN catalog_skus variant_sku ON variant_sku.variant_id=pv.id
		WHERE pv.id=$1`, variantID).Scan(
		&out.VariantID, &out.ProductID, &out.ProductName, &out.ProductSKU, &out.VariantSKU, &out.VariantIsActive,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return CostBreakdown{}, ErrNotFound
	}
	if err != nil {
		return CostBreakdown{}, fmt.Errorf("load costing target: %w", err)
	}

	rows, err := tx.Query(ctx, `
		SELECT m.id, m.name, m.unit, pvm.consumption::text,
		       tier.unit_price::text, (pvm.consumption * tier.unit_price)::numeric(20,6)::text,
		       m.is_active, (tier.id IS NULL)
		FROM product_variant_materials pvm
		JOIN materials m ON m.id=pvm.material_id
		LEFT JOIN material_price_tiers tier
		       ON tier.id=m.current_price_tier_id AND tier.material_id=m.id
		WHERE pvm.product_variant_id=$1
		ORDER BY lower(m.name), m.id`, variantID)
	if err != nil {
		return CostBreakdown{}, fmt.Errorf("load material costing lines: %w", err)
	}
	for rows.Next() {
		var line MaterialLine
		if err := rows.Scan(&line.MaterialID, &line.Name, &line.Unit, &line.Consumption, &line.UnitPrice, &line.LineTotal, &line.IsActive, &line.MissingPrice); err != nil {
			rows.Close()
			return CostBreakdown{}, fmt.Errorf("scan material costing line: %w", err)
		}
		if line.MissingPrice {
			line.UnitPrice = nil
			line.LineTotal = nil
			out.Status = StatusIncomplete
			out.Issues = append(out.Issues, CostingIssue{EntityType: "material", EntityID: line.MaterialID, Name: line.Name, Reason: "missing_current_price"})
		}
		if !line.IsActive {
			out.Status = StatusIncomplete
			out.Issues = append(out.Issues, CostingIssue{EntityType: "material", EntityID: line.MaterialID, Name: line.Name, Reason: "inactive"})
		}
		out.Materials = append(out.Materials, line)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return CostBreakdown{}, fmt.Errorf("iterate material costing lines: %w", err)
	}
	rows.Close()

	var materialsSubtotal string
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(SUM(pvm.consumption * tier.unit_price), 0)::numeric(20,6)::text
		FROM product_variant_materials pvm
		JOIN materials m ON m.id=pvm.material_id
		LEFT JOIN material_price_tiers tier ON tier.id=m.current_price_tier_id AND tier.material_id=m.id
		WHERE pvm.product_variant_id=$1`, variantID).Scan(&materialsSubtotal); err != nil {
		return CostBreakdown{}, fmt.Errorf("sum material costing lines: %w", err)
	}

	rows, err = tx.Query(ctx, `
		SELECT c.id, c.name, pvc.color_id, cc.name, cc.is_active, pvc.cost_per_item::text, c.is_active
		FROM product_variant_coatings pvc
		JOIN coatings c ON c.id=pvc.coating_id
		LEFT JOIN coating_colors cc ON cc.id=pvc.color_id
		WHERE pvc.product_variant_id=$1
		ORDER BY lower(c.name), cc.name NULLS FIRST`, variantID)
	if err != nil {
		return CostBreakdown{}, fmt.Errorf("load coating costing lines: %w", err)
	}
	for rows.Next() {
		var line CoatingLine
		if err := rows.Scan(&line.CoatingID, &line.Name, &line.ColorID, &line.ColorName, &line.ColorIsActive, &line.CostPerItem, &line.IsActive); err != nil {
			rows.Close()
			return CostBreakdown{}, fmt.Errorf("scan coating costing line: %w", err)
		}
		if !line.IsActive {
			out.Status = StatusIncomplete
			out.Issues = append(out.Issues, CostingIssue{EntityType: "coating", EntityID: line.CoatingID, Name: line.Name, Reason: "inactive"})
		}
		if line.ColorIsActive != nil && !*line.ColorIsActive {
			out.Status = StatusIncomplete
			colorName := "unknown"
			if line.ColorName != nil {
				colorName = *line.ColorName
			}
			colorID := ""
			if line.ColorID != nil {
				colorID = *line.ColorID
			}
			out.Issues = append(out.Issues, CostingIssue{EntityType: "coating_color", EntityID: colorID, Name: colorName, Reason: "inactive"})
		}
		out.Coatings = append(out.Coatings, line)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return CostBreakdown{}, fmt.Errorf("iterate coating costing lines: %w", err)
	}
	rows.Close()

	var coatingsSubtotal string
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(SUM(cost_per_item), 0)::numeric(20,6)::text
		FROM product_variant_coatings WHERE product_variant_id=$1`, variantID).Scan(&coatingsSubtotal); err != nil {
		return CostBreakdown{}, fmt.Errorf("sum coating costing lines: %w", err)
	}

	out.MaterialsCost = materialsSubtotal
	out.CoatingsCost = coatingsSubtotal
	if err := tx.QueryRow(ctx, `SELECT ($1::numeric + $2::numeric)::numeric(20,6)::text`, materialsSubtotal, coatingsSubtotal).Scan(&out.PartialTotal); err != nil {
		return CostBreakdown{}, fmt.Errorf("sum partial costing total: %w", err)
	}
	if !out.VariantIsActive {
		out.Status = StatusIncomplete
		out.Issues = append(out.Issues, CostingIssue{EntityType: "variant", EntityID: out.VariantID, Name: out.VariantSKU, Reason: "inactive"})
	}
	if len(out.Materials) == 0 && len(out.Coatings) == 0 {
		out.Status = StatusIncomplete
		out.Issues = append(out.Issues, CostingIssue{EntityType: "recipe", EntityID: out.VariantID, Name: out.VariantSKU, Reason: "empty_recipe"})
	}
	out.CalculatedAt = time.Now().UTC()
	return out, nil
}
