-- +goose Up

CREATE TABLE categories (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    parent_id UUID NULL REFERENCES categories(id) ON DELETE RESTRICT,
    name VARCHAR(150) NOT NULL,
    slug VARCHAR(180) NOT NULL,
    description TEXT,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    sort_order INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT categories_name_not_empty CHECK (length(trim(name)) > 0),
    CONSTRAINT categories_slug_not_empty CHECK (length(trim(slug)) > 0),
    CONSTRAINT categories_sort_order_non_negative CHECK (sort_order >= 0),
    CONSTRAINT categories_not_own_parent CHECK (parent_id IS NULL OR parent_id <> id)
);

CREATE UNIQUE INDEX categories_slug_unique_idx
    ON categories (lower(slug));

CREATE INDEX categories_parent_id_idx
    ON categories (parent_id);

CREATE TRIGGER categories_set_updated_at
BEFORE UPDATE ON categories
FOR EACH ROW
EXECUTE FUNCTION set_updated_at();

CREATE TABLE products (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    sku VARCHAR(80) NOT NULL,
    slug VARCHAR(220) NOT NULL,
    name VARCHAR(200) NOT NULL,
    description TEXT,
    product_type VARCHAR(20) NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'draft',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT products_sku_not_empty CHECK (length(trim(sku)) > 0),
    CONSTRAINT products_slug_not_empty CHECK (length(trim(slug)) > 0),
    CONSTRAINT products_name_not_empty CHECK (length(trim(name)) > 0),
    CONSTRAINT products_type_check CHECK (product_type IN ('configurable', 'ready')),
    CONSTRAINT products_status_check CHECK (status IN ('draft', 'published', 'archived'))
);

CREATE UNIQUE INDEX products_sku_unique_idx
    ON products (upper(sku));

CREATE UNIQUE INDEX products_slug_unique_idx
    ON products (lower(slug));

CREATE INDEX products_status_idx
    ON products (status);

CREATE TRIGGER products_set_updated_at
BEFORE UPDATE ON products
FOR EACH ROW
EXECUTE FUNCTION set_updated_at();

-- Ограничиваем вложенность категорий двумя уровнями:
-- категория верхнего уровня может быть родителем, подкатегория — нет.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION check_category_depth()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF NEW.parent_id IS NOT NULL
       AND (
           EXISTS (
               SELECT 1
               FROM categories parent
               WHERE parent.id = NEW.parent_id
                 AND parent.parent_id IS NOT NULL
           )
           OR EXISTS (
               SELECT 1
               FROM categories child
               WHERE child.parent_id = NEW.id
           )
       )
    THEN
        RAISE EXCEPTION 'Category nesting is limited to two levels'
            USING ERRCODE = 'check_violation';
    END IF;

    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER categories_check_depth
BEFORE INSERT OR UPDATE OF parent_id ON categories
FOR EACH ROW
EXECUTE FUNCTION check_category_depth();

COMMENT ON TABLE categories IS
    'Категории каталога. Максимальная глубина вложенности — два уровня.';
COMMENT ON TABLE products IS
    'Внутренние товары; сущности объявлений внешних площадок хранятся отдельно.';

-- +goose Down

DROP TABLE IF EXISTS products;
DROP FUNCTION IF EXISTS check_category_depth();
DROP TABLE IF EXISTS categories;
