-- Additional appointments outside a patient's treatment dates remain linked
-- to their course but do not alter its planned procedure counts.
ALTER TABLE appointments
    ADD COLUMN IF NOT EXISTS is_additional BOOLEAN NOT NULL DEFAULT FALSE;
