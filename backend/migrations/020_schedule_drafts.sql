-- Drafts are not appointments. Saving or discarding a draft cannot directly
-- alter the published calendar. One draft per saved course.
CREATE TABLE schedule_drafts (
    schedule_date DATE PRIMARY KEY REFERENCES day_plans(schedule_date) ON DELETE CASCADE,
    id TEXT NOT NULL UNIQUE,
    revision BIGINT NOT NULL DEFAULT 1 CHECK (revision > 0),
    basis TEXT NOT NULL CHECK (length(basis) = 64),
    window_start DATE NOT NULL,
    window_end DATE NOT NULL CHECK (window_end > window_start),
    result JSONB NOT NULL CHECK (jsonb_typeof(result) = 'object'),
    protected_ids TEXT[] NOT NULL DEFAULT '{}',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
