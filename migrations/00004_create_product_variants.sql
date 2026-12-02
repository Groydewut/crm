-- +goose Up

-- Каталог товаров: базовая цена и варианты.
-- Существующие products.sku переносятся в общий реестр catalog_skus.
-- Для каждого существующего товара создаётся первый вариант с суффиксом -V01.

ALTER TABLE products
    ADD COLUMN base_price NUMERIC(12, 2);

ALTER TABLE products
    ADD CONSTRAINT products_base_price_non_negative
    CHECK (base_price IS NULL OR base_price >= 0);

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM products WHERE length(trim(sku)) > 76) THEN
        RAISE EXCEPTION 'Cannot migrate products: a product SKU exceeds 76 characters; shorten it before applying migration 00004';
    END IF;
END;
$$;
-- +goose StatementEnd

CREATE TABLE product_variants (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    sku_number INTEGER NOT NULL,
    name_override VARCHAR(200),
    price_adjustment NUMERIC(12, 2) NOT NULL DEFAULT 0,
    is_default BOOLEAN NOT NULL DEFAULT FALSE,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    archived_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT product_variants_sku_number_positive CHECK (sku_number > 0),
    CONSTRAINT product_variants_name_override_not_empty
        CHECK (name_override IS NULL OR length(trim(name_override)) > 0),
    CONSTRAINT product_variants_default_must_be_active
        CHECK (NOT is_default OR (is_active AND archived_at IS NULL)),
    CONSTRAINT product_variants_archived_inactive
        CHECK (archived_at IS NULL OR is_active = FALSE),
    CONSTRAINT product_variants_product_id_id_unique UNIQUE (product_id, id),
    CONSTRAINT product_variants_product_sku_number_unique UNIQUE (product_id, sku_number)
);

CREATE INDEX product_variants_product_id_idx
    ON product_variants (product_id);

CREATE INDEX product_variants_active_idx
    ON product_variants (product_id, is_active)
    WHERE archived_at IS NULL;

CREATE UNIQUE INDEX product_variants_one_default_idx
    ON product_variants (product_id)
    WHERE is_default = TRUE;

CREATE TRIGGER product_variants_set_updated_at
BEFORE UPDATE ON product_variants
FOR EACH ROW
EXECUTE FUNCTION set_updated_at();

CREATE TABLE catalog_skus (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    sku VARCHAR(80) NOT NULL,
    product_id UUID REFERENCES products(id) ON DELETE CASCADE,
    variant_id UUID REFERENCES product_variants(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT catalog_skus_sku_not_empty CHECK (length(trim(sku)) > 0),
    CONSTRAINT catalog_skus_sku_trimmed CHECK (sku = trim(sku)),
    CONSTRAINT catalog_skus_exactly_one_owner
        CHECK ((product_id IS NOT NULL)::INTEGER + (variant_id IS NOT NULL)::INTEGER = 1),
    -- Для SKU товара оставляем место под суффикс -V01.
    CONSTRAINT catalog_skus_product_sku_length
        CHECK (product_id IS NULL OR length(sku) <= 76)
);

CREATE UNIQUE INDEX catalog_skus_normalized_unique_idx
    ON catalog_skus (upper(trim(sku)));

CREATE UNIQUE INDEX catalog_skus_product_owner_unique_idx
    ON catalog_skus (product_id)
    WHERE product_id IS NOT NULL;

CREATE UNIQUE INDEX catalog_skus_variant_owner_unique_idx
    ON catalog_skus (variant_id)
    WHERE variant_id IS NOT NULL;

CREATE TABLE product_options (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    name VARCHAR(100) NOT NULL,
    is_required BOOLEAN NOT NULL DEFAULT FALSE,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    sort_order INTEGER NOT NULL DEFAULT 0,
    archived_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT product_options_name_not_empty CHECK (length(trim(name)) > 0),
    CONSTRAINT product_options_sort_order_non_negative CHECK (sort_order >= 0),
    CONSTRAINT product_options_archived_state
        CHECK (archived_at IS NULL OR (is_active = FALSE AND is_required = FALSE)),
    CONSTRAINT product_options_product_id_id_unique UNIQUE (product_id, id)
);

CREATE UNIQUE INDEX product_options_active_name_unique_idx
    ON product_options (product_id, lower(trim(name)))
    WHERE archived_at IS NULL;

CREATE INDEX product_options_product_sort_idx
    ON product_options (product_id, sort_order, created_at);

CREATE TRIGGER product_options_set_updated_at
BEFORE UPDATE ON product_options
FOR EACH ROW
EXECUTE FUNCTION set_updated_at();

CREATE TABLE product_option_values (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    option_id UUID NOT NULL REFERENCES product_options(id) ON DELETE RESTRICT,
    value VARCHAR(150) NOT NULL,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    sort_order INTEGER NOT NULL DEFAULT 0,
    archived_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT product_option_values_value_not_empty CHECK (length(trim(value)) > 0),
    CONSTRAINT product_option_values_sort_order_non_negative CHECK (sort_order >= 0),
    CONSTRAINT product_option_values_archived_inactive
        CHECK (archived_at IS NULL OR is_active = FALSE),
    CONSTRAINT product_option_values_option_id_id_unique UNIQUE (option_id, id)
);

CREATE UNIQUE INDEX product_option_values_active_value_unique_idx
    ON product_option_values (option_id, lower(trim(value)))
    WHERE archived_at IS NULL;

CREATE INDEX product_option_values_option_sort_idx
    ON product_option_values (option_id, sort_order, created_at);

CREATE TRIGGER product_option_values_set_updated_at
BEFORE UPDATE ON product_option_values
FOR EACH ROW
EXECUTE FUNCTION set_updated_at();

CREATE TABLE product_variant_options (
    variant_id UUID NOT NULL,
    product_id UUID NOT NULL,
    option_id UUID NOT NULL,
    option_value_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT product_variant_options_pk PRIMARY KEY (variant_id, option_id),
    CONSTRAINT product_variant_options_variant_product_fk
        FOREIGN KEY (product_id, variant_id)
        REFERENCES product_variants (product_id, id)
        ON DELETE CASCADE,
    CONSTRAINT product_variant_options_option_product_fk
        FOREIGN KEY (product_id, option_id)
        REFERENCES product_options (product_id, id)
        ON DELETE RESTRICT,
    CONSTRAINT product_variant_options_value_option_fk
        FOREIGN KEY (option_id, option_value_id)
        REFERENCES product_option_values (option_id, id)
        ON DELETE RESTRICT
);

CREATE INDEX product_variant_options_option_value_idx
    ON product_variant_options (option_id, option_value_id);

-- Переносим SKU товаров. Индекс нормализованной уникальности сразу проверяет
-- коллизии между существующими SKU и будущими SKU вариантов.
INSERT INTO catalog_skus (sku, product_id)
SELECT trim(p.sku), p.id
FROM products AS p;

-- Создаём первый вариант для каждого уже существующего товара.
-- name_override сохраняет название товара как явное название исходного варианта:
-- для новых вариантов без характеристик name_override будет обязательным.
INSERT INTO product_variants (
    product_id,
    sku_number,
    name_override,
    is_default,
    is_active
)
SELECT
    p.id,
    1,
    p.name,
    TRUE,
    TRUE
FROM products AS p;

-- Регистрируем SKU первых вариантов. При конфликте с SKU любого товара
-- или другого варианта миграция завершится ошибкой, а транзакция откатится.
INSERT INTO catalog_skus (sku, variant_id)
SELECT
    trim(p.sku) || '-V01',
    pv.id
FROM products AS p
JOIN product_variants AS pv
    ON pv.product_id = p.id
   AND pv.sku_number = 1;

-- Старый столбец больше не является источником SKU.
DROP INDEX products_sku_unique_idx;
ALTER TABLE products
    DROP CONSTRAINT products_sku_not_empty;
ALTER TABLE products
    DROP COLUMN sku;

-- Проверяем обязательность SKU для каждого товара и варианта отложенными
-- constraint triggers: создание сущности и её SKU выполняется одной транзакцией.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION ensure_product_has_catalog_sku()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM products WHERE id = NEW.id)
       AND NOT EXISTS (
           SELECT 1
           FROM catalog_skus
           WHERE product_id = NEW.id
       )
    THEN
        RAISE EXCEPTION 'Product % must have exactly one catalog SKU', NEW.id
            USING ERRCODE = 'check_violation';
    END IF;

    RETURN NULL;
END;
$$;

CREATE OR REPLACE FUNCTION ensure_variant_has_catalog_sku()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM product_variants WHERE id = NEW.id)
       AND NOT EXISTS (
           SELECT 1
           FROM catalog_skus
           WHERE variant_id = NEW.id
       )
    THEN
        RAISE EXCEPTION 'Product variant % must have exactly one catalog SKU', NEW.id
            USING ERRCODE = 'check_violation';
    END IF;

    RETURN NULL;
END;
$$;

CREATE OR REPLACE FUNCTION ensure_catalog_sku_not_removed()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF OLD.product_id IS NOT NULL
       AND EXISTS (SELECT 1 FROM products WHERE id = OLD.product_id)
       AND NOT EXISTS (
           SELECT 1 FROM catalog_skus WHERE product_id = OLD.product_id
       )
    THEN
        RAISE EXCEPTION 'Product % cannot exist without a catalog SKU', OLD.product_id
            USING ERRCODE = 'check_violation';
    END IF;

    IF OLD.variant_id IS NOT NULL
       AND EXISTS (SELECT 1 FROM product_variants WHERE id = OLD.variant_id)
       AND NOT EXISTS (
           SELECT 1 FROM catalog_skus WHERE variant_id = OLD.variant_id
       )
    THEN
        RAISE EXCEPTION 'Product variant % cannot exist without a catalog SKU', OLD.variant_id
            USING ERRCODE = 'check_violation';
    END IF;

    RETURN NULL;
END;
$$;

CREATE OR REPLACE FUNCTION ensure_product_has_one_default_variant()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
DECLARE
    target_product_id UUID;
    default_count INTEGER;
BEGIN
    IF TG_TABLE_NAME = 'products' THEN
        target_product_id := NEW.id;
    ELSIF TG_OP = 'DELETE' THEN
        target_product_id := OLD.product_id;
    ELSE
        target_product_id := NEW.product_id;
    END IF;

    IF NOT EXISTS (SELECT 1 FROM products WHERE id = target_product_id) THEN
        RETURN NULL;
    END IF;

    SELECT count(*)
    INTO default_count
    FROM product_variants
    WHERE product_id = target_product_id
      AND is_default = TRUE
      AND is_active = TRUE
      AND archived_at IS NULL;

    IF default_count <> 1 THEN
        RAISE EXCEPTION 'Product % must have exactly one active default variant', target_product_id
            USING ERRCODE = 'check_violation';
    END IF;

    RETURN NULL;
END;
$$;

CREATE OR REPLACE FUNCTION ensure_variant_has_name()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
DECLARE
    target_variant_id UUID;
BEGIN
    IF TG_TABLE_NAME = 'product_variants' THEN
        target_variant_id := NEW.id;
    ELSIF TG_OP = 'DELETE' THEN
        target_variant_id := OLD.variant_id;
    ELSE
        target_variant_id := NEW.variant_id;
    END IF;

    IF EXISTS (
        SELECT 1 FROM product_variants WHERE id = target_variant_id
    )
    AND NOT EXISTS (
        SELECT 1
        FROM product_variants pv
        WHERE pv.id = target_variant_id
          AND pv.name_override IS NOT NULL
          AND length(trim(pv.name_override)) > 0
    )
    AND NOT EXISTS (
        SELECT 1
        FROM product_variant_options pvo
        WHERE pvo.variant_id = target_variant_id
    )
    THEN
        RAISE EXCEPTION 'Product variant % must have a name override or at least one characteristic', target_variant_id
            USING ERRCODE = 'check_violation';
    END IF;

    RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE CONSTRAINT TRIGGER products_require_catalog_sku
AFTER INSERT OR UPDATE ON products
DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW
EXECUTE FUNCTION ensure_product_has_catalog_sku();

CREATE CONSTRAINT TRIGGER product_variants_require_catalog_sku
AFTER INSERT OR UPDATE ON product_variants
DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW
EXECUTE FUNCTION ensure_variant_has_catalog_sku();

CREATE CONSTRAINT TRIGGER catalog_skus_cannot_be_removed_while_owner_exists
AFTER UPDATE OR DELETE ON catalog_skus
DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW
EXECUTE FUNCTION ensure_catalog_sku_not_removed();

CREATE CONSTRAINT TRIGGER products_require_one_default_variant
AFTER INSERT OR UPDATE ON products
DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW
EXECUTE FUNCTION ensure_product_has_one_default_variant();

CREATE CONSTRAINT TRIGGER product_variants_preserve_one_default
AFTER INSERT OR UPDATE OR DELETE ON product_variants
DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW
EXECUTE FUNCTION ensure_product_has_one_default_variant();

CREATE CONSTRAINT TRIGGER product_variants_require_name
AFTER INSERT OR UPDATE ON product_variants
DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW
EXECUTE FUNCTION ensure_variant_has_name();

CREATE CONSTRAINT TRIGGER product_variant_options_require_name
AFTER INSERT OR UPDATE OR DELETE ON product_variant_options
DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW
EXECUTE FUNCTION ensure_variant_has_name();

-- Защищаем историю: название используемой характеристики/значения нельзя
-- переписать задним числом. Нужно архивировать старое и создать новое.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION prevent_used_option_rename()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF NEW.name IS DISTINCT FROM OLD.name
       AND EXISTS (
           SELECT 1
           FROM product_option_values pov
           JOIN product_variant_options pvo
             ON pvo.option_id = pov.option_id
            AND pvo.option_value_id = pov.id
           WHERE pov.option_id = OLD.id
       )
    THEN
        RAISE EXCEPTION 'Used product option % cannot be renamed; archive it and create a new option', OLD.id
            USING ERRCODE = 'check_violation';
    END IF;

    RETURN NEW;
END;
$$;

CREATE OR REPLACE FUNCTION prevent_used_option_value_rename()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF NEW.value IS DISTINCT FROM OLD.value
       AND EXISTS (
           SELECT 1
           FROM product_variant_options
           WHERE option_id = OLD.option_id
             AND option_value_id = OLD.id
       )
    THEN
        RAISE EXCEPTION 'Used product option value % cannot be renamed; archive it and create a new value', OLD.id
            USING ERRCODE = 'check_violation';
    END IF;

    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER product_options_prevent_used_rename
BEFORE UPDATE OF name ON product_options
FOR EACH ROW
EXECUTE FUNCTION prevent_used_option_rename();

CREATE TRIGGER product_option_values_prevent_used_rename
BEFORE UPDATE OF value ON product_option_values
FOR EACH ROW
EXECUTE FUNCTION prevent_used_option_value_rename();

-- Идентификаторы владельца и порядковый номер SKU не меняются после создания.
-- Для изменения состава варианта удаляется/добавляется связь, а не переносится
-- существующая связь между вариантами.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION prevent_catalog_identity_change()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF TG_TABLE_NAME = 'product_variants' THEN
        IF NEW.product_id IS DISTINCT FROM OLD.product_id
           OR NEW.sku_number IS DISTINCT FROM OLD.sku_number THEN
            RAISE EXCEPTION 'Product variant product_id and sku_number are immutable'
                USING ERRCODE = 'check_violation';
        END IF;
    ELSIF TG_TABLE_NAME = 'product_options' THEN
        IF NEW.product_id IS DISTINCT FROM OLD.product_id THEN
            RAISE EXCEPTION 'Product option product_id is immutable'
                USING ERRCODE = 'check_violation';
        END IF;
    ELSIF TG_TABLE_NAME = 'product_option_values' THEN
        IF NEW.option_id IS DISTINCT FROM OLD.option_id THEN
            RAISE EXCEPTION 'Product option value option_id is immutable'
                USING ERRCODE = 'check_violation';
        END IF;
    ELSIF TG_TABLE_NAME = 'product_variant_options' THEN
        IF NEW.variant_id IS DISTINCT FROM OLD.variant_id
           OR NEW.product_id IS DISTINCT FROM OLD.product_id THEN
            RAISE EXCEPTION 'Product variant option ownership is immutable'
                USING ERRCODE = 'check_violation';
        END IF;
    END IF;

    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER product_variants_identity_immutable
BEFORE UPDATE OF product_id, sku_number ON product_variants
FOR EACH ROW EXECUTE FUNCTION prevent_catalog_identity_change();

CREATE TRIGGER product_options_product_immutable
BEFORE UPDATE OF product_id ON product_options
FOR EACH ROW EXECUTE FUNCTION prevent_catalog_identity_change();

CREATE TRIGGER product_option_values_option_immutable
BEFORE UPDATE OF option_id ON product_option_values
FOR EACH ROW EXECUTE FUNCTION prevent_catalog_identity_change();

CREATE TRIGGER product_variant_options_owner_immutable
BEFORE UPDATE OF variant_id, product_id ON product_variant_options
FOR EACH ROW EXECUTE FUNCTION prevent_catalog_identity_change();

COMMENT ON TABLE product_variants IS
    'Предварительно определённые варианты внутреннего товара. Склад и заказы должны ссылаться на вариант.';
COMMENT ON TABLE catalog_skus IS
    'Глобальный реестр SKU: каждый SKU принадлежит ровно одному товару или одному варианту.';
COMMENT ON TABLE product_options IS
    'Группы характеристик товара; архивирование сохраняет историю использованных характеристик.';
COMMENT ON TABLE product_option_values IS
    'Значения характеристик; архивирование сохраняет историю использованных значений.';
COMMENT ON TABLE product_variant_options IS
    'Характеристики конкретного варианта; составной FK не позволяет смешивать товары и их опции.';

-- +goose Down

-- Восстанавливаем прежнее поле products.sku до удаления реестра SKU.
ALTER TABLE products
    ADD COLUMN sku VARCHAR(80);

UPDATE products AS p
SET sku = s.sku
FROM catalog_skus AS s
WHERE s.product_id = p.id;

ALTER TABLE products
    ALTER COLUMN sku SET NOT NULL;

ALTER TABLE products
    ADD CONSTRAINT products_sku_not_empty
    CHECK (length(trim(sku)) > 0);

CREATE UNIQUE INDEX products_sku_unique_idx
    ON products (upper(sku));

DROP TRIGGER IF EXISTS product_variant_options_require_name ON product_variant_options;
DROP TRIGGER IF EXISTS product_variants_require_name ON product_variants;
DROP TRIGGER IF EXISTS product_variants_preserve_one_default ON product_variants;
DROP TRIGGER IF EXISTS products_require_one_default_variant ON products;
DROP TRIGGER IF EXISTS catalog_skus_cannot_be_removed_while_owner_exists ON catalog_skus;
DROP TRIGGER IF EXISTS product_variants_require_catalog_sku ON product_variants;
DROP TRIGGER IF EXISTS products_require_catalog_sku ON products;
DROP TRIGGER IF EXISTS product_variant_options_owner_immutable ON product_variant_options;
DROP TRIGGER IF EXISTS product_option_values_option_immutable ON product_option_values;
DROP TRIGGER IF EXISTS product_options_product_immutable ON product_options;
DROP TRIGGER IF EXISTS product_variants_identity_immutable ON product_variants;
DROP TRIGGER IF EXISTS product_option_values_prevent_used_rename ON product_option_values;
DROP TRIGGER IF EXISTS product_options_prevent_used_rename ON product_options;

DROP FUNCTION IF EXISTS prevent_catalog_identity_change();
DROP FUNCTION IF EXISTS prevent_used_option_value_rename();
DROP FUNCTION IF EXISTS prevent_used_option_rename();
DROP FUNCTION IF EXISTS ensure_variant_has_name();
DROP FUNCTION IF EXISTS ensure_product_has_one_default_variant();
DROP FUNCTION IF EXISTS ensure_catalog_sku_not_removed();
DROP FUNCTION IF EXISTS ensure_variant_has_catalog_sku();
DROP FUNCTION IF EXISTS ensure_product_has_catalog_sku();

DROP TABLE IF EXISTS product_variant_options;
DROP TABLE IF EXISTS product_option_values;
DROP TABLE IF EXISTS product_options;
DROP TABLE IF EXISTS catalog_skus;
DROP TABLE IF EXISTS product_variants;

ALTER TABLE products
    DROP CONSTRAINT products_base_price_non_negative;
ALTER TABLE products
    DROP COLUMN base_price;
