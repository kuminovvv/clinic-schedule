package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCourseValidationPreservesContiguousNonGridDurations(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)
	plans, procedures := makeFastPlans(1, 1, 1)
	plans[0].ProcedureIDs = []string{"p0", "p1"}
	plans[0].ProcedureCounts = map[string]int{"p0": 1, "p1": 1}
	p := procedures["p0"]
	p.DurationMinutes, p.PreparationMinutes = 35, 0
	procedures["p0"] = p
	config := settings{TimeStepMinutes: 10, WorkWeek: defaultWorkWeek()}
	initial, err := createCourseScheduleFast(start, plans, procedures, config, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := finishMandatoryCourseSearch(context.Background(), start, plans, procedures, config, nil, nil, initial)
	if err != nil || result.SearchStatus != "complete" || result.ScheduledCount != 2 {
		t.Fatalf("valid contiguous schedule rejected: %+v %v", result, err)
	}
	if result.Appointments[0].EndAt != result.Appointments[1].StartAt {
		t.Fatal("unnecessary waiting introduced")
	}
	bad := result
	bad.Appointments = append([]appointment(nil), result.Appointments...)
	bad.Appointments[1].StartAt = "2026-12-01T09:37"
	bad.Appointments[1].EndAt = "2026-12-01T10:27"
	if err := validateGeneratedCourse(start, plans, procedures, config, nil, nil, bad); err == nil {
		t.Fatal("isolated off-grid start accepted")
	}
}

func TestProtectedCourseSessionOutsideHoursRejectsRegeneration(t *testing.T) {
	t.Setenv("CLINIC_COURSE_OPTIMIZER", "fast")
	db := isolatedScheduleDatabase(t)
	api := &server{db: db}
	ctx := context.Background()
	const date = "2099-01-05"
	testAbsencePatient(t, api, date, 1, 1)
	if _, err := db.Exec(ctx, "UPDATE appointments SET manually_modified=true WHERE source_plan_date=$1", date); err != nil {
		t.Fatal(err)
	}
	work := defaultWorkWeek()
	work[0].Start = "10:30"
	workJSON, _ := json.Marshal(work)
	if _, err := db.Exec(ctx, "UPDATE calendar_settings SET work_week=$1 WHERE id=1", workJSON); err != nil {
		t.Fatal(err)
	}
	for _, preview := range []bool{true, false} {
		body, _ := json.Marshal(scheduleRequest{Date: date, Preview: preview})
		w := httptest.NewRecorder()
		api.generate(w, httptest.NewRequest(http.MethodPost, "/v1/schedules/generate", bytes.NewReader(body)))
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "protected session conflicts") {
			t.Fatalf("expected protected conflict: %d %s", w.Code, w.Body.String())
		}
	}
	var count int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM appointments WHERE source_plan_date=$1 AND manually_modified AND start_at::time='09:00' AND status='scheduled'", date).Scan(&count); err != nil || count != 1 {
		t.Fatalf("protected record changed: %d %v", count, err)
	}
}

func TestOptionalManualEditsRequireMandatoryAnchors(t *testing.T) {
	db := isolatedScheduleDatabase(t)
	api := &server{db: db}
	ctx := context.Background()
	const date = "2099-01-05"
	procedures := []procedure{
		{ID: "anchor-a", Name: "Before", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 5, DefaultSessionCount: 1},
		{ID: "anchor-b", Name: "After", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 5, DefaultSessionCount: 1},
		{ID: "extra", Name: "Extra", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 5, DefaultSessionCount: 1, IsOptional: true},
	}
	call := func(method, path string, payload any, handler func(http.ResponseWriter, *http.Request), id string, want int) {
		t.Helper()
		body, _ := json.Marshal(payload)
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		if path == "/v1/procedures" {
			req = catalogMutationRequest(t, api, method, path, bytes.NewReader(body))
		}
		if id != "" {
			req.SetPathValue("id", id)
		}
		w := httptest.NewRecorder()
		handler(w, req)
		if w.Code != want {
			t.Fatalf("%s %s: want %d got %d: %s", method, path, want, w.Code, w.Body.String())
		}
	}
	call(http.MethodPut, "/v1/procedures", procedures, api.saveProcedures, "", 200)
	call(http.MethodPut, "/v1/day-plans", dayPlan{Date: date, Plans: []patientPlan{{PatientNumber: 1, Severity: "medium", StayDays: 2, ProcedureIDs: []string{"anchor-a", "anchor-b", "extra"}, ProcedureCounts: map[string]int{"anchor-a": 1, "anchor-b": 1, "extra": 1}}}}, api.saveDayPlan, "", 200)
	for _, s := range []struct {
		id, begin, end string
		optional       bool
	}{{"anchor-a", "09:00", "09:30", false}, {"anchor-b", "11:00", "11:30", false}, {"extra", "10:00", "10:30", true}} {
		if _, err := db.Exec(ctx, "INSERT INTO appointments(id,title,start_at,end_at,color,status,generated_by_planner,patient_number,source_plan_date,source_procedure_id,is_optional) VALUES($1,$1,$2::timestamp,$3::timestamp,'blue','scheduled',true,1,$4,$1,$5)", s.id, date+"T"+s.begin, date+"T"+s.end, date, s.optional); err != nil {
			t.Fatal(err)
		}
	}
	patient := 1
	item := appointment{ID: "extra", Title: "Extra", StartAt: date + "T09:30", EndAt: date + "T10:00", Color: "blue", Status: "scheduled", GeneratedByPlanner: true, PatientNumber: &patient}
	call(http.MethodPut, "/v1/appointments/extra", item, api.saveAppointment, "extra", 200)
	item.StartAt, item.EndAt = date+"T12:00", date+"T12:30"
	call(http.MethodPut, "/v1/appointments/extra", item, api.saveAppointment, "extra", 409)
	item.StartAt, item.EndAt = "2099-01-06T10:00", "2099-01-06T10:30"
	call(http.MethodPut, "/v1/appointments/extra", item, api.saveAppointment, "extra", 409)
	call(http.MethodDelete, "/v1/appointments/anchor-b", nil, api.deleteAppointment, "anchor-b", 409)
	procedures[2].IsOptional = false
	call(http.MethodPut, "/v1/procedures", procedures, api.saveProcedures, "", 409)
	var count int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM appointments WHERE source_plan_date=$1 AND status='scheduled'", date).Scan(&count); err != nil || count != 3 {
		t.Fatalf("rejected edit changed schedule: %d %v", count, err)
	}
	call(http.MethodDelete, "/v1/appointments/extra", nil, api.deleteAppointment, "extra", 204)
	call(http.MethodDelete, "/v1/appointments/anchor-b", nil, api.deleteAppointment, "anchor-b", 204)
}
