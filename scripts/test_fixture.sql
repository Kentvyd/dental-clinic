-- Only used by CI, never on a real database.
INSERT INTO appointments (patient_id, doctor_id, starts_at, ends_at)
VALUES (1, 1, ((now() AT TIME ZONE 'Europe/Samara')::date - 1 + time '10:00') AT TIME ZONE 'Europe/Samara', ((now() AT TIME ZONE 'Europe/Samara')::date - 1 + time '10:30') AT TIME ZONE 'Europe/Samara');
