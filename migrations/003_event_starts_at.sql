-- Migration for an existing database: appointment time at the moment of the event.
ALTER TABLE schedule_events ADD COLUMN IF NOT EXISTS starts_at TIMESTAMPTZ;
