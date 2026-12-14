package main

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func courseIdentityMigrationDatabase(t *testing.T) *pgx.Conn {
	t.Helper()
	dsn := os.Getenv("CLINIC_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("CLINIC_TEST_DATABASE_URL not configured")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	id, err := randomID()
	if err != nil {
		t.Fatal(err)
	}
	schema := "course_identity_" + strings.ReplaceAll(id, "-", "")
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(context.Background(), "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Errorf("temporary schema cleanup: %v", err)
		}
	})
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := pgx.ConnectConfig(ctx, config.ConnConfig)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Errorf("temporary connection close: %v", err)
		}
	})
	return db
}

func TestCourseIdentityMigrationBackfillsAndKeepsLegacyWritesWorking(t *testing.T) {
	db := courseIdentityMigrationDatabase(t)
	ctx := context.Background()
	files, err := filepath.Glob("../../migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	for _, path := range files {
		if filepath.Base(path) >= "021_course_identity_ids.sql" {
			continue
		}
		sql, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, string(sql)); err != nil {
			t.Fatalf("apply baseline migration %s: %v", filepath.Base(path), err)
		}
	}

	const firstDate = "2099-05-01"
	for _, query := range []string{
		`INSERT INTO procedures(id,name,duration_minutes,is_relaxing) VALUES ('identity-test','Identity test',30,false)`,
		`INSERT INTO day_plans(schedule_date,revision) VALUES ('2099-05-01',0)`,
		`INSERT INTO day_plan_patients(schedule_date,patient_number,severity,stay_days,arrival_date,discharge_date) VALUES ('2099-05-01',17,'medium',2,'2099-05-01','2099-05-02')`,
		`INSERT INTO day_plan_items(schedule_date,patient_number,procedure_id,position,session_count) VALUES ('2099-05-01',17,'identity-test',0,1)`,
		`INSERT INTO patient_absences(schedule_date,patient_number,from_date,to_date,reason) VALUES ('2099-05-01',17,'2099-05-01','2099-05-01','other')`,
		`INSERT INTO appointments(id,title,start_at,end_at,color,status,generated_by_planner,patient_number,source_plan_date,source_procedure_id,room,is_optional) VALUES ('identity-old-appointment','Identity test','2099-05-01 09:00','2099-05-01 09:30','blue','scheduled',true,17,'2099-05-01','identity-test','101',false)`,
		`INSERT INTO schedule_reports(schedule_date) VALUES ('2099-05-01')`,
	} {
		if _, err := db.Exec(ctx, query); err != nil {
			t.Fatalf("seed legacy data: %v", err)
		}
	}

	for _, migrationName := range []string{"021_course_identity_ids.sql", "022_course_identity_primary_keys.sql", "023_backfill_legacy_plan_names.sql"} {
		migration, err := os.ReadFile(filepath.Join("../../migrations", migrationName))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, string(migration)); err != nil {
			t.Fatalf("apply %s: %v", migrationName, err)
		}
	}

	var planID, planName, courseID, itemCourseID, absenceCourseID, appointmentPlanID, appointmentCourseID, reportPlanID string
	var legacyCreatedAtIsNull bool
	queries := []struct {
		query string
		into  *string
		arg   any
	}{
		{`SELECT plan_id::text FROM day_plans WHERE schedule_date=$1`, &planID, firstDate},
		{`SELECT name FROM day_plans WHERE schedule_date=$1`, &planName, firstDate},
		{`SELECT course_id::text FROM day_plan_patients WHERE schedule_date=$1 AND patient_number=17`, &courseID, firstDate},
		{`SELECT course_id::text FROM day_plan_items WHERE schedule_date=$1 AND patient_number=17`, &itemCourseID, firstDate},
		{`SELECT course_id::text FROM patient_absences WHERE schedule_date=$1 AND patient_number=17`, &absenceCourseID, firstDate},
		{`SELECT source_plan_id::text FROM appointments WHERE id='identity-old-appointment'`, &appointmentPlanID, nil},
		{`SELECT source_course_id::text FROM appointments WHERE id='identity-old-appointment'`, &appointmentCourseID, nil},
		{`SELECT plan_id::text FROM schedule_reports WHERE schedule_date=$1`, &reportPlanID, firstDate},
	}
	for _, item := range queries {
		row := db.QueryRow(ctx, item.query)
		if item.arg != nil {
			row = db.QueryRow(ctx, item.query, item.arg)
		}
		if err := row.Scan(item.into); err != nil {
			t.Fatalf("read backfilled identity: %v", err)
		}
	}
	if err := db.QueryRow(ctx, `SELECT created_at IS NULL FROM day_plans WHERE schedule_date=$1`, firstDate).Scan(&legacyCreatedAtIsNull); err != nil {
		t.Fatal(err)
	}
	if planID == "" || planName != "План лечения — 01.05.2099" || courseID == "" || itemCourseID != courseID || absenceCourseID != courseID || appointmentPlanID != planID || appointmentCourseID != courseID || reportPlanID != planID {
		t.Fatalf("backfilled plan identity is inconsistent: plan=%q name=%q course=%q item=%q absence=%q appointmentPlan=%q appointmentCourse=%q report=%q", planID, planName, courseID, itemCourseID, absenceCourseID, appointmentPlanID, appointmentCourseID, reportPlanID)
	}
	if !legacyCreatedAtIsNull {
		t.Fatal("legacy plan creation time must remain unknown, not be inferred from updated_at")
	}

	const secondDate = "2099-05-10"
	for _, query := range []string{
		`INSERT INTO day_plans(schedule_date,revision) VALUES ('2099-05-10',0)`,
		`INSERT INTO day_plan_patients(schedule_date,patient_number,severity,stay_days,arrival_date,discharge_date) VALUES ('2099-05-10',17,'medium',2,'2099-05-10','2099-05-11')`,
		`INSERT INTO day_plan_items(schedule_date,patient_number,procedure_id,position,session_count) VALUES ('2099-05-10',17,'identity-test',0,1)`,
		`INSERT INTO patient_absences(schedule_date,patient_number,from_date,to_date,reason) VALUES ('2099-05-10',17,'2099-05-10','2099-05-10','other')`,
		`INSERT INTO appointments(id,title,start_at,end_at,color,status,generated_by_planner,patient_number,source_plan_date,source_procedure_id,room,is_optional) VALUES ('identity-new-appointment','Identity test','2099-05-10 09:00','2099-05-10 09:30','blue','scheduled',true,17,'2099-05-10','identity-test','101',false)`,
		`INSERT INTO schedule_reports(schedule_date) VALUES ('2099-05-10')`,
	} {
		if _, err := db.Exec(ctx, query); err != nil {
			t.Fatalf("legacy write after migration: %v", err)
		}
	}

	var newPlanID, newCourseID, newItemCourseID, newAbsenceCourseID, newAppointmentPlanID, newAppointmentCourseID, newReportPlanID string
	var newCreatedAtIsSet bool
	for _, item := range []struct {
		query string
		into  *string
		arg   any
	}{
		{`SELECT plan_id::text FROM day_plans WHERE schedule_date=$1`, &newPlanID, secondDate},
		{`SELECT course_id::text FROM day_plan_patients WHERE schedule_date=$1 AND patient_number=17`, &newCourseID, secondDate},
		{`SELECT course_id::text FROM day_plan_items WHERE schedule_date=$1 AND patient_number=17`, &newItemCourseID, secondDate},
		{`SELECT course_id::text FROM patient_absences WHERE schedule_date=$1 AND patient_number=17`, &newAbsenceCourseID, secondDate},
		{`SELECT source_plan_id::text FROM appointments WHERE id='identity-new-appointment'`, &newAppointmentPlanID, nil},
		{`SELECT source_course_id::text FROM appointments WHERE id='identity-new-appointment'`, &newAppointmentCourseID, nil},
		{`SELECT plan_id::text FROM schedule_reports WHERE schedule_date=$1`, &newReportPlanID, secondDate},
	} {
		row := db.QueryRow(ctx, item.query)
		if item.arg != nil {
			row = db.QueryRow(ctx, item.query, item.arg)
		}
		if err := row.Scan(item.into); err != nil {
			t.Fatalf("read IDs from legacy-compatible write: %v", err)
		}
	}
	if err := db.QueryRow(ctx, `SELECT created_at IS NOT NULL FROM day_plans WHERE schedule_date=$1`, secondDate).Scan(&newCreatedAtIsSet); err != nil {
		t.Fatal(err)
	}
	if newPlanID == "" || newCourseID == "" || newItemCourseID != newCourseID || newAbsenceCourseID != newCourseID || newAppointmentPlanID != newPlanID || newAppointmentCourseID != newCourseID || newReportPlanID != newPlanID || !newCreatedAtIsSet {
		t.Fatalf("legacy-compatible writes did not receive stable IDs: plan=%q course=%q item=%q absence=%q appointmentPlan=%q appointmentCourse=%q report=%q createdAt=%v", newPlanID, newCourseID, newItemCourseID, newAbsenceCourseID, newAppointmentPlanID, newAppointmentCourseID, newReportPlanID, newCreatedAtIsSet)
	}
	if newPlanID == planID || newCourseID == courseID {
		t.Fatal("separate plans or courses received the same identity")
	}

	if _, err := db.Exec(ctx, `INSERT INTO day_plan_patients(plan_id,schedule_date,patient_number,severity,stay_days,arrival_date,discharge_date)
		VALUES($1,'2099-05-10',17,'high',2,'2099-05-10','2099-05-11')
		ON CONFLICT(plan_id,patient_number) DO UPDATE SET severity=EXCLUDED.severity`, newPlanID); err != nil {
		t.Fatal(err)
	}
	var preservedCourseID string
	if err := db.QueryRow(ctx, `SELECT course_id::text FROM day_plan_patients WHERE schedule_date=$1 AND patient_number=17`, secondDate).Scan(&preservedCourseID); err != nil {
		t.Fatal(err)
	}
	if preservedCourseID != newCourseID {
		t.Fatal("legacy upsert changed the stable course identity")
	}

	// The identity cutover permits independent plans and admissions on the same
	// date, including a repeated patient number, without merging their data.
	var secondPlanID, secondCourseID string
	if err := db.QueryRow(ctx, `INSERT INTO day_plans(schedule_date,revision,name)
		VALUES('2099-05-01',0,'Second plan on the same date') RETURNING plan_id::text`).Scan(&secondPlanID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO day_plan_patients(plan_id,schedule_date,patient_number,severity,stay_days,arrival_date,discharge_date)
		VALUES($1,'2099-05-01',17,'low',2,'2099-06-01','2099-06-02') RETURNING course_id::text`, secondPlanID).Scan(&secondCourseID); err != nil {
		t.Fatalf("insert same-date patient course: %v", err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO day_plan_items(course_id,schedule_date,patient_number,procedure_id,position,session_count)
		VALUES($1,'2099-05-01',17,'identity-test',0,2)`, secondCourseID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO patient_absences(course_id,schedule_date,patient_number,from_date,to_date,reason)
		VALUES($1,'2099-05-01',17,'2099-06-01','2099-06-01','other')`, secondCourseID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO appointments(id,title,start_at,end_at,color,status,generated_by_planner,patient_number,source_plan_date,source_plan_id,source_course_id,source_procedure_id,room,is_optional)
		VALUES('identity-same-date-appointment','Same date course','2099-06-01 10:00','2099-06-01 10:30','blue','scheduled',true,17,'2099-05-01',$1,$2,'identity-test','101',false)`, secondPlanID, secondCourseID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO schedule_reports(schedule_date,plan_id,scheduled_count)
		VALUES('2099-05-01',$1,2)`, secondPlanID); err != nil {
		t.Fatal(err)
	}
	if planID == secondPlanID || courseID == secondCourseID {
		t.Fatal("same-date plans or repeated patient numbers were assigned the same identity")
	}
	var sameDatePlans, sameDateCourses, sameDateItems, sameDateAbsences, sameDateReports, sameDateAppointments int
	for _, item := range []struct {
		query string
		into  *int
	}{
		{`SELECT count(*) FROM day_plans WHERE schedule_date='2099-05-01'`, &sameDatePlans},
		{`SELECT count(*) FROM day_plan_patients WHERE schedule_date='2099-05-01' AND patient_number=17`, &sameDateCourses},
		{`SELECT count(*) FROM day_plan_items WHERE course_id=$1`, &sameDateItems},
		{`SELECT count(*) FROM patient_absences WHERE course_id=$1`, &sameDateAbsences},
		{`SELECT count(*) FROM schedule_reports WHERE plan_id=$1`, &sameDateReports},
		{`SELECT count(*) FROM appointments WHERE source_plan_id=$1 AND source_course_id=$2`, &sameDateAppointments},
	} {
		var err error
		switch item.query {
		case `SELECT count(*) FROM day_plan_items WHERE course_id=$1`, `SELECT count(*) FROM patient_absences WHERE course_id=$1`, `SELECT count(*) FROM schedule_reports WHERE plan_id=$1`:
			arg := secondCourseID
			if strings.Contains(item.query, "schedule_reports") {
				arg = secondPlanID
			}
			err = db.QueryRow(ctx, item.query, arg).Scan(item.into)
		case `SELECT count(*) FROM appointments WHERE source_plan_id=$1 AND source_course_id=$2`:
			err = db.QueryRow(ctx, item.query, secondPlanID, secondCourseID).Scan(item.into)
		default:
			err = db.QueryRow(ctx, item.query).Scan(item.into)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if sameDatePlans != 2 || sameDateCourses != 2 || sameDateItems != 1 || sameDateAbsences != 1 || sameDateReports != 1 || sameDateAppointments != 1 {
		t.Fatalf("same-date identity separation failed: plans=%d courses=%d items=%d absences=%d reports=%d appointments=%d", sameDatePlans, sameDateCourses, sameDateItems, sameDateAbsences, sameDateReports, sameDateAppointments)
	}
	if _, err := db.Exec(ctx, `INSERT INTO day_plan_patients(schedule_date,patient_number,severity,stay_days,arrival_date,discharge_date)
		VALUES('2099-05-01',18,'medium',2,'2099-06-01','2099-06-02')`); err == nil {
		t.Fatal("legacy date-only write must be rejected when more than one plan shares the date")
	}
}

func TestSingleActivePlanMigrationRequiresExplicitChoiceAndPreservesOtherPlans(t *testing.T) {
	db := courseIdentityMigrationDatabase(t)
	ctx := context.Background()
	files, err := filepath.Glob("../../migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	for _, path := range files {
		if filepath.Base(path) >= "025_single_active_plan.sql" {
			continue
		}
		sql, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, string(sql)); err != nil {
			t.Fatalf("apply migration %s: %v", filepath.Base(path), err)
		}
	}

	firstID, err := randomID()
	if err != nil {
		t.Fatal(err)
	}
	secondID, err := randomID()
	if err != nil {
		t.Fatal(err)
	}
	for _, planID := range []string{firstID, secondID} {
		if _, err := db.Exec(ctx, `INSERT INTO day_plans(plan_id,schedule_date,revision,name) VALUES($1,'2099-01-05',0,$2)`, planID, planID); err != nil {
			t.Fatal(err)
		}
	}
	migration, err := os.ReadFile("../../migrations/025_single_active_plan.sql")
	if err != nil {
		t.Fatal(err)
	}
	failedTx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := failedTx.Exec(ctx, string(migration)); err == nil || !strings.Contains(err.Error(), "exactly one plan") {
		_ = failedTx.Rollback(ctx)
		t.Fatalf("multiple plans without an explicit active choice must fail closed, got %v", err)
	}
	if err := failedTx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	// The operator chooses the workspace explicitly after the failed startup;
	// no patient/course/appointment data is deleted or merged.
	if _, err := db.Exec(ctx, `ALTER TABLE day_plans ADD COLUMN IF NOT EXISTS is_active BOOLEAN NOT NULL DEFAULT FALSE`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE day_plans SET is_active=(plan_id=$1)`, firstID); err != nil {
		t.Fatal(err)
	}
	applyTx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := applyTx.Exec(ctx, string(migration)); err != nil {
		_ = applyTx.Rollback(ctx)
		t.Fatalf("migration must accept exactly one preselected active plan: %v", err)
	}
	if err := applyTx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var planCount, activeCount int
	var selectedID string
	if err := db.QueryRow(ctx, `SELECT count(*),count(*) FILTER (WHERE is_active),max(plan_id::text) FILTER (WHERE is_active) FROM day_plans`).Scan(&planCount, &activeCount, &selectedID); err != nil {
		t.Fatal(err)
	}
	if planCount != 2 || activeCount != 1 || selectedID != firstID {
		t.Fatalf("migration must preserve both plans and only activate the operator's selection: plans=%d active=%d selected=%s", planCount, activeCount, selectedID)
	}
}
