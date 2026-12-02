-- +goose Up

-- Справочник материалов. Разные размеры и толщины одного материала
-- представлены отдельными записями.
CREATE TABLE materials (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(150) NOT NULL,
    thickness_mm NUMERIC(8, 3),
    width_mm NUMERIC(10, 2),
    height_mm NUMERIC(10, 2),
    unit VARCHAR(20) NOT NULL,
    current_price_tier_id UUID,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT materials_name_not_empty CHECK (length(trim(name)) > 0),
    CONSTRAINT materials_unit_check
        CHECK (unit IN ('sheet', 'm2', 'meter', 'piece', 'gram')),
    CONSTRAINT materials_thickness_positive
        CHECK (thickness_mm IS NULL OR thickness_mm > 0),
    CONSTRAINT materials_width_positive
        CHECK (width_mm IS NULL OR width_mm > 0),
    CONSTRAINT materials_height_positive
        CHECK (height_mm IS NULL OR height_mm > 0)
);

CREATE INDEX materials_active_name_idx
    ON materials (lower(name))
    WHERE is_active = TRUE;

CREATE TRIGGER materials_set_updated_at
BEFORE UPDATE ON materials
FOR EACH ROW
EXECUTE FUNCTION set_updated_at();

-- Цены за единицу материала в зависимости от количества закупки.
-- max_quantity = NULL означает отсутствие верхней границы.
CREATE TABLE material_price_tiers (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    material_id UUID NOT NULL REFERENCES materials(id) ON DELETE RESTRICT,
    min_quantity NUMERIC(14, 4) NOT NULL,
    max_quantity NUMERIC(14, 4),
    unit_price NUMERIC(12, 2) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT material_price_tiers_material_id_id_unique UNIQUE (material_id, id),
    CONSTRAINT material_price_tiers_min_positive CHECK (min_quantity > 0),
    CONSTRAINT material_price_tiers_max_gt_min
        CHECK (max_quantity IS NULL OR max_quantity > min_quantity),
    CONSTRAINT material_price_tiers_price_non_negative CHECK (unit_price >= 0)
);

CREATE INDEX material_price_tiers_material_min_idx
    ON material_price_tiers (material_id, min_quantity);

CREATE TRIGGER material_price_tiers_set_updated_at
BEFORE UPDATE ON material_price_tiers
FOR EACH ROW
EXECUTE FUNCTION set_updated_at();

-- Не допускаем пересечения диапазонов одного материала.
-- Блокировка строки материала сериализует параллельное добавление диапазонов.
-- +goose StatementBegin
CREATE FUNCTION prevent_material_price_tier_overlap()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    PERFORM 1
    FROM materials
    WHERE id = NEW.material_id
    FOR UPDATE;

    IF EXISTS (
        SELECT 1
        FROM material_price_tiers existing
        WHERE existing.material_id = NEW.material_id
          AND existing.id <> NEW.id
          AND (existing.max_quantity IS NULL OR NEW.min_quantity < existing.max_quantity)
          AND (NEW.max_quantity IS NULL OR existing.min_quantity < NEW.max_quantity)
    ) THEN
        RAISE EXCEPTION 'Material price tiers must not overlap for material %', NEW.material_id
            USING ERRCODE = 'exclusion_violation';
    END IF;

    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER material_price_tiers_no_overlap
BEFORE INSERT OR UPDATE OF material_id, min_quantity, max_quantity
ON material_price_tiers
FOR EACH ROW
EXECUTE FUNCTION prevent_material_price_tier_overlap();

-- Выбранный диапазон обязан принадлежать тому же материалу.
ALTER TABLE materials
    ADD CONSTRAINT materials_current_price_tier_fk
    FOREIGN KEY (id, current_price_tier_id)
    REFERENCES material_price_tiers (material_id, id)
    ON DELETE RESTRICT;

-- История хранит снимок диапазона и цены. Связь с исходным диапазоном
-- намеренно не является FK: история должна сохраняться независимо от него.
CREATE TABLE material_price_history (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    material_id UUID NOT NULL REFERENCES materials(id) ON DELETE RESTRICT,
    price_tier_id UUID NOT NULL,
    min_quantity NUMERIC(14, 4) NOT NULL,
    max_quantity NUMERIC(14, 4),
    unit_price NUMERIC(12, 2) NOT NULL,
    changed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT material_price_history_min_positive CHECK (min_quantity > 0),
    CONSTRAINT material_price_history_max_gt_min
        CHECK (max_quantity IS NULL OR max_quantity > min_quantity),
    CONSTRAINT material_price_history_price_non_negative CHECK (unit_price >= 0)
);

CREATE INDEX material_price_history_material_changed_idx
    ON material_price_history (material_id, changed_at DESC, id DESC);

-- При выборе диапазона и при изменении выбранного диапазона записываем снимок.
-- +goose StatementBegin
CREATE FUNCTION record_material_current_price()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
DECLARE
    selected_tier_id UUID;
    selected_material_id UUID;
    selected_min_quantity NUMERIC(14, 4);
    selected_max_quantity NUMERIC(14, 4);
    selected_unit_price NUMERIC(12, 2);
BEGIN
    IF TG_TABLE_NAME = 'materials' THEN
        IF TG_OP = 'UPDATE'
           AND NEW.current_price_tier_id IS NOT DISTINCT FROM OLD.current_price_tier_id THEN
            RETURN NEW;
        END IF;

        selected_tier_id := NEW.current_price_tier_id;
        IF selected_tier_id IS NULL THEN
            RETURN NEW;
        END IF;

        SELECT material_id, min_quantity, max_quantity, unit_price
        INTO selected_material_id, selected_min_quantity, selected_max_quantity, selected_unit_price
        FROM material_price_tiers
        WHERE id = selected_tier_id;

        IF NOT FOUND OR selected_material_id <> NEW.id THEN
            RAISE EXCEPTION 'Selected price tier does not belong to material %', NEW.id
                USING ERRCODE = 'foreign_key_violation';
        END IF;

        INSERT INTO material_price_history (
            material_id, price_tier_id, min_quantity, max_quantity, unit_price
        ) VALUES (
            NEW.id, selected_tier_id, selected_min_quantity, selected_max_quantity, selected_unit_price
        );

        RETURN NEW;
    END IF;

    -- Срабатывает только при фактическом изменении диапазона или цены.
    IF NEW.min_quantity IS NOT DISTINCT FROM OLD.min_quantity
       AND NEW.max_quantity IS NOT DISTINCT FROM OLD.max_quantity
       AND NEW.unit_price IS NOT DISTINCT FROM OLD.unit_price THEN
        RETURN NEW;
    END IF;

    SELECT current_price_tier_id
    INTO selected_tier_id
    FROM materials
    WHERE id = NEW.material_id;

    IF selected_tier_id IS DISTINCT FROM NEW.id THEN
        RETURN NEW;
    END IF;

    INSERT INTO material_price_history (
        material_id, price_tier_id, min_quantity, max_quantity, unit_price
    ) VALUES (
        NEW.material_id, NEW.id, NEW.min_quantity, NEW.max_quantity, NEW.unit_price
    );

    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER materials_current_price_history
AFTER INSERT OR UPDATE OF current_price_tier_id ON materials
FOR EACH ROW
EXECUTE FUNCTION record_material_current_price();

CREATE TRIGGER material_price_tiers_current_price_history
AFTER UPDATE OF min_quantity, max_quantity, unit_price ON material_price_tiers
FOR EACH ROW
EXECUTE FUNCTION record_material_current_price();

-- Справочник покрытий. Цена означает стоимость применения на одном изделии,
-- а не закупочную стоимость упаковки или физическую цену за единицу.
CREATE TABLE coatings (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(150) NOT NULL,
    default_cost_per_item NUMERIC(12, 2) NOT NULL DEFAULT 0,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT coatings_name_not_empty CHECK (length(trim(name)) > 0),
    CONSTRAINT coatings_default_cost_non_negative CHECK (default_cost_per_item >= 0)
);

CREATE UNIQUE INDEX coatings_active_name_unique_idx
    ON coatings (lower(trim(name)))
    WHERE is_active = TRUE;

CREATE TRIGGER coatings_set_updated_at
BEFORE UPDATE ON coatings
FOR EACH ROW
EXECUTE FUNCTION set_updated_at();

-- История изменений стандартной стоимости применения покрытия.
CREATE TABLE coating_price_history (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    coating_id UUID NOT NULL REFERENCES coatings(id) ON DELETE RESTRICT,
    default_cost_per_item NUMERIC(12, 2) NOT NULL,
    changed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT coating_price_history_cost_non_negative CHECK (default_cost_per_item >= 0)
);

CREATE INDEX coating_price_history_coating_changed_idx
    ON coating_price_history (coating_id, changed_at DESC, id DESC);

-- Сохраняем исходную стоимость при создании покрытия и каждое её изменение.
-- +goose StatementBegin
CREATE FUNCTION record_coating_default_cost()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF TG_OP = 'INSERT'
       OR NEW.default_cost_per_item IS DISTINCT FROM OLD.default_cost_per_item THEN
        INSERT INTO coating_price_history (coating_id, default_cost_per_item)
        VALUES (NEW.id, NEW.default_cost_per_item);
    END IF;

    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER coatings_default_cost_history
AFTER INSERT OR UPDATE OF default_cost_per_item ON coatings
FOR EACH ROW
EXECUTE FUNCTION record_coating_default_cost();

-- Цвета доступны только в рамках конкретного покрытия.
CREATE TABLE coating_colors (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    coating_id UUID NOT NULL REFERENCES coatings(id) ON DELETE RESTRICT,
    name VARCHAR(100) NOT NULL,
    hex_color VARCHAR(7),
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT coating_colors_name_not_empty CHECK (length(trim(name)) > 0),
    CONSTRAINT coating_colors_hex_format
        CHECK (hex_color IS NULL OR hex_color ~ '^#[0-9A-Fa-f]{6}$'),
    CONSTRAINT coating_colors_coating_id_id_unique UNIQUE (coating_id, id)
);

CREATE UNIQUE INDEX coating_colors_active_name_unique_idx
    ON coating_colors (coating_id, lower(trim(name)))
    WHERE is_active = TRUE;

CREATE TRIGGER coating_colors_set_updated_at
BEFORE UPDATE ON coating_colors
FOR EACH ROW
EXECUTE FUNCTION set_updated_at();

-- Рецептура материалов конкретного варианта товара.
-- product_id дублируется намеренно: составной FK гарантирует принадлежность
-- варианта товару, а аудит может получить product_id непосредственно из строки.
CREATE TABLE product_variant_materials (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id UUID NOT NULL,
    product_variant_id UUID NOT NULL,
    material_id UUID NOT NULL REFERENCES materials(id) ON DELETE RESTRICT,
    consumption NUMERIC(14, 4) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT product_variant_materials_variant_fk
        FOREIGN KEY (product_id, product_variant_id)
        REFERENCES product_variants (product_id, id)
        ON DELETE CASCADE,
    CONSTRAINT product_variant_materials_consumption_positive CHECK (consumption > 0),
    CONSTRAINT product_variant_materials_variant_material_unique
        UNIQUE (product_variant_id, material_id)
);

CREATE INDEX product_variant_materials_product_id_idx
    ON product_variant_materials (product_id);

CREATE TRIGGER product_variant_materials_set_updated_at
BEFORE UPDATE ON product_variant_materials
FOR EACH ROW
EXECUTE FUNCTION set_updated_at();

-- Рецептура покрытий конкретного варианта товара.
-- Для одного покрытия разрешены разные цвета, но одна запись на каждый цвет;
-- если цвет не задаётся, для этого покрытия допускается только одна запись.
CREATE TABLE product_variant_coatings (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id UUID NOT NULL,
    product_variant_id UUID NOT NULL,
    coating_id UUID NOT NULL REFERENCES coatings(id) ON DELETE RESTRICT,
    color_id UUID,
    cost_per_item NUMERIC(12, 2) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT product_variant_coatings_variant_fk
        FOREIGN KEY (product_id, product_variant_id)
        REFERENCES product_variants (product_id, id)
        ON DELETE CASCADE,
    CONSTRAINT product_variant_coatings_color_fk
        FOREIGN KEY (coating_id, color_id)
        REFERENCES coating_colors (coating_id, id)
        ON DELETE RESTRICT,
    CONSTRAINT product_variant_coatings_cost_non_negative CHECK (cost_per_item >= 0)
);

CREATE UNIQUE INDEX product_variant_coatings_without_color_unique_idx
    ON product_variant_coatings (product_variant_id, coating_id)
    WHERE color_id IS NULL;

CREATE UNIQUE INDEX product_variant_coatings_with_color_unique_idx
    ON product_variant_coatings (product_variant_id, coating_id, color_id)
    WHERE color_id IS NOT NULL;

CREATE INDEX product_variant_coatings_product_id_idx
    ON product_variant_coatings (product_id);

CREATE TRIGGER product_variant_coatings_set_updated_at
BEFORE UPDATE ON product_variant_coatings
FOR EACH ROW
EXECUTE FUNCTION set_updated_at();

-- Изменения рецептур попадают в существующий аудит товара.
-- product_id присутствует в обеих таблицах рецептур, поэтому существующая
-- функция record_product_history() может обрабатывать эти таблицы без изменений.
CREATE TRIGGER product_variant_materials_history
AFTER INSERT OR UPDATE OR DELETE ON product_variant_materials
FOR EACH ROW
EXECUTE FUNCTION record_product_history();

CREATE TRIGGER product_variant_coatings_history
AFTER INSERT OR UPDATE OR DELETE ON product_variant_coatings
FOR EACH ROW
EXECUTE FUNCTION record_product_history();

COMMENT ON TABLE materials IS
    'Справочник материалов с характеристиками и выбранным ценовым диапазоном.';
COMMENT ON TABLE material_price_tiers IS
    'Ценовые диапазоны закупки материала; верхняя граница NULL означает отсутствие ограничения.';
COMMENT ON TABLE material_price_history IS
    'Неизменяемые снимки выбранной цены материала и соответствующего диапазона.';
COMMENT ON TABLE coatings IS
    'Справочник покрытий; default_cost_per_item — стоимость применения на одном изделии.';
COMMENT ON TABLE coating_price_history IS
    'История стандартной стоимости применения покрытия на одном изделии.';
COMMENT ON TABLE coating_colors IS
    'Цвета, доступные для конкретного покрытия.';
COMMENT ON TABLE product_variant_materials IS
    'Расход материалов в рецептуре конкретного варианта товара.';
COMMENT ON TABLE product_variant_coatings IS
    'Стоимость применения покрытий в рецептуре конкретного варианта товара.';

-- +goose Down

DROP TRIGGER IF EXISTS product_variant_coatings_history ON product_variant_coatings;
DROP TRIGGER IF EXISTS product_variant_materials_history ON product_variant_materials;
DROP TRIGGER IF EXISTS product_variant_coatings_set_updated_at ON product_variant_coatings;
DROP TRIGGER IF EXISTS product_variant_materials_set_updated_at ON product_variant_materials;
DROP TRIGGER IF EXISTS coating_colors_set_updated_at ON coating_colors;
DROP TRIGGER IF EXISTS coatings_default_cost_history ON coatings;
DROP TRIGGER IF EXISTS coatings_set_updated_at ON coatings;
DROP TRIGGER IF EXISTS material_price_tiers_current_price_history ON material_price_tiers;
DROP TRIGGER IF EXISTS materials_current_price_history ON materials;
DROP TRIGGER IF EXISTS material_price_tiers_no_overlap ON material_price_tiers;
DROP TRIGGER IF EXISTS material_price_tiers_set_updated_at ON material_price_tiers;
DROP TRIGGER IF EXISTS materials_set_updated_at ON materials;

DROP FUNCTION IF EXISTS record_coating_default_cost();
DROP FUNCTION IF EXISTS record_material_current_price();
DROP FUNCTION IF EXISTS prevent_material_price_tier_overlap();

DROP TABLE IF EXISTS product_variant_coatings;
DROP TABLE IF EXISTS product_variant_materials;
DROP TABLE IF EXISTS coating_colors;
DROP TABLE IF EXISTS coating_price_history;
DROP TABLE IF EXISTS coatings;
DROP TABLE IF EXISTS material_price_history;

ALTER TABLE materials
    DROP CONSTRAINT IF EXISTS materials_current_price_tier_fk;

DROP TABLE IF EXISTS material_price_tiers;
DROP TABLE IF EXISTS materials;
