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

func TestProtectedCourseSessionOutsideHoursRequiresManualSelection(t *testing.T) {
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
	previewResponse := scheduleAPIRawRequest(t, http.MethodPost, "/v1/schedules/generate", scheduleRequest{Date: date, Preview: true}, api.generate)
	if previewResponse.Code != http.StatusOK {
		t.Fatalf("manual conflict must be returned as a selectable preview: %d %s", previewResponse.Code, previewResponse.Body.String())
	}
	var preview scheduleResponse
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if !preview.SelectionRequired || len(preview.SelectableAppointments) != 1 || len(preview.PreserveAppointmentIDs) != 1 {
		t.Fatalf("outside-hours manual session should require an explicit keep/replan choice: %+v", preview)
	}
	applySelected := scheduleAPIRawRequest(t, http.MethodPost, "/v1/schedules/generate", scheduleRequest{
		Date: date, SnapshotToken: preview.SnapshotToken, PreserveAppointmentIDs: preview.PreserveAppointmentIDs,
	}, api.generate)
	if applySelected.Code != http.StatusConflict {
		t.Fatalf("conflicting manual session must not be applied: %d %s", applySelected.Code, applySelected.Body.String())
	}
	revisedResponse := scheduleAPIRawRequest(t, http.MethodPost, "/v1/schedules/generate", scheduleRequest{
		Date: date, Preview: true, PreserveAppointmentIDs: []string{},
	}, api.generate)
	if revisedResponse.Code != http.StatusOK {
		t.Fatalf("preview after deselecting the outside-hours session: %d %s", revisedResponse.Code, revisedResponse.Body.String())
	}
	var revised scheduleResponse
	if err := json.Unmarshal(revisedResponse.Body.Bytes(), &revised); err != nil {
		t.Fatal(err)
	}
	if revised.SelectionRequired || revised.UnscheduledCount != 0 || revised.PreserveAppointmentIDs == nil || len(revised.PreserveAppointmentIDs) != 0 {
		t.Fatalf("deselecting the invalid manual session should allow a fresh schedule: %+v", revised)
	}
	applyRevised := scheduleAPIRawRequest(t, http.MethodPost, "/v1/schedules/generate", scheduleRequest{
		Date: date, SnapshotToken: revised.SnapshotToken, PreserveAppointmentIDs: []string{},
	}, api.generate)
	if applyRevised.Code != http.StatusOK {
		t.Fatalf("apply schedule after deselecting invalid manual session: %d %s", applyRevised.Code, applyRevised.Body.String())
	}
	var count int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM appointments WHERE source_plan_date=$1 AND status='scheduled' AND start_at::time >= '10:30'", date).Scan(&count); err != nil || count != 1 {
		t.Fatalf("the selected schedule should replace the invalid manual row with an in-hours appointment: %d %v", count, err)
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
		{ID: "extra", Name: "Extra", DurationMinutes: 20, PreparationMinutes: 10, MinIntervalDays: 1, DefaultWeeklyCount: 5, DefaultSessionCount: 1, IsOptional: true, Room: "optional-room"},
	}
	call := func(method, path string, payload any, handler func(http.ResponseWriter, *http.Request), id string, want int) *httptest.ResponseRecorder {
		t.Helper()
		body, _ := json.Marshal(payload)
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		if path == "/v1/procedures" {
			req = catalogMutationRequest(t, api, method, path, bytes.NewReader(body))
		}
		if id != "" {
			req.SetPathValue("id", id)
		}
		if path == "/v1/schedules/generate" || path == "/v1/schedules/supplement" {
			w := scheduleAPIRequest(t, method, path, payload, handler)
			if w.Code != want {
				t.Fatalf("%s %s: want %d got %d: %s", method, path, want, w.Code, w.Body.String())
			}
			return w
		}
		w := httptest.NewRecorder()
		handler(w, req)
		if w.Code != want {
			t.Fatalf("%s %s: want %d got %d: %s", method, path, want, w.Code, w.Body.String())
		}
		return w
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
	if _, err := db.Exec(ctx, "UPDATE appointments SET room='optional-room' WHERE id='extra'"); err != nil {
		t.Fatal(err)
	}
	item := appointment{ID: "extra", Title: "Extra", StartAt: date + "T09:30", EndAt: date + "T10:00", Color: "blue", Status: "scheduled", GeneratedByPlanner: true, PatientNumber: &patient, Room: "optional-room"}
	call(http.MethodPut, "/v1/appointments/extra", item, api.saveAppointment, "extra", 200)
	item.EndAt = date + "T09:50"
	call(http.MethodPut, "/v1/appointments/extra", item, api.saveAppointment, "extra", 409)
	item.EndAt = date + "T10:00"
	item.Room = "unrelated-room"
	call(http.MethodPut, "/v1/appointments/extra", item, api.saveAppointment, "extra", 409)
	item.Room = "optional-room"
	item.StartAt, item.EndAt = date+"T09:35", date+"T10:05"
	call(http.MethodPut, "/v1/appointments/extra", item, api.saveAppointment, "extra", 409)
	var unchanged int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM appointments WHERE id='extra' AND start_at::time='09:30' AND end_at::time='10:00' AND room='optional-room' AND is_optional AND manually_modified").Scan(&unchanged); err != nil || unchanged != 1 {
		t.Fatalf("rejected edit changed the saved session: %d %v", unchanged, err)
	}
	// The automatic anchors can be packed contiguously without the extra.
	// The preview must expose the manually edited optional session so the
	// user can choose whether it stays fixed or is recalculated.
	conflictResponse := call(http.MethodPost, "/v1/schedules/generate", scheduleRequest{Date: date, Preview: true}, api.generate, "", 200)
	var conflictPreview scheduleResponse
	if err := json.Unmarshal(conflictResponse.Body.Bytes(), &conflictPreview); err != nil {
		t.Fatal(err)
	}
	if !conflictPreview.SelectionRequired || len(conflictPreview.SelectableAppointments) != 1 || conflictPreview.SelectableAppointments[0].ID != "extra" {
		t.Fatalf("expected explicit optional selection conflict: %+v", conflictPreview)
	}
	applyConflict := call(http.MethodPost, "/v1/schedules/generate", scheduleRequest{Date: date, PreserveAppointmentIDs: conflictPreview.PreserveAppointmentIDs}, api.generate, "", 409)
	if !strings.Contains(applyConflict.Body.String(), "protected optional session does not fit new mandatory schedule") {
		t.Fatalf("expected selected optional conflict on apply: %s", applyConflict.Body.String())
	}
	if err := db.QueryRow(ctx, "SELECT count(*) FROM appointments WHERE source_plan_date=$1 AND status='scheduled'", date).Scan(&unchanged); err != nil || unchanged != 3 {
		t.Fatalf("optional conflict changed existing schedule: %d %v", unchanged, err)
	}
	// With fixed mandatory anchors, the extra still fits and regeneration
	// must preserve it.
	if _, err := db.Exec(ctx, "UPDATE appointments SET manually_modified=true WHERE id IN ('anchor-a','anchor-b')"); err != nil {
		t.Fatal(err)
	}
	call(http.MethodPost, "/v1/schedules/generate", scheduleRequest{Date: date, Preview: true}, api.generate, "", 200)
	// A change to the catalog room must not invalidate an existing booking.
	procedures[2].Room = "new-room"
	call(http.MethodPut, "/v1/procedures", procedures, api.saveProcedures, "", 200)
	item.StartAt, item.EndAt = date+"T10:00", date+"T10:30"
	call(http.MethodPut, "/v1/appointments/extra", item, api.saveAppointment, "extra", 200)
	call(http.MethodPost, "/v1/schedules/generate", scheduleRequest{Date: date, Preview: true}, api.generate, "", 200)
	call(http.MethodPost, "/v1/schedules/generate", scheduleRequest{Date: date}, api.generate, "", 200)
	if err := db.QueryRow(ctx, "SELECT count(*) FROM appointments WHERE id='extra' AND start_at::time='10:00' AND end_at::time='10:30' AND room='optional-room' AND is_optional AND manually_modified").Scan(&unchanged); err != nil || unchanged != 1 {
		t.Fatalf("regeneration changed booked room snapshot: %d %v", unchanged, err)
	}
	item.Room = "new-room"
	call(http.MethodPut, "/v1/appointments/extra", item, api.saveAppointment, "extra", 200)
	call(http.MethodPost, "/v1/schedules/generate", scheduleRequest{Date: date, Preview: true}, api.generate, "", 200)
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
	// Manual movement must also preserve the allowed non-grid continuation
	// of a mandatory 35-minute treatment.
	procedures[2].IsOptional = true
	procedures[0].DurationMinutes = 35
	call(http.MethodPut, "/v1/procedures", procedures, api.saveProcedures, "", 200)
	first := appointment{ID: "anchor-a", Title: "Before", StartAt: date + "T09:00", EndAt: date + "T09:35", Color: "blue", Status: "scheduled", GeneratedByPlanner: true, PatientNumber: &patient}
	call(http.MethodPut, "/v1/appointments/anchor-a", first, api.saveAppointment, "anchor-a", 200)
	next := appointment{ID: "anchor-b", Title: "After", StartAt: date + "T09:35", EndAt: date + "T10:05", Color: "blue", Status: "scheduled", GeneratedByPlanner: true, PatientNumber: &patient}
	call(http.MethodPut, "/v1/appointments/anchor-b", next, api.saveAppointment, "anchor-b", 200)
	next.StartAt, next.EndAt = date+"T09:37", date+"T10:07"
	call(http.MethodPut, "/v1/appointments/anchor-b", next, api.saveAppointment, "anchor-b", 409)
	call(http.MethodDelete, "/v1/appointments/anchor-b", nil, api.deleteAppointment, "anchor-b", 204)
}

func TestManualMoveRespectsHighSeverityDailyOrderWithoutPair(t *testing.T) {
	db := isolatedScheduleDatabase(t)
	api := &server{db: db}
	const date = "2099-01-05"
	procedures := []procedure{
		{ID: "relax", Name: "Relax", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 5, DefaultSessionCount: 1, IsRelaxing: true},
		{ID: "complex", Name: "Complex", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 5, DefaultSessionCount: 1},
	}
	if r := courseRulesCatalogSave(t, api, procedures); r.Code != 200 {
		t.Fatalf("catalog: %d %s", r.Code, r.Body.String())
	}
	plan := dayPlan{Date: date, Plans: []patientPlan{{PatientNumber: 1, Severity: "high", StayDays: 2, ProcedureIDs: []string{"relax", "complex"}, ProcedureCounts: map[string]int{"relax": 1, "complex": 1}}}}
	if r := courseRulesRequest(t, api.saveDayPlan, "PUT", "/v1/day-plans", "", plan); r.Code != 200 {
		t.Fatalf("plan: %d %s", r.Code, r.Body.String())
	}
	ctx := context.Background()
	if _, err := db.Exec(ctx, `INSERT INTO appointments(id,title,start_at,end_at,color,status,generated_by_planner,patient_number,source_plan_date,source_procedure_id)
		VALUES ('relax','Relax','2099-01-05 09:00','2099-01-05 09:30','blue','scheduled',true,1,$1,'relax'),
		('complex','Complex','2099-01-05 11:00','2099-01-05 11:30','blue','scheduled',true,1,$1,'complex')`, date); err != nil {
		t.Fatal(err)
	}
	patient := 1
	item := appointment{ID: "relax", Title: "Relax", StartAt: date + "T12:00", EndAt: date + "T12:30", Color: "blue", Status: "scheduled", GeneratedByPlanner: true, PatientNumber: &patient}
	r := courseRulesRequest(t, api.saveAppointment, "PUT", "/v1/appointments/relax", item.ID, item)
	if r.Code != 409 || !strings.Contains(r.Body.String(), "relaxing procedure") {
		t.Fatalf("invalid daily order accepted: %d %s", r.Code, r.Body.String())
	}
	item.StartAt, item.EndAt = date+"T10:00", date+"T10:30"
	r = courseRulesRequest(t, api.saveAppointment, "PUT", "/v1/appointments/relax", item.ID, item)
	if r.Code != 200 {
		t.Fatalf("valid move rejected: %d %s", r.Code, r.Body.String())
	}
}
