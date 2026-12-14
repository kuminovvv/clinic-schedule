-- Introduce stable identities while retaining every legacy date key.
-- Migration 020 is used by another development line, so this migration is
-- deliberately numbered 021 to avoid a filename collision when branches meet.

ALTER TABLE day_plans
    ADD COLUMN IF NOT EXISTS plan_id UUID,
    ADD COLUMN IF NOT EXISTS created_at TIMESTAMPTZ;

UPDATE day_plans
SET plan_id = gen_random_uuid()
WHERE plan_id IS NULL;

ALTER TABLE day_plans
    ALTER COLUMN plan_id SET DEFAULT gen_random_uuid(),
    ALTER COLUMN plan_id SET NOT NULL,
    ALTER COLUMN created_at SET DEFAULT now();

CREATE UNIQUE INDEX IF NOT EXISTS day_plans_plan_id_uidx
    ON day_plans(plan_id);

ALTER TABLE day_plan_patients
    ADD COLUMN IF NOT EXISTS plan_id UUID,
    ADD COLUMN IF NOT EXISTS course_id UUID DEFAULT gen_random_uuid();

UPDATE day_plan_patients p
SET plan_id = d.plan_id,
    course_id = COALESCE(p.course_id, gen_random_uuid())
FROM day_plans d
WHERE p.schedule_date = d.schedule_date
  AND (p.plan_id IS NULL OR p.course_id IS NULL);

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM day_plan_patients WHERE plan_id IS NULL OR course_id IS NULL) THEN
        RAISE EXCEPTION 'course identity backfill failed: a patient course has no parent plan or course ID';
    END IF;
END $$;

ALTER TABLE day_plan_patients
    ALTER COLUMN plan_id SET NOT NULL,
    ALTER COLUMN course_id SET DEFAULT gen_random_uuid(),
    ALTER COLUMN course_id SET NOT NULL;

CREATE UNIQUE INDEX IF NOT EXISTS day_plan_patients_course_id_uidx
    ON day_plan_patients(course_id);
CREATE UNIQUE INDEX IF NOT EXISTS day_plan_patients_plan_patient_uidx
    ON day_plan_patients(plan_id, patient_number);
CREATE INDEX IF NOT EXISTS day_plan_patients_plan_id_idx
    ON day_plan_patients(plan_id);

ALTER TABLE day_plan_items
    ADD COLUMN IF NOT EXISTS course_id UUID;

UPDATE day_plan_items i
SET course_id = p.course_id
FROM day_plan_patients p
WHERE i.schedule_date = p.schedule_date
  AND i.patient_number = p.patient_number
  AND i.course_id IS NULL;

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM day_plan_items WHERE course_id IS NULL) THEN
        RAISE EXCEPTION 'course identity backfill failed: a procedure assignment has no patient course';
    END IF;
END $$;

ALTER TABLE day_plan_items
    ALTER COLUMN course_id SET NOT NULL;

CREATE UNIQUE INDEX IF NOT EXISTS day_plan_items_course_procedure_uidx
    ON day_plan_items(course_id, procedure_id);
CREATE INDEX IF NOT EXISTS day_plan_items_course_id_idx
    ON day_plan_items(course_id);

ALTER TABLE patient_absences
    ADD COLUMN IF NOT EXISTS course_id UUID;

UPDATE patient_absences a
SET course_id = p.course_id
FROM day_plan_patients p
WHERE a.schedule_date = p.schedule_date
  AND a.patient_number = p.patient_number
  AND a.course_id IS NULL;

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM patient_absences WHERE course_id IS NULL) THEN
        RAISE EXCEPTION 'course identity backfill failed: an absence has no patient course';
    END IF;
END $$;

ALTER TABLE patient_absences
    ALTER COLUMN course_id SET NOT NULL;

CREATE UNIQUE INDEX IF NOT EXISTS patient_absences_course_period_uidx
    ON patient_absences(course_id, from_date, to_date);
CREATE INDEX IF NOT EXISTS patient_absences_course_id_idx
    ON patient_absences(course_id);

ALTER TABLE schedule_reports
    ADD COLUMN IF NOT EXISTS plan_id UUID;

UPDATE schedule_reports r
SET plan_id = d.plan_id
FROM day_plans d
WHERE r.schedule_date = d.schedule_date
  AND r.plan_id IS NULL;

-- Keep plan_id nullable here: an old report without a matching plan must remain
-- readable and must not be attached to a plan by a guessed date.
CREATE UNIQUE INDEX IF NOT EXISTS schedule_reports_plan_id_uidx
    ON schedule_reports(plan_id)
    WHERE plan_id IS NOT NULL;

ALTER TABLE appointments
    ADD COLUMN IF NOT EXISTS source_plan_id UUID,
    ADD COLUMN IF NOT EXISTS source_course_id UUID;

UPDATE appointments a
SET source_plan_id = d.plan_id
FROM day_plans d
WHERE a.source_plan_date = d.schedule_date
  AND a.source_plan_id IS NULL;

UPDATE appointments a
SET source_course_id = p.course_id
FROM day_plan_patients p
WHERE a.source_plan_date = p.schedule_date
  AND a.patient_number = p.patient_number
  AND a.source_course_id IS NULL;

CREATE INDEX IF NOT EXISTS appointments_source_plan_id_idx
    ON appointments(source_plan_id)
    WHERE source_plan_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS appointments_source_course_id_idx
    ON appointments(source_course_id)
    WHERE source_course_id IS NOT NULL;

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'day_plan_patients_plan_id_fkey') THEN
        ALTER TABLE day_plan_patients
            ADD CONSTRAINT day_plan_patients_plan_id_fkey
            FOREIGN KEY (plan_id) REFERENCES day_plans(plan_id) ON DELETE CASCADE;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'day_plan_items_course_id_fkey') THEN
        ALTER TABLE day_plan_items
            ADD CONSTRAINT day_plan_items_course_id_fkey
            FOREIGN KEY (course_id) REFERENCES day_plan_patients(course_id) ON DELETE CASCADE;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'patient_absences_course_id_fkey') THEN
        ALTER TABLE patient_absences
            ADD CONSTRAINT patient_absences_course_id_fkey
            FOREIGN KEY (course_id) REFERENCES day_plan_patients(course_id) ON DELETE CASCADE;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'schedule_reports_plan_id_fkey') THEN
        ALTER TABLE schedule_reports
            ADD CONSTRAINT schedule_reports_plan_id_fkey
            FOREIGN KEY (plan_id) REFERENCES day_plans(plan_id) ON DELETE CASCADE;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'appointments_source_plan_id_fkey') THEN
        ALTER TABLE appointments
            ADD CONSTRAINT appointments_source_plan_id_fkey
            FOREIGN KEY (source_plan_id) REFERENCES day_plans(plan_id) ON DELETE SET NULL;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'appointments_source_course_id_fkey') THEN
        ALTER TABLE appointments
            ADD CONSTRAINT appointments_source_course_id_fkey
            FOREIGN KEY (source_course_id) REFERENCES day_plan_patients(course_id) ON DELETE SET NULL;
    END IF;
END $$;

-- Compatibility triggers keep the IDs populated while old clients still write
-- through schedule_date and (schedule_date, patient_number).
CREATE OR REPLACE FUNCTION sync_day_plan_patient_identity()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.plan_id IS NULL THEN
        SELECT plan_id INTO NEW.plan_id
        FROM day_plans
        WHERE schedule_date = NEW.schedule_date;
    END IF;
    IF NEW.plan_id IS NULL THEN
        RAISE EXCEPTION 'cannot resolve plan identity for schedule date %', NEW.schedule_date;
    END IF;
    IF NEW.course_id IS NULL THEN
        NEW.course_id := gen_random_uuid();
    END IF;
    RETURN NEW;
END $$;

CREATE OR REPLACE FUNCTION sync_day_plan_item_course_identity()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.course_id IS NULL THEN
        SELECT course_id INTO NEW.course_id
        FROM day_plan_patients
        WHERE schedule_date = NEW.schedule_date
          AND patient_number = NEW.patient_number;
    END IF;
    IF NEW.course_id IS NULL THEN
        RAISE EXCEPTION 'cannot resolve patient course for schedule date % and patient %', NEW.schedule_date, NEW.patient_number;
    END IF;
    RETURN NEW;
END $$;

CREATE OR REPLACE FUNCTION sync_patient_absence_course_identity()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.course_id IS NULL THEN
        SELECT course_id INTO NEW.course_id
        FROM day_plan_patients
        WHERE schedule_date = NEW.schedule_date
          AND patient_number = NEW.patient_number;
    END IF;
    IF NEW.course_id IS NULL THEN
        RAISE EXCEPTION 'cannot resolve patient course for absence on schedule date % and patient %', NEW.schedule_date, NEW.patient_number;
    END IF;
    RETURN NEW;
END $$;

CREATE OR REPLACE FUNCTION sync_schedule_report_plan_identity()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.plan_id IS NULL THEN
        SELECT plan_id INTO NEW.plan_id
        FROM day_plans
        WHERE schedule_date = NEW.schedule_date;
    END IF;
    RETURN NEW;
END $$;

CREATE OR REPLACE FUNCTION sync_appointment_course_identity()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.source_course_id IS NOT NULL AND NEW.source_plan_id IS NULL THEN
        SELECT plan_id INTO NEW.source_plan_id
        FROM day_plan_patients
        WHERE course_id = NEW.source_course_id;
    END IF;
    IF NEW.source_plan_id IS NULL AND NEW.source_plan_date IS NOT NULL THEN
        SELECT plan_id INTO NEW.source_plan_id
        FROM day_plans
        WHERE schedule_date = NEW.source_plan_date;
    END IF;
    IF NEW.source_course_id IS NULL AND NEW.source_plan_id IS NOT NULL AND NEW.patient_number IS NOT NULL THEN
        SELECT course_id INTO NEW.source_course_id
        FROM day_plan_patients
        WHERE plan_id = NEW.source_plan_id
          AND patient_number = NEW.patient_number;
    END IF;
    IF NEW.source_course_id IS NULL AND NEW.source_plan_date IS NOT NULL AND NEW.patient_number IS NOT NULL THEN
        SELECT course_id INTO NEW.source_course_id
        FROM day_plan_patients
        WHERE schedule_date = NEW.source_plan_date
          AND patient_number = NEW.patient_number;
    END IF;
    RETURN NEW;
END $$;

DROP TRIGGER IF EXISTS day_plan_patients_identity_sync ON day_plan_patients;
CREATE TRIGGER day_plan_patients_identity_sync
    BEFORE INSERT OR UPDATE OF schedule_date, plan_id, course_id
    ON day_plan_patients
    FOR EACH ROW EXECUTE FUNCTION sync_day_plan_patient_identity();

DROP TRIGGER IF EXISTS day_plan_items_identity_sync ON day_plan_items;
CREATE TRIGGER day_plan_items_identity_sync
    BEFORE INSERT OR UPDATE OF schedule_date, patient_number, course_id
    ON day_plan_items
    FOR EACH ROW EXECUTE FUNCTION sync_day_plan_item_course_identity();

DROP TRIGGER IF EXISTS patient_absences_identity_sync ON patient_absences;
CREATE TRIGGER patient_absences_identity_sync
    BEFORE INSERT OR UPDATE OF schedule_date, patient_number, course_id
    ON patient_absences
    FOR EACH ROW EXECUTE FUNCTION sync_patient_absence_course_identity();

DROP TRIGGER IF EXISTS schedule_reports_identity_sync ON schedule_reports;
CREATE TRIGGER schedule_reports_identity_sync
    BEFORE INSERT OR UPDATE OF schedule_date, plan_id
    ON schedule_reports
    FOR EACH ROW EXECUTE FUNCTION sync_schedule_report_plan_identity();

DROP TRIGGER IF EXISTS appointments_course_identity_sync ON appointments;
CREATE TRIGGER appointments_course_identity_sync
    BEFORE INSERT OR UPDATE OF source_plan_date, patient_number, source_plan_id, source_course_id
    ON appointments
    FOR EACH ROW EXECUTE FUNCTION sync_appointment_course_identity();
