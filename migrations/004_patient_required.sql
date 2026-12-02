-- Сначала заполните отсутствующие данные реальными сведениями пациента.
-- Миграция не придумывает даты рождения или пол.
BEGIN;
ALTER TABLE patients ALTER COLUMN birth_date SET NOT NULL;
ALTER TABLE patients ALTER COLUMN gender SET NOT NULL;
COMMIT;
