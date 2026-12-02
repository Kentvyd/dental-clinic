-- Migration for an existing database: schedule events journal (no data is dropped).
CREATE TABLE IF NOT EXISTS schedule_events (
    id             BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    event_type     VARCHAR(20) NOT NULL,
    appointment_id INT REFERENCES appointments(id) ON DELETE SET NULL,
    message        TEXT NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_schedule_events_created ON schedule_events (created_at DESC);
