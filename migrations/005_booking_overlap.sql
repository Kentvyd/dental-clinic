-- Выполнять один раз на существующей БД после резервного копирования.
-- Если есть пересечения, вся транзакция откатится; исправьте данные вручную.
BEGIN;
CREATE EXTENSION IF NOT EXISTS btree_gist;
-- Полуоткрытые интервалы [начало, конец): соседние приёмы не конфликтуют.
ALTER TABLE appointments ADD CONSTRAINT ex_doctor_overlap
    EXCLUDE USING gist (doctor_id WITH =, tstzrange(starts_at, ends_at, '[)') WITH &&)
    WHERE (status IN ('scheduled', 'completed'));
ALTER TABLE appointments ADD CONSTRAINT ex_patient_overlap
    EXCLUDE USING gist (patient_id WITH =, tstzrange(starts_at, ends_at, '[)') WITH &&)
    WHERE (status IN ('scheduled', 'completed'));
DROP INDEX IF EXISTS uq_doctor_slot;
COMMIT;
