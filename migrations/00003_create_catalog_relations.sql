-- +goose Up

CREATE TABLE product_categories (
    product_id UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    category_id UUID NOT NULL REFERENCES categories(id) ON DELETE RESTRICT,
    is_primary BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    PRIMARY KEY (product_id, category_id)
);

-- Один товар может быть связан со многими категориями,
-- но основной категорией может быть не более одной.
CREATE UNIQUE INDEX product_categories_one_primary_idx
    ON product_categories (product_id)
    WHERE is_primary = TRUE;

CREATE INDEX product_categories_category_id_idx
    ON product_categories (category_id);

CREATE TABLE product_images (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    image_url TEXT NOT NULL,
    alt_text VARCHAR(250),
    sort_order INTEGER NOT NULL DEFAULT 0,
    is_primary BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT product_images_url_not_empty CHECK (length(trim(image_url)) > 0),
    CONSTRAINT product_images_sort_order_non_negative CHECK (sort_order >= 0)
);

CREATE INDEX product_images_product_sort_idx
    ON product_images (product_id, sort_order, created_at);

CREATE UNIQUE INDEX product_images_one_primary_idx
    ON product_images (product_id)
    WHERE is_primary = TRUE;

CREATE TABLE product_slug_history (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id UUID NOT NULL REFERENCES products(id) ON DELETE RESTRICT,
    old_slug VARCHAR(220) NOT NULL,
    changed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT product_slug_history_old_slug_not_empty
        CHECK (length(trim(old_slug)) > 0)
);

CREATE UNIQUE INDEX product_slug_history_old_slug_unique_idx
    ON product_slug_history (lower(old_slug));

CREATE INDEX product_slug_history_product_id_idx
    ON product_slug_history (product_id);

COMMENT ON TABLE product_categories IS
    'Связь товаров с конечными категориями. Ровно одна основная категория проверяется бизнес-логикой при публикации.';
COMMENT ON TABLE product_images IS
    'Изображения товара с порядком отображения и признаком главного изображения.';
COMMENT ON TABLE product_slug_history IS
    'История старых slug опубликованных товаров для последующей настройки перенаправлений.';

-- +goose Down

DROP TABLE IF EXISTS product_slug_history;
DROP TABLE IF EXISTS product_images;
DROP TABLE IF EXISTS product_categories;
