-- +goose Up
-- Базовая инфраструктура БД: общая функция для автоматического updated_at.
-- gen_random_uuid() встроена в PostgreSQL 13+, поэтому расширение pgcrypto не требуется.

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION set_updated_at()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    NEW.updated_at = NOW();
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

COMMENT ON FUNCTION set_updated_at() IS
    'Автоматически обновляет updated_at перед изменением строки.';

-- +goose Down
DROP FUNCTION IF EXISTS set_updated_at();
