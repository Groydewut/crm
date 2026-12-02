-- +goose Up

-- Название варианта теперь вычисляется при чтении из названия товара и назначенных характеристик.
-- Поэтому отдельное name_override или хотя бы одна характеристика больше не обязательны.
DROP TRIGGER IF EXISTS product_variant_options_require_name ON product_variant_options;
DROP TRIGGER IF EXISTS product_variants_require_name ON product_variants;
DROP FUNCTION IF EXISTS ensure_variant_has_name();

-- Для стандартных вариантов, у которых name_override просто копировал название
-- товара при создании, убираем дублирование. Теперь они всегда используют актуальное products.name.
UPDATE product_variants pv
SET name_override = NULL
FROM products p
WHERE p.id = pv.product_id
  AND pv.is_default = TRUE
  AND pv.name_override = p.name;

-- +goose Down

-- Перед восстановлением старого ограничения заполняем запасное название там,
-- где оно отсутствует и нет назначенных характеристик.
UPDATE product_variants pv
SET name_override = p.name
FROM products p
WHERE p.id = pv.product_id
  AND pv.name_override IS NULL
  AND NOT EXISTS (
      SELECT 1 FROM product_variant_options pvo WHERE pvo.variant_id = pv.id
  );

-- +goose StatementBegin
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

    IF EXISTS (SELECT 1 FROM product_variants WHERE id = target_variant_id)
    AND NOT EXISTS (
        SELECT 1 FROM product_variants pv
        WHERE pv.id = target_variant_id
          AND pv.name_override IS NOT NULL
          AND length(trim(pv.name_override)) > 0
    )
    AND NOT EXISTS (
        SELECT 1 FROM product_variant_options pvo
        WHERE pvo.variant_id = target_variant_id
    ) THEN
        RAISE EXCEPTION 'Product variant % must have a name override or at least one characteristic', target_variant_id
            USING ERRCODE = 'check_violation';
    END IF;

    RETURN NULL;
END;
$$;
-- +goose StatementEnd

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
