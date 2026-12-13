-- Preserve optional-session totals in the last successful generation report.
-- NULL means that the report predates this migration and did not record them.
ALTER TABLE schedule_reports
    ADD COLUMN IF NOT EXISTS optional_requested_count INTEGER
        CHECK (optional_requested_count IS NULL OR optional_requested_count >= 0),
    ADD COLUMN IF NOT EXISTS optional_scheduled_count INTEGER
        CHECK (optional_scheduled_count IS NULL OR optional_scheduled_count >= 0),
    ADD COLUMN IF NOT EXISTS optional_skipped_count INTEGER
        CHECK (optional_skipped_count IS NULL OR optional_skipped_count >= 0);
