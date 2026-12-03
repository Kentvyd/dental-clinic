-- Стоматологическая клиника: схема БД PostgreSQL + тестовые данные
-- Запуск: psql -U postgres -d dental -f migrations/schema.sql
-- Все тестовые пользователи имеют пароль: password123

CREATE EXTENSION IF NOT EXISTS btree_gist;
CREATE EXTENSION IF NOT EXISTS pgcrypto;  -- для bcrypt-хешей в тестовых данных

DROP TABLE IF EXISTS schedule_events, reviews, visit_services, visit_records, tooth_states,
    appointments, doctor_schedules, services, patients, doctors,
    specializations, users CASCADE;

-- ---------- Пользователи и роли ----------
CREATE TABLE users (
    id            SERIAL PRIMARY KEY,
    email         VARCHAR(255) NOT NULL UNIQUE,
    password_hash VARCHAR(100) NOT NULL,
    full_name     VARCHAR(150) NOT NULL,
    phone         VARCHAR(20),
    role          VARCHAR(10)  NOT NULL CHECK (role IN ('patient', 'doctor', 'admin')),
    created_at    TIMESTAMPTZ  NOT NULL DEFAULT now()
);

CREATE TABLE specializations (
    id   SERIAL PRIMARY KEY,
    name VARCHAR(100) NOT NULL UNIQUE
);

CREATE TABLE doctors (
    id                SERIAL PRIMARY KEY,
    user_id           INT NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
    specialization_id INT NOT NULL REFERENCES specializations(id),
    experience_years  SMALLINT NOT NULL DEFAULT 0 CHECK (experience_years >= 0),
    bio               TEXT
);

CREATE TABLE patients (
    id         SERIAL PRIMARY KEY,
    user_id    INT NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
    birth_date DATE NOT NULL,
    gender     CHAR(1) NOT NULL CHECK (gender IN ('M', 'F'))
);

-- ---------- Прайс и расписание ----------
CREATE TABLE services (
    id                SERIAL PRIMARY KEY,
    name              VARCHAR(150) NOT NULL,
    price             NUMERIC(10, 2) NOT NULL CHECK (price >= 0),
    duration_min      SMALLINT NOT NULL DEFAULT 30 CHECK (duration_min > 0),
    specialization_id INT REFERENCES specializations(id)
);

-- Рабочие часы врача по дням недели (1 = понедельник ... 7 = воскресенье).
-- Свободные слоты считаются из расписания минус занятые записи.
CREATE TABLE doctor_schedules (
    id         SERIAL PRIMARY KEY,
    doctor_id  INT NOT NULL REFERENCES doctors(id) ON DELETE CASCADE,
    weekday    SMALLINT NOT NULL CHECK (weekday BETWEEN 1 AND 7),
    start_time TIME NOT NULL,
    end_time   TIME NOT NULL,
    CHECK (end_time > start_time),
    UNIQUE (doctor_id, weekday)
);

-- ---------- Записи и приёмы ----------
CREATE TABLE appointments (
    id         SERIAL PRIMARY KEY,
    patient_id INT NOT NULL REFERENCES patients(id),
    doctor_id  INT NOT NULL REFERENCES doctors(id),
    starts_at  TIMESTAMPTZ NOT NULL,
    ends_at    TIMESTAMPTZ NOT NULL,
    status     VARCHAR(12) NOT NULL DEFAULT 'scheduled'
               CHECK (status IN ('scheduled', 'completed', 'cancelled', 'no_show')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (ends_at > starts_at)
);

-- Полуоткрытые интервалы [начало, конец): соседние приёмы не конфликтуют.
ALTER TABLE appointments ADD CONSTRAINT ex_doctor_overlap
    EXCLUDE USING gist (doctor_id WITH =, tstzrange(starts_at, ends_at, '[)') WITH &&)
    WHERE (status IN ('scheduled', 'completed'));
ALTER TABLE appointments ADD CONSTRAINT ex_patient_overlap
    EXCLUDE USING gist (patient_id WITH =, tstzrange(starts_at, ends_at, '[)') WITH &&)
    WHERE (status IN ('scheduled', 'completed'));

CREATE INDEX idx_appointments_patient ON appointments (patient_id, starts_at);

-- Карта приёма: одна на запись
CREATE TABLE visit_records (
    id             SERIAL PRIMARY KEY,
    appointment_id INT NOT NULL UNIQUE REFERENCES appointments(id) ON DELETE CASCADE,
    complaints     TEXT,
    diagnosis      TEXT,
    notes          TEXT
);

-- Оказанные услуги; tooth_number в системе FDI (11-18, 21-28, 31-38, 41-48), NULL если услуга не по зубу
CREATE TABLE visit_services (
    id              SERIAL PRIMARY KEY,
    visit_record_id INT NOT NULL REFERENCES visit_records(id) ON DELETE CASCADE,
    service_id      INT NOT NULL REFERENCES services(id),
    tooth_number    SMALLINT CHECK (
        tooth_number IS NULL
        OR (tooth_number / 10 BETWEEN 1 AND 4 AND tooth_number % 10 BETWEEN 1 AND 8)
    ),
    price_at_time   NUMERIC(10, 2) NOT NULL CHECK (price_at_time >= 0)
);

CREATE INDEX idx_visit_services_tooth ON visit_services (tooth_number);

-- Текущее состояние зубов пациента для зубной формулы.
-- Нет строки = зуб здоров (так хранится меньше данных).
CREATE TABLE tooth_states (
    patient_id   INT NOT NULL REFERENCES patients(id) ON DELETE CASCADE,
    tooth_number SMALLINT NOT NULL CHECK (
        tooth_number / 10 BETWEEN 1 AND 4 AND tooth_number % 10 BETWEEN 1 AND 8
    ),
    status       VARCHAR(10) NOT NULL
                 CHECK (status IN ('healthy', 'caries', 'filling', 'crown', 'removed')),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (patient_id, tooth_number)
);

-- Журнал событий расписания для ленты администратора (сохраняется после перезагрузки страницы)
CREATE TABLE schedule_events (
    id             BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    event_type     VARCHAR(20) NOT NULL,
    appointment_id INT REFERENCES appointments(id) ON DELETE SET NULL,
    message        TEXT NOT NULL,
    starts_at      TIMESTAMPTZ,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_schedule_events_created ON schedule_events (created_at DESC);

-- Отзыв можно оставить только на свою завершённую запись (проверяется в коде сервера)
CREATE TABLE reviews (
    id             SERIAL PRIMARY KEY,
    appointment_id INT NOT NULL UNIQUE REFERENCES appointments(id) ON DELETE CASCADE,
    patient_id     INT NOT NULL REFERENCES patients(id),
    doctor_id      INT NOT NULL REFERENCES doctors(id),
    rating         SMALLINT NOT NULL CHECK (rating BETWEEN 1 AND 5),
    comment        TEXT,
    is_hidden      BOOLEAN NOT NULL DEFAULT false,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- =====================================================
-- Тестовые данные
-- =====================================================

INSERT INTO specializations (name) VALUES
    ('Терапевт'), ('Хирург'), ('Ортодонт'), ('Гигиенист');

-- id: 1 админ, 2-4 врачи, 5-6 пациенты
INSERT INTO users (email, password_hash, full_name, phone, role) VALUES
    ('admin@clinic.ru',   crypt('password123', gen_salt('bf', 10)), 'Смирнова Ольга Ивановна',   '+79000000001', 'admin'),
    ('petrov@clinic.ru',  crypt('password123', gen_salt('bf', 10)), 'Петров Андрей Сергеевич',   '+79000000002', 'doctor'),
    ('volkova@clinic.ru', crypt('password123', gen_salt('bf', 10)), 'Волкова Елена Павловна',    '+79000000003', 'doctor'),
    ('kuznetsov@clinic.ru', crypt('password123', gen_salt('bf', 10)), 'Кузнецов Дмитрий Олегович', '+79000000004', 'doctor'),
    ('ivanov@mail.ru',    crypt('password123', gen_salt('bf', 10)), 'Иванов Иван Иванович',      '+79000000005', 'patient'),
    ('sidorova@mail.ru',  crypt('password123', gen_salt('bf', 10)), 'Сидорова Мария Алексеевна', '+79000000006', 'patient');

INSERT INTO doctors (user_id, specialization_id, experience_years, bio) VALUES
    (2, 1, 12, 'Лечение кариеса и пульпита, реставрация зубов.'),
    (3, 2, 8,  'Удаление зубов, имплантация, хирургия мягких тканей.'),
    (4, 3, 15, 'Исправление прикуса, брекет-системы, элайнеры.');

INSERT INTO patients (user_id, birth_date, gender) VALUES
    (5, '1998-04-12', 'M'),
    (6, '2001-09-30', 'F');

INSERT INTO services (name, price, duration_min, specialization_id) VALUES
    ('Консультация',                    0,     30, NULL),
    ('Лечение кариеса',                 4500,  60, 1),
    ('Установка пломбы',                3500,  45, 1),
    ('Профессиональная чистка зубов',   5000,  60, 4),
    ('Удаление зуба',                   3000,  30, 2),
    ('Удаление зуба мудрости',          6500,  60, 2),
    ('Установка коронки',               15000, 90, 1),
    ('Консультация ортодонта',          1500,  30, 3);

-- Врачи работают пн-пт
INSERT INTO doctor_schedules (doctor_id, weekday, start_time, end_time)
SELECT d.id, w, '09:00', '17:00' FROM doctors d, generate_series(1, 5) AS w;

-- Прошедшие приёмы пациента Иванова (patient_id = 1)
INSERT INTO appointments (patient_id, doctor_id, starts_at, ends_at, status) VALUES
    (1, 1, now() - interval '90 days', now() - interval '90 days' + interval '1 hour',  'completed'),
    (1, 1, now() - interval '60 days', now() - interval '60 days' + interval '45 minutes', 'completed'),
    (1, 2, now() - interval '30 days', now() - interval '30 days' + interval '1 hour',  'completed'),
    (1, 1, (date_trunc('week', now() AT TIME ZONE 'Europe/Samara') + interval '7 days 10 hours') AT TIME ZONE 'Europe/Samara',
           (date_trunc('week', now() AT TIME ZONE 'Europe/Samara') + interval '7 days 10 hours 30 minutes') AT TIME ZONE 'Europe/Samara', 'scheduled'),
    (2, 3, (date_trunc('week', now() AT TIME ZONE 'Europe/Samara') + interval '8 days 11 hours') AT TIME ZONE 'Europe/Samara',
           (date_trunc('week', now() AT TIME ZONE 'Europe/Samara') + interval '8 days 11 hours 30 minutes') AT TIME ZONE 'Europe/Samara', 'scheduled');

INSERT INTO visit_records (appointment_id, complaints, diagnosis, notes) VALUES
    (1, 'Боль от сладкого в правом верхнем зубе', 'Средний кариес зуба 16',          'Рекомендована пломба'),
    (2, 'Повторный визит',                       'Кариес зуба 16, подготовка',        'Поставлена пломба'),
    (3, 'Беспокоит зуб мудрости',                'Дистопия зуба 48',                  'Зуб удалён без осложнений');

INSERT INTO visit_services (visit_record_id, service_id, tooth_number, price_at_time) VALUES
    (1, 2, 16, 4500),
    (2, 3, 16, 3500),
    (3, 6, 48, 6500);

-- Состояние зубов Иванова
INSERT INTO tooth_states (patient_id, tooth_number, status) VALUES
    (1, 16, 'filling'),
    (1, 26, 'caries'),
    (1, 36, 'crown'),
    (1, 45, 'caries'),
    (1, 48, 'removed'),
    (1, 11, 'filling');

INSERT INTO reviews (appointment_id, patient_id, doctor_id, rating, comment) VALUES
    (3, 1, 2, 5, 'Удаление прошло быстро и безболезненно, спасибо!');
