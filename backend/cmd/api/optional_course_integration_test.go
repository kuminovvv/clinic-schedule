package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestOptionalCoursePersistenceIntegration(t *testing.T) {
	dsn := os.Getenv("CLINIC_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set CLINIC_TEST_DATABASE_URL to run PostgreSQL integration")
	}
	ctx := context.Background()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	const date = "2099-02-02"
	ids := make([]string, 6)
	for i := range ids {
		ids[i], err = randomID()
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		defer db.Close()
		for _, stmt := range []string{"DELETE FROM appointments WHERE source_plan_date=$1", "DELETE FROM schedule_reports WHERE schedule_date=$1", "DELETE FROM day_plans WHERE schedule_date=$1"} {
			if _, err := db.Exec(ctx, stmt, date); err != nil {
				t.Errorf("cleanup: %v", err)
			}
		}
		if _, err := db.Exec(ctx, "DELETE FROM appointments WHERE id=ANY($1)", ids[3:]); err != nil {
			t.Errorf("cleanup: %v", err)
		}
		if _, err := db.Exec(ctx, "DELETE FROM procedures WHERE id=ANY($1)", ids[:3]); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	})
	api := &server{db: db}
	call := func(method, path string, body any, handle func(http.ResponseWriter, *http.Request)) *httptest.ResponseRecorder {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, bytes.NewReader(encoded))
		if path == "/v1/procedures" {
			req = catalogMutationRequest(t, api, method, path, bytes.NewReader(encoded))
		}
		handle(r, req)
		if r.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", method, path, r.Code, r.Body.String())
		}
		return r
	}
	procedures := []procedure{}
	for i, id := range ids[:3] {
		procedures = append(procedures, procedure{ID: id, Name: "Test " + id, Position: i, DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7, DefaultSessionCount: 1, Room: id, IsOptional: i == 2})
	}
	call(http.MethodPut, "/v1/procedures", procedures, api.saveProcedures)
	// Force first mandatory room to be available at 09:00 only and second
	// mandatory room to become available at 11:00. Other patients occupy rooms.
	for _, block := range []struct{ id, room, start, end string }{{ids[3], ids[0], "09:30", "16:00"}, {ids[4], ids[1], "09:00", "11:00"}} {
		if _, err := db.Exec(ctx, `INSERT INTO appointments(id,title,start_at,end_at,color,patient_number,room) VALUES($1,'Test block',$2::timestamp,$3::timestamp,'blue',999,$4)`, block.id, date+"T"+block.start, date+"T"+block.end, block.room); err != nil {
			t.Fatal(err)
		}
	}
	plan := dayPlan{Date: date, Plans: []patientPlan{{PatientNumber: 1, Severity: "medium", StayDays: 1, ProcedureIDs: ids[:2], ProcedureCounts: map[string]int{ids[0]: 1, ids[1]: 1}}}}
	call(http.MethodPut, "/v1/day-plans", plan, api.saveDayPlan)
	preview := func() scheduleResponse {
		r := call(http.MethodPost, "/v1/schedules/generate", scheduleRequest{Date: date, Preview: true}, api.generate)
		var out scheduleResponse
		if err := json.Unmarshal(r.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	baseline := preview()
	if baseline.ScheduledCount != 2 || baseline.UnscheduledCount != 0 || baseline.SearchStatus != "complete" {
		t.Fatalf("baseline %+v", baseline)
	}
	loaded, err := loadDayPlan(ctx, db, date)
	if err != nil {
		t.Fatal(err)
	}
	loaded.Plans[0].ProcedureIDs = append(loaded.Plans[0].ProcedureIDs, ids[2])
	loaded.Plans[0].ProcedureCounts[ids[2]] = 1
	call(http.MethodPut, "/v1/day-plans", loaded, api.saveDayPlan)
	loaded, err = loadDayPlan(ctx, db, date)
	if err != nil {
		t.Fatal(err)
	}
	var optional bool
	if err := db.QueryRow(ctx, "SELECT is_optional FROM procedures WHERE id=$1", ids[2]).Scan(&optional); err != nil || !optional {
		t.Fatalf("catalog flag lost: %v %v", optional, err)
	}
	withOptional := preview()
	if withOptional.ScheduledCount != 2 || withOptional.UnscheduledCount != 0 || withOptional.OptionalScheduledCount != 1 || withOptional.OptionalSkippedCount != 0 {
		t.Fatalf("optional preview %+v", withOptional)
	}
	for _, a := range baseline.Appointments {
		for _, b := range withOptional.Appointments {
			if a.ProcedureID == b.ProcedureID && (a.StartAt != b.StartAt || a.EndAt != b.EndAt || a.Room != b.Room) {
				t.Fatal("mandatory appointment changed")
			}
		}
	}
	var count int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM appointments WHERE source_plan_date=$1", date).Scan(&count); err != nil || count != 0 {
		t.Fatalf("preview persisted rows: %d %v", count, err)
	}
	call(http.MethodPost, "/v1/schedules/generate", scheduleRequest{Date: date}, api.generate)
	if err := db.QueryRow(ctx, "SELECT count(*) FROM appointments WHERE source_plan_date=$1 AND is_optional", date).Scan(&count); err != nil || count != 1 {
		t.Fatalf("optional flag lost: %d %v", count, err)
	}
	// Re-generation must remove the old automatic extras, not count them as
	// obligatory or let them block the new mandatory calculation.
	call(http.MethodPost, "/v1/schedules/generate", scheduleRequest{Date: date}, api.generate)
	if err := db.QueryRow(ctx, "SELECT count(*) FROM appointments WHERE source_plan_date=$1 AND status='scheduled'", date).Scan(&count); err != nil || count != 3 {
		t.Fatalf("regeneration rows: %d %v", count, err)
	}
	// When no free window exists, skipping the optional session must not
	// make the mandatory result incomplete or block saving it.
	if _, err := db.Exec(ctx, `INSERT INTO appointments(id,title,start_at,end_at,color,patient_number,room) VALUES($1,'Test block',$2::timestamp,$3::timestamp,'blue',999,$4)`, ids[5], date+"T09:00", date+"T16:00", ids[2]); err != nil {
		t.Fatal(err)
	}
	skipped := preview()
	if skipped.ScheduledCount != 2 || skipped.UnscheduledCount != 0 || skipped.OptionalSkippedCount != 1 || skipped.OptionalScheduledCount != 0 {
		t.Fatalf("optional skip must not fail course: %+v", skipped)
	}
	call(http.MethodPost, "/v1/schedules/generate", scheduleRequest{Date: date}, api.generate)
	if err := db.QueryRow(ctx, "SELECT count(*) FROM appointments WHERE source_plan_date=$1 AND status='scheduled'", date).Scan(&count); err != nil || count != 2 {
		t.Fatalf("optional skip persisted wrong number: %d %v", count, err)
	}
	// No additional session may be inserted during an incomplete mandatory pass.
	if _, err := db.Exec(ctx, `UPDATE appointments SET start_at=$1::timestamp WHERE id=$2`, date+"T09:00", ids[3]); err != nil {
		t.Fatal(err)
	}
	incomplete := preview()
	if incomplete.UnscheduledCount == 0 || incomplete.OptionalScheduledCount != 0 || incomplete.SearchStatus != "search_exhausted" || incomplete.InfeasibilityProof != "" {
		t.Fatalf("incomplete course unexpectedly adds optional sessions: %+v", incomplete)
	}
}
