-- Plans created before names were introduced need a readable label in the
-- UUID-based plan index. Keep creation timestamps unknown when they are null.
UPDATE day_plans
SET name = 'План лечения — ' || to_char(schedule_date, 'DD.MM.YYYY')
WHERE NULLIF(btrim(name), '') IS NULL;
