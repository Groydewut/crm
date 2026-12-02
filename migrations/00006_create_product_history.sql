-- +goose Up

CREATE TABLE product_history (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id UUID NOT NULL REFERENCES products(id) ON DELETE RESTRICT,
    event_type VARCHAR(10) NOT NULL,
    entity_type VARCHAR(40) NOT NULL,
    entity_id TEXT NOT NULL,
    old_data JSONB,
    new_data JSONB,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT product_history_event_type_check
        CHECK (event_type IN ('INSERT', 'UPDATE', 'DELETE'))
);

CREATE INDEX product_history_product_created_idx
    ON product_history (product_id, created_at DESC, id DESC);

-- Универсальный триггер сохраняет состояние изменённой записи до и после
-- операции. Для связанных таблиц product_id извлекается из самой записи,
-- а для значений характеристик и SKU определяется через родительскую сущность.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION record_product_history()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
DECLARE
    old_row JSONB;
    new_row JSONB;
    row_data JSONB;
    product_id_value UUID;
    entity_id_value TEXT;
BEGIN
    IF TG_OP = 'DELETE' THEN
        old_row := to_jsonb(OLD);
        row_data := old_row;
    ELSIF TG_OP = 'INSERT' THEN
        new_row := to_jsonb(NEW);
        row_data := new_row;
    ELSE
        old_row := to_jsonb(OLD);
        new_row := to_jsonb(NEW);
        row_data := new_row;
    END IF;

    IF TG_TABLE_NAME = 'products' THEN
        product_id_value := (row_data->>'id')::UUID;
    ELSIF TG_TABLE_NAME = 'catalog_skus' THEN
        IF row_data->>'product_id' IS NOT NULL THEN
            product_id_value := (row_data->>'product_id')::UUID;
        ELSE
            SELECT product_id INTO product_id_value
            FROM product_variants
            WHERE id = (row_data->>'variant_id')::UUID;
        END IF;
    ELSIF TG_TABLE_NAME = 'product_option_values' THEN
        SELECT product_id INTO product_id_value
        FROM product_options
        WHERE id = (row_data->>'option_id')::UUID;
    ELSE
        product_id_value := (row_data->>'product_id')::UUID;
    END IF;

    IF TG_TABLE_NAME = 'product_categories' THEN
        entity_id_value := (row_data->>'product_id') || ':' || (row_data->>'category_id');
    ELSIF TG_TABLE_NAME = 'product_variant_options' THEN
        entity_id_value := (row_data->>'variant_id') || ':' || (row_data->>'option_id');
    ELSE
        entity_id_value := COALESCE(row_data->>'id', row_data->>'variant_id', row_data->>'option_id', 'unknown');
    END IF;

    INSERT INTO product_history (
        product_id, event_type, entity_type, entity_id, old_data, new_data
    ) VALUES (
        product_id_value,
        TG_OP,
        TG_TABLE_NAME,
        entity_id_value,
        old_row,
        new_row
    );

    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER products_history
AFTER INSERT OR UPDATE OR DELETE ON products
FOR EACH ROW EXECUTE FUNCTION record_product_history();

CREATE TRIGGER catalog_skus_history
AFTER INSERT OR UPDATE OR DELETE ON catalog_skus
FOR EACH ROW EXECUTE FUNCTION record_product_history();

CREATE TRIGGER product_variants_history
AFTER INSERT OR UPDATE OR DELETE ON product_variants
FOR EACH ROW EXECUTE FUNCTION record_product_history();

CREATE TRIGGER product_options_history
AFTER INSERT OR UPDATE OR DELETE ON product_options
FOR EACH ROW EXECUTE FUNCTION record_product_history();

CREATE TRIGGER product_option_values_history
AFTER INSERT OR UPDATE OR DELETE ON product_option_values
FOR EACH ROW EXECUTE FUNCTION record_product_history();

CREATE TRIGGER product_variant_options_history
AFTER INSERT OR UPDATE OR DELETE ON product_variant_options
FOR EACH ROW EXECUTE FUNCTION record_product_history();

CREATE TRIGGER product_images_history
AFTER INSERT OR UPDATE OR DELETE ON product_images
FOR EACH ROW EXECUTE FUNCTION record_product_history();

CREATE TRIGGER product_categories_history
AFTER INSERT OR UPDATE OR DELETE ON product_categories
FOR EACH ROW EXECUTE FUNCTION record_product_history();

COMMENT ON TABLE product_history IS
    'Аудит изменений товара и связанных сущностей; old_data/new_data содержат JSONB-снимки записи.';

-- +goose Down

DROP TRIGGER IF EXISTS product_categories_history ON product_categories;
DROP TRIGGER IF EXISTS product_images_history ON product_images;
DROP TRIGGER IF EXISTS product_variant_options_history ON product_variant_options;
DROP TRIGGER IF EXISTS product_option_values_history ON product_option_values;
DROP TRIGGER IF EXISTS product_options_history ON product_options;
DROP TRIGGER IF EXISTS product_variants_history ON product_variants;
DROP TRIGGER IF EXISTS catalog_skus_history ON catalog_skus;
DROP TRIGGER IF EXISTS products_history ON products;
DROP FUNCTION IF EXISTS record_product_history();
DROP TABLE IF EXISTS product_history;
