-- The treatment editor now operates on one stable active workspace. The
-- schedule_date column remains as an internal compatibility anchor for legacy
-- relations; it is no longer a user-facing plan identity or selection key.
ALTER TABLE day_plans
    ADD COLUMN IF NOT EXISTS is_active BOOLEAN NOT NULL DEFAULT FALSE;

DO $$
DECLARE
    existing_plans BIGINT;
    active_plans BIGINT;
BEGIN
    SELECT count(*), count(*) FILTER (WHERE is_active)
      INTO existing_plans, active_plans
      FROM day_plans;

    IF existing_plans > 1 THEN
        IF active_plans <> 1 THEN
            RAISE EXCEPTION 'cannot select an active treatment workspace automatically: found % plans and % active; add is_active and explicitly mark exactly one plan before retrying migration', existing_plans, active_plans;
        END IF;
    ELSIF existing_plans = 1 THEN
        UPDATE day_plans SET is_active = TRUE;
    ELSE
        INSERT INTO day_plans(schedule_date, revision, selected_patient_number, name, is_active)
        VALUES (CURRENT_DATE, 0, NULL, 'Рабочий план', TRUE);
    END IF;
END $$;

UPDATE day_plans SET name = 'Рабочий план' WHERE is_active = TRUE;

CREATE UNIQUE INDEX IF NOT EXISTS day_plans_single_active_uidx
    ON day_plans (is_active)
    WHERE is_active;
