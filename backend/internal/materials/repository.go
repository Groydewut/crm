package materials

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repository struct{ pool *pgxpool.Pool }

func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

func (r *Repository) ListMaterials(ctx context.Context, f ListFilter) ([]Material, int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	where, args := buildWhere(f)
	var total int64
	if err := r.pool.QueryRow(ctx, "SELECT count(*) FROM materials WHERE "+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count materials: %w", err)
	}
	args = append(args, f.Limit, f.Offset)
	rows, err := r.pool.Query(ctx, `SELECT id,name,thickness_mm::text,width_mm::text,height_mm::text,unit,current_price_tier_id,is_active,created_at,updated_at FROM materials WHERE `+where+fmt.Sprintf(" ORDER BY lower(name),id LIMIT $%d OFFSET $%d", len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, fmt.Errorf("list materials: %w", err)
	}
	defer rows.Close()
	items := make([]Material, 0)
	for rows.Next() {
		v, err := scanMaterial(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, v)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate materials: %w", err)
	}
	return items, total, nil
}
func (r *Repository) GetMaterial(ctx context.Context, id string) (Material, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	v, err := scanMaterial(r.pool.QueryRow(ctx, `SELECT id,name,thickness_mm::text,width_mm::text,height_mm::text,unit,current_price_tier_id,is_active,created_at,updated_at FROM materials WHERE id=$1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Material{}, ErrNotFound
	}
	if err != nil {
		return Material{}, fmt.Errorf("get material: %w", err)
	}
	return v, nil
}
func (r *Repository) CreateMaterial(ctx context.Context, in CreateMaterialInput) (Material, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	v, err := scanMaterial(r.pool.QueryRow(ctx, `INSERT INTO materials(name,thickness_mm,width_mm,height_mm,unit) VALUES($1,$2,$3,$4,$5) RETURNING id,name,thickness_mm::text,width_mm::text,height_mm::text,unit,current_price_tier_id,is_active,created_at,updated_at`, in.Name, in.ThicknessMM, in.WidthMM, in.HeightMM, in.Unit))
	if err != nil {
		return Material{}, mapDBError(err)
	}
	return v, nil
}
func (r *Repository) UpdateMaterial(ctx context.Context, id string, in UpdateMaterialInput) (Material, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Material{}, err
	}
	defer tx.Rollback(ctx)
	v, err := scanMaterial(tx.QueryRow(ctx, `SELECT id,name,thickness_mm::text,width_mm::text,height_mm::text,unit,current_price_tier_id,is_active,created_at,updated_at FROM materials WHERE id=$1 FOR UPDATE`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Material{}, ErrNotFound
	}
	if err != nil {
		return Material{}, err
	}
	oldThickness, oldWidth, oldHeight, oldUnit := v.ThicknessMM, v.WidthMM, v.HeightMM, v.Unit
	if in.Name != nil {
		v.Name = *in.Name
	}
	if in.ThicknessMM.Set {
		v.ThicknessMM = in.ThicknessMM.Value
	}
	if in.WidthMM.Set {
		v.WidthMM = in.WidthMM.Value
	}
	if in.HeightMM.Set {
		v.HeightMM = in.HeightMM.Value
	}
	if in.Unit != nil {
		v.Unit = *in.Unit
	}
	if in.IsActive != nil {
		v.IsActive = *in.IsActive
	}
	specChanged := oldUnit != v.Unit || !sameNullableString(oldThickness, v.ThicknessMM) || !sameNullableString(oldWidth, v.WidthMM) || !sameNullableString(oldHeight, v.HeightMM)
	if specChanged {
		var hasReferences bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (
			SELECT 1 FROM material_price_tiers WHERE material_id=$1
			UNION ALL SELECT 1 FROM material_price_history WHERE material_id=$1
			UNION ALL SELECT 1 FROM product_variant_materials WHERE material_id=$1
		)`, id).Scan(&hasReferences); err != nil {
			return Material{}, fmt.Errorf("check material specification references: %w", err)
		}
		if hasReferences {
			return Material{}, fmt.Errorf("%w: unit, thickness, width, or height cannot be changed after prices or recipes reference this material; create a new material instead", ErrConflict)
		}
	}
	v, err = scanMaterial(tx.QueryRow(ctx, `UPDATE materials SET name=$2,thickness_mm=$3,width_mm=$4,height_mm=$5,unit=$6,is_active=$7 WHERE id=$1 RETURNING id,name,thickness_mm::text,width_mm::text,height_mm::text,unit,current_price_tier_id,is_active,created_at,updated_at`, id, v.Name, v.ThicknessMM, v.WidthMM, v.HeightMM, v.Unit, v.IsActive))
	if err != nil {
		return Material{}, mapDBError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Material{}, err
	}
	return v, nil
}
func (r *Repository) ListPriceTiers(ctx context.Context, id string) ([]PriceTier, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, err := r.GetMaterial(ctx, id); err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `SELECT id,material_id,min_quantity::text,max_quantity::text,unit_price::text,created_at,updated_at FROM material_price_tiers WHERE material_id=$1 ORDER BY min_quantity,id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]PriceTier, 0)
	for rows.Next() {
		var v PriceTier
		if err := rows.Scan(&v.ID, &v.MaterialID, &v.MinQuantity, &v.MaxQuantity, &v.UnitPrice, &v.CreatedAt, &v.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (r *Repository) CreatePriceTier(ctx context.Context, id string, in PriceTierInput) (PriceTier, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var v PriceTier
	err := r.pool.QueryRow(ctx, `INSERT INTO material_price_tiers(material_id,min_quantity,max_quantity,unit_price) VALUES($1,$2,$3,$4) RETURNING id,material_id,min_quantity::text,max_quantity::text,unit_price::text,created_at,updated_at`, id, in.MinQuantity, in.MaxQuantity, in.UnitPrice).Scan(&v.ID, &v.MaterialID, &v.MinQuantity, &v.MaxQuantity, &v.UnitPrice, &v.CreatedAt, &v.UpdatedAt)
	if err != nil {
		return PriceTier{}, mapDBError(err)
	}
	return v, nil
}
func (r *Repository) UpdatePriceTier(ctx context.Context, id, tierID string, in UpdatePriceTierInput) (PriceTier, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return PriceTier{}, err
	}
	defer tx.Rollback(ctx)
	var v PriceTier
	err = tx.QueryRow(ctx, `SELECT id,material_id,min_quantity::text,max_quantity::text,unit_price::text,created_at,updated_at FROM material_price_tiers WHERE material_id=$1 AND id=$2 FOR UPDATE`, id, tierID).Scan(&v.ID, &v.MaterialID, &v.MinQuantity, &v.MaxQuantity, &v.UnitPrice, &v.CreatedAt, &v.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return PriceTier{}, ErrNotFound
	}
	if err != nil {
		return PriceTier{}, err
	}
	if in.MinQuantity != nil {
		v.MinQuantity = *in.MinQuantity
	}
	if in.MaxQuantity.Set {
		v.MaxQuantity = in.MaxQuantity.Value
	}
	if in.UnitPrice != nil {
		v.UnitPrice = *in.UnitPrice
	}
	err = tx.QueryRow(ctx, `UPDATE material_price_tiers SET min_quantity=$3,max_quantity=$4,unit_price=$5 WHERE material_id=$1 AND id=$2 RETURNING id,material_id,min_quantity::text,max_quantity::text,unit_price::text,created_at,updated_at`, id, tierID, v.MinQuantity, v.MaxQuantity, v.UnitPrice).Scan(&v.ID, &v.MaterialID, &v.MinQuantity, &v.MaxQuantity, &v.UnitPrice, &v.CreatedAt, &v.UpdatedAt)
	if err != nil {
		return PriceTier{}, mapDBError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return PriceTier{}, err
	}
	return v, nil
}
func (r *Repository) DeletePriceTier(ctx context.Context, id, tierID string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tag, err := r.pool.Exec(ctx, `DELETE FROM material_price_tiers WHERE material_id=$1 AND id=$2`, id, tierID)
	if err != nil {
		return mapDBError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
func (r *Repository) SetCurrentPriceTier(ctx context.Context, id string, tierID *string) (Material, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	v, err := scanMaterial(r.pool.QueryRow(ctx, `UPDATE materials SET current_price_tier_id=$2 WHERE id=$1 RETURNING id,name,thickness_mm::text,width_mm::text,height_mm::text,unit,current_price_tier_id,is_active,created_at,updated_at`, id, tierID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Material{}, ErrNotFound
	}
	if err != nil {
		return Material{}, mapDBError(err)
	}
	return v, nil
}
func (r *Repository) ListMaterialPriceHistory(ctx context.Context, id string, limit int) ([]MaterialPriceHistory, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, err := r.GetMaterial(ctx, id); err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `SELECT id,material_id,price_tier_id,min_quantity::text,max_quantity::text,unit_price::text,changed_at FROM material_price_history WHERE material_id=$1 ORDER BY changed_at DESC,id DESC LIMIT $2`, id, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]MaterialPriceHistory, 0)
	for rows.Next() {
		var v MaterialPriceHistory
		if err := rows.Scan(&v.ID, &v.MaterialID, &v.PriceTierID, &v.MinQuantity, &v.MaxQuantity, &v.UnitPrice, &v.ChangedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *Repository) ListCoatings(ctx context.Context, f ListFilter) ([]Coating, int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	where, args := buildWhere(f)
	var total int64
	if err := r.pool.QueryRow(ctx, "SELECT count(*) FROM coatings WHERE "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, f.Limit, f.Offset)
	rows, err := r.pool.Query(ctx, `SELECT id,name,default_cost_per_item::text,is_active,created_at,updated_at FROM coatings WHERE `+where+fmt.Sprintf(" ORDER BY lower(name),id LIMIT $%d OFFSET $%d", len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]Coating, 0)
	for rows.Next() {
		var v Coating
		if err := rows.Scan(&v.ID, &v.Name, &v.DefaultCostPerItem, &v.IsActive, &v.CreatedAt, &v.UpdatedAt); err != nil {
			return nil, 0, err
		}
		out = append(out, v)
	}
	return out, total, rows.Err()
}
func (r *Repository) GetCoating(ctx context.Context, id string) (Coating, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var v Coating
	err := r.pool.QueryRow(ctx, `SELECT id,name,default_cost_per_item::text,is_active,created_at,updated_at FROM coatings WHERE id=$1`, id).Scan(&v.ID, &v.Name, &v.DefaultCostPerItem, &v.IsActive, &v.CreatedAt, &v.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Coating{}, ErrNotFound
	}
	if err != nil {
		return Coating{}, err
	}
	rows, err := r.pool.Query(ctx, `SELECT id,coating_id,name,hex_color,is_active,created_at,updated_at FROM coating_colors WHERE coating_id=$1 ORDER BY lower(name),id`, id)
	if err != nil {
		return Coating{}, err
	}
	defer rows.Close()
	v.Colors = make([]CoatingColor, 0)
	for rows.Next() {
		var c CoatingColor
		if err := rows.Scan(&c.ID, &c.CoatingID, &c.Name, &c.HexColor, &c.IsActive, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return Coating{}, err
		}
		v.Colors = append(v.Colors, c)
	}
	return v, rows.Err()
}
func (r *Repository) CreateCoating(ctx context.Context, in CreateCoatingInput) (Coating, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var v Coating
	err := r.pool.QueryRow(ctx, `INSERT INTO coatings(name,default_cost_per_item) VALUES($1,$2) RETURNING id,name,default_cost_per_item::text,is_active,created_at,updated_at`, in.Name, in.DefaultCostPerItem).Scan(&v.ID, &v.Name, &v.DefaultCostPerItem, &v.IsActive, &v.CreatedAt, &v.UpdatedAt)
	if err != nil {
		return Coating{}, mapDBError(err)
	}
	v.Colors = []CoatingColor{}
	return v, nil
}
func (r *Repository) UpdateCoating(ctx context.Context, id string, in UpdateCoatingInput) (Coating, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Coating{}, err
	}
	defer tx.Rollback(ctx)
	var v Coating
	err = tx.QueryRow(ctx, `SELECT id,name,default_cost_per_item::text,is_active,created_at,updated_at FROM coatings WHERE id=$1 FOR UPDATE`, id).Scan(&v.ID, &v.Name, &v.DefaultCostPerItem, &v.IsActive, &v.CreatedAt, &v.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Coating{}, ErrNotFound
	}
	if err != nil {
		return Coating{}, err
	}
	if in.Name != nil {
		v.Name = *in.Name
	}
	if in.DefaultCostPerItem != nil {
		v.DefaultCostPerItem = *in.DefaultCostPerItem
	}
	if in.IsActive != nil {
		v.IsActive = *in.IsActive
	}
	err = tx.QueryRow(ctx, `UPDATE coatings SET name=$2,default_cost_per_item=$3,is_active=$4 WHERE id=$1 RETURNING id,name,default_cost_per_item::text,is_active,created_at,updated_at`, id, v.Name, v.DefaultCostPerItem, v.IsActive).Scan(&v.ID, &v.Name, &v.DefaultCostPerItem, &v.IsActive, &v.CreatedAt, &v.UpdatedAt)
	if err != nil {
		return Coating{}, mapDBError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Coating{}, err
	}
	v.Colors = []CoatingColor{}
	return v, nil
}
func (r *Repository) CreateColor(ctx context.Context, id string, in CreateColorInput) (CoatingColor, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var v CoatingColor
	err := r.pool.QueryRow(ctx, `INSERT INTO coating_colors(coating_id,name,hex_color) VALUES($1,$2,$3) RETURNING id,coating_id,name,hex_color,is_active,created_at,updated_at`, id, in.Name, in.HexColor).Scan(&v.ID, &v.CoatingID, &v.Name, &v.HexColor, &v.IsActive, &v.CreatedAt, &v.UpdatedAt)
	if err != nil {
		return CoatingColor{}, mapDBError(err)
	}
	return v, nil
}
func (r *Repository) UpdateColor(ctx context.Context, id, colorID string, in UpdateColorInput) (CoatingColor, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return CoatingColor{}, err
	}
	defer tx.Rollback(ctx)
	var v CoatingColor
	err = tx.QueryRow(ctx, `SELECT id,coating_id,name,hex_color,is_active,created_at,updated_at FROM coating_colors WHERE coating_id=$1 AND id=$2 FOR UPDATE`, id, colorID).Scan(&v.ID, &v.CoatingID, &v.Name, &v.HexColor, &v.IsActive, &v.CreatedAt, &v.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return CoatingColor{}, ErrNotFound
	}
	if err != nil {
		return CoatingColor{}, err
	}
	if in.Name != nil {
		v.Name = *in.Name
	}
	if in.HexColor.Set {
		v.HexColor = in.HexColor.Value
	}
	if in.IsActive != nil {
		v.IsActive = *in.IsActive
	}
	err = tx.QueryRow(ctx, `UPDATE coating_colors SET name=$3,hex_color=$4,is_active=$5 WHERE coating_id=$1 AND id=$2 RETURNING id,coating_id,name,hex_color,is_active,created_at,updated_at`, id, colorID, v.Name, v.HexColor, v.IsActive).Scan(&v.ID, &v.CoatingID, &v.Name, &v.HexColor, &v.IsActive, &v.CreatedAt, &v.UpdatedAt)
	if err != nil {
		return CoatingColor{}, mapDBError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return CoatingColor{}, err
	}
	return v, nil
}
func (r *Repository) ListCoatingPriceHistory(ctx context.Context, id string, limit int) ([]CoatingPriceHistory, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, err := r.GetCoating(ctx, id); err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `SELECT id,coating_id,default_cost_per_item::text,changed_at FROM coating_price_history WHERE coating_id=$1 ORDER BY changed_at DESC,id DESC LIMIT $2`, id, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]CoatingPriceHistory, 0)
	for rows.Next() {
		var v CoatingPriceHistory
		if err := rows.Scan(&v.ID, &v.CoatingID, &v.DefaultCostPerItem, &v.ChangedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *Repository) GetVariantRecipe(ctx context.Context, id string) (VariantRecipe, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var out VariantRecipe
	err := r.pool.QueryRow(ctx, `SELECT id FROM product_variants WHERE id=$1`, id).Scan(&out.VariantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return VariantRecipe{}, ErrNotFound
	}
	if err != nil {
		return VariantRecipe{}, err
	}
	out.Materials = make([]VariantMaterial, 0)
	rows, err := r.pool.Query(ctx, `SELECT pvm.material_id,m.name,m.unit,pvm.consumption::text FROM product_variant_materials pvm JOIN materials m ON m.id=pvm.material_id WHERE pvm.product_variant_id=$1 ORDER BY lower(m.name),m.id`, id)
	if err != nil {
		return VariantRecipe{}, err
	}
	for rows.Next() {
		var v VariantMaterial
		if err := rows.Scan(&v.MaterialID, &v.MaterialName, &v.Unit, &v.Consumption); err != nil {
			rows.Close()
			return VariantRecipe{}, err
		}
		out.Materials = append(out.Materials, v)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return VariantRecipe{}, err
	}
	rows.Close()
	out.Coatings = make([]VariantCoating, 0)
	rows, err = r.pool.Query(ctx, `SELECT pvc.coating_id,c.name,pvc.color_id,cc.name,pvc.cost_per_item::text FROM product_variant_coatings pvc JOIN coatings c ON c.id=pvc.coating_id LEFT JOIN coating_colors cc ON cc.id=pvc.color_id WHERE pvc.product_variant_id=$1 ORDER BY lower(c.name),cc.name NULLS FIRST`, id)
	if err != nil {
		return VariantRecipe{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var v VariantCoating
		if err := rows.Scan(&v.CoatingID, &v.CoatingName, &v.ColorID, &v.ColorName, &v.CostPerItem); err != nil {
			return VariantRecipe{}, err
		}
		out.Coatings = append(out.Coatings, v)
	}
	return out, rows.Err()
}
func (r *Repository) ReplaceVariantRecipe(ctx context.Context, id string, in ReplaceVariantRecipeInput) (VariantRecipe, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return VariantRecipe{}, err
	}
	defer tx.Rollback(ctx)
	var productID string
	var variantActive bool
	if err := tx.QueryRow(ctx, `SELECT product_id, (is_active AND archived_at IS NULL) FROM product_variants WHERE id=$1 FOR UPDATE`, id).Scan(&productID, &variantActive); errors.Is(err, pgx.ErrNoRows) {
		return VariantRecipe{}, ErrNotFound
	} else if err != nil {
		return VariantRecipe{}, err
	}
	if !variantActive {
		return VariantRecipe{}, fmt.Errorf("%w: recipe cannot be changed for an archived variant", ErrConflict)
	}
	for _, v := range in.Materials {
		var active bool
		if err := tx.QueryRow(ctx, `SELECT is_active FROM materials WHERE id=$1 FOR SHARE`, v.MaterialID).Scan(&active); errors.Is(err, pgx.ErrNoRows) {
			return VariantRecipe{}, ErrNotFound
		} else if err != nil {
			return VariantRecipe{}, err
		} else if !active {
			return VariantRecipe{}, fmt.Errorf("%w: inactive material cannot be added to a recipe", ErrConflict)
		}
	}
	for _, v := range in.Coatings {
		var active bool
		if err := tx.QueryRow(ctx, `SELECT is_active FROM coatings WHERE id=$1 FOR SHARE`, v.CoatingID).Scan(&active); errors.Is(err, pgx.ErrNoRows) {
			return VariantRecipe{}, ErrNotFound
		} else if err != nil {
			return VariantRecipe{}, err
		} else if !active {
			return VariantRecipe{}, fmt.Errorf("%w: inactive coating cannot be added to a recipe", ErrConflict)
		}
		if v.ColorID != nil {
			var colorActive bool
			if err := tx.QueryRow(ctx, `SELECT is_active FROM coating_colors WHERE id=$1 AND coating_id=$2 FOR SHARE`, *v.ColorID, v.CoatingID).Scan(&colorActive); errors.Is(err, pgx.ErrNoRows) {
				return VariantRecipe{}, ErrNotFound
			} else if err != nil {
				return VariantRecipe{}, err
			} else if !colorActive {
				return VariantRecipe{}, fmt.Errorf("%w: inactive color cannot be added to a recipe", ErrConflict)
			}
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM product_variant_materials WHERE product_variant_id=$1`, id); err != nil {
		return VariantRecipe{}, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM product_variant_coatings WHERE product_variant_id=$1`, id); err != nil {
		return VariantRecipe{}, err
	}
	for _, v := range in.Materials {
		if _, err := tx.Exec(ctx, `INSERT INTO product_variant_materials(product_id,product_variant_id,material_id,consumption) VALUES($1,$2,$3,$4)`, productID, id, v.MaterialID, v.Consumption); err != nil {
			return VariantRecipe{}, mapDBError(err)
		}
	}
	for _, v := range in.Coatings {
		if _, err := tx.Exec(ctx, `INSERT INTO product_variant_coatings(product_id,product_variant_id,coating_id,color_id,cost_per_item) VALUES($1,$2,$3,$4,$5)`, productID, id, v.CoatingID, v.ColorID, v.CostPerItem); err != nil {
			return VariantRecipe{}, mapDBError(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return VariantRecipe{}, err
	}
	return r.GetVariantRecipe(ctx, id)
}

func buildWhere(f ListFilter) (string, []any) {
	where := []string{"TRUE"}
	args := make([]any, 0, 2)
	if f.Search != "" {
		args = append(args, "%"+f.Search+"%")
		where = append(where, fmt.Sprintf("(name ILIKE $%d)", len(args)))
	}
	if f.Active != nil {
		args = append(args, *f.Active)
		where = append(where, fmt.Sprintf("is_active=$%d", len(args)))
	}
	return strings.Join(where, " AND "), args
}
func scanMaterial(row pgx.Row) (Material, error) {
	var v Material
	err := row.Scan(&v.ID, &v.Name, &v.ThicknessMM, &v.WidthMM, &v.HeightMM, &v.Unit, &v.CurrentPriceTierID, &v.IsActive, &v.CreatedAt, &v.UpdatedAt)
	return v, err
}
func sameNullableString(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func mapDBError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return fmt.Errorf("%w: duplicate name or relationship", ErrConflict)
		case "23503", "23001":
			return fmt.Errorf("%w: referenced record does not exist or is still in use", ErrConflict)
		case "23514", "22P02", "22003":
			return fmt.Errorf("%w: database constraint: %s", ErrInvalid, pgErr.Message)
		case "23P01":
			return fmt.Errorf("%w: material price ranges overlap", ErrConflict)
		}
	}
	return fmt.Errorf("database operation: %w", err)
}
