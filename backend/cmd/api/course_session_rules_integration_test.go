package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func courseRulesRequest(t *testing.T, handler func(http.ResponseWriter, *http.Request), method, path, id string, value any) *httptest.ResponseRecorder {
	t.Helper()
	if path == "/v1/schedules/generate" || path == "/v1/schedules/supplement" {
		return scheduleAPIRequest(t, method, path, value, handler)
	}
	body, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if id != "" {
		req.SetPathValue("id", id)
	}
	recorder := httptest.NewRecorder()
	handler(recorder, req)
	return recorder
}

func courseRulesCatalogSave(t *testing.T, api *server, value any) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	request := catalogMutationRequest(t, api, http.MethodPut, "/v1/procedures", bytes.NewReader(body))
	response := httptest.NewRecorder()
	api.saveProcedures(response, request)
	return response
}

func createPairedPatientForTest(t *testing.T, api *server, day string, stay int) []appointment {
	t.Helper()
	procedures := []procedure{
		{ID: "paired-relax", Name: "Relax", DurationMinutes: 40, IsRelaxing: true, MinIntervalDays: 1, DefaultWeeklyCount: 7},
		{ID: "paired-target", Name: "Complex", DurationMinutes: 40, MinIntervalDays: 1, DefaultWeeklyCount: 7},
	}
	if got := courseRulesCatalogSave(t, api, procedures); got.Code != 200 {
		t.Fatalf("save procedures: %d %s", got.Code, got.Body.String())
	}
	plan := dayPlan{Date: day, Plans: []patientPlan{{
		PatientNumber: 1, Severity: "high", StayDays: stay,
		ProcedureIDs:           []string{"paired-relax", "paired-target"},
		ProcedureCounts:        map[string]int{"paired-relax": 1, "paired-target": 1},
		ProcedurePrerequisites: map[string]string{"paired-target": "paired-relax"},
	}}}
	if got := courseRulesRequest(t, api.saveDayPlan, "PUT", "/v1/day-plans", "", plan); got.Code != 200 {
		t.Fatalf("save paired plan: %d %s", got.Code, got.Body.String())
	}
	generated := courseRulesRequest(t, api.generate, "POST", "/v1/schedules/generate", "", scheduleRequest{Date: day})
	if generated.Code != 200 {
		t.Fatalf("generate pair: %d %s", generated.Code, generated.Body.String())
	}
	var output scheduleResponse
	if err := json.Unmarshal(generated.Body.Bytes(), &output); err != nil {
		t.Fatal(err)
	}
	if output.ScheduledCount != 2 || output.UnscheduledCount != 0 {
		t.Fatalf("missing prerequisite pair: %+v", output)
	}
	return output.Appointments
}

func TestManualMoveAndCancellationKeepPrerequisitePairIntegration(t *testing.T) {
	db := isolatedScheduleDatabase(t)
	api := &server{db: db}
	day := "2099-01-05"
	items := createPairedPatientForTest(t, api, day, 2)
	var relax, complex appointment
	for _, item := range items {
		if item.ProcedureID == "paired-relax" {
			relax = item
		} else {
			complex = item
		}
	}
	if relax.ID == "" || complex.ID == "" || relax.EndAt > complex.StartAt {
		t.Fatalf("invalid generated prerequisite order: %+v", items)
	}
	relax.StartAt, relax.EndAt = "2099-01-06T09:00", "2099-01-06T09:40"
	if result := courseRulesRequest(t, api.saveAppointment, "PUT", "/v1/appointments/"+relax.ID, relax.ID, relax); result.Code != http.StatusConflict {
		t.Fatalf("moving prerequisite away from target should fail: %d %s", result.Code, result.Body.String())
	}
	complex.StartAt, complex.EndAt = "2099-01-06T09:00", "2099-01-06T09:40"
	if result := courseRulesRequest(t, api.saveAppointment, "PUT", "/v1/appointments/"+complex.ID, complex.ID, complex); result.Code != http.StatusConflict {
		t.Fatalf("moving complex treatment away from prerequisite should fail: %d %s", result.Code, result.Body.String())
	}
	otherPatient := 2
	complex.PatientNumber = &otherPatient
	if result := courseRulesRequest(t, api.saveAppointment, "PUT", "/v1/appointments/"+complex.ID, complex.ID, complex); result.Code != http.StatusConflict {
		t.Fatalf("reassigning generated complex treatment should fail: %d %s", result.Code, result.Body.String())
	}
	if result := courseRulesRequest(t, api.deleteAppointment, "DELETE", "/v1/appointments/"+relax.ID, relax.ID, nil); result.Code != http.StatusConflict {
		t.Fatalf("cancelling required relaxation should fail: %d %s", result.Code, result.Body.String())
	}
	if result := courseRulesRequest(t, api.deleteAppointment, "DELETE", "/v1/appointments/"+complex.ID, complex.ID, nil); result.Code != http.StatusNoContent {
		t.Fatalf("cancelling target should succeed: %d %s", result.Code, result.Body.String())
	}
	if result := courseRulesRequest(t, api.deleteAppointment, "DELETE", "/v1/appointments/"+relax.ID, relax.ID, nil); result.Code != http.StatusNoContent {
		t.Fatalf("cancelling now-unused relaxation should succeed: %d %s", result.Code, result.Body.String())
	}
	var cancelled int
	if err := db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE source_plan_date=$1 AND status='cancelled'", day).Scan(&cancelled); err != nil || cancelled != 2 {
		t.Fatalf("expected both appointments to be cancelled: %d %v", cancelled, err)
	}
}

func TestManualCourseGridDoesNotBorrowAppointmentFromAnotherSameDatePlanIntegration(t *testing.T) {
	db := isolatedScheduleDatabase(t)
	api := &server{db: db}
	ctx := context.Background()
	const date = "2099-01-05"
	if response := courseRulesCatalogSave(t, api, []procedure{
		{ID: "grid-previous", Name: "Previous", DurationMinutes: 35, MinIntervalDays: 1, DefaultWeeklyCount: 7, Room: "room-b"},
		{ID: "grid-target", Name: "Target", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7, Room: "room-a"},
	}); response.Code != http.StatusOK {
		t.Fatalf("save procedures: %d %s", response.Code, response.Body.String())
	}
	createPlan := func(name string) dayPlan {
		rec := identityAPIRequest(t, api, http.MethodPost, "/v1/day-plans", createDayPlanRequest{Date: date, Name: name}, api.createDayPlan, "")
		if rec.Code != http.StatusCreated {
			t.Fatalf("create plan %q: %d %s", name, rec.Code, rec.Body.String())
		}
		var plan dayPlan
		if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil {
			t.Fatal(err)
		}
		return plan
	}
	savePlan := func(plan dayPlan, patientNumber int) dayPlan {
		plan.Plans = []patientPlan{{
			PatientNumber: patientNumber, Severity: "medium", StayDays: 3,
			ArrivalDate: date, DepartureDate: "2099-01-07",
			ProcedureIDs:    []string{"grid-previous", "grid-target"},
			ProcedureCounts: map[string]int{"grid-previous": 1, "grid-target": 1},
		}}
		rec := identityAPIRequest(t, api, http.MethodPut, "/v1/day-plans/"+plan.PlanID, plan, api.saveDayPlan, plan.PlanID)
		if rec.Code != http.StatusOK {
			t.Fatalf("save plan %s: %d %s", plan.PlanID, rec.Code, rec.Body.String())
		}
		var saved dayPlan
		if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil {
			t.Fatal(err)
		}
		return saved
	}
	first := savePlan(createPlan("First"), 1)
	second := savePlan(createPlan("Second"), 7)
	if _, err := db.Exec(ctx, `INSERT INTO appointments
		(id,title,start_at,end_at,color,status,generated_by_planner,manually_modified,patient_number,source_plan_date,source_plan_id,source_course_id,source_procedure_id,room,is_optional)
		VALUES
		('grid-other-plan','Previous', $1::timestamp, $2::timestamp,'blue','scheduled',true,false,7,$3::date,$4::uuid,$5::uuid,'grid-previous','room-b',false),
		('grid-candidate','Target', $6::timestamp, $7::timestamp,'teal','scheduled',true,false,7,$3::date,$8::uuid,NULL,'grid-target','room-a',false)`,
		date+" 09:00", date+" 09:35", date, second.PlanID, second.Plans[0].CourseID,
		date+" 10:00", date+" 10:30", first.PlanID); err != nil {
		t.Fatal(err)
	}
	patientNumber := 7
	candidate := appointment{
		Title: "Target", StartAt: date + "T09:35", EndAt: date + "T10:05", Color: "teal",
		Status: "scheduled", GeneratedByPlanner: true, PatientNumber: &patientNumber, Room: "room-a",
	}
	rejected := courseRulesRequest(t, api.saveAppointment, http.MethodPut, "/v1/appointments/grid-candidate", "grid-candidate", candidate)
	if rejected.Code != http.StatusConflict || !strings.Contains(rejected.Body.String(), "calendar time step") {
		t.Fatalf("another same-date plan must not satisfy the candidate's off-grid mandatory chain: %d %s", rejected.Code, rejected.Body.String())
	}
	var unchanged string
	if err := db.QueryRow(ctx, `SELECT to_char(start_at,'YYYY-MM-DD"T"HH24:MI') FROM appointments WHERE id='grid-candidate'`).Scan(&unchanged); err != nil || unchanged != date+"T10:00" {
		t.Fatalf("rejected cross-plan move changed the appointment: start=%q err=%v", unchanged, err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO appointments
		(id,title,start_at,end_at,color,status,generated_by_planner,manually_modified,patient_number,source_plan_date,source_plan_id,source_procedure_id,room,is_optional)
		VALUES ('grid-same-plan','Previous in first plan',$1::timestamp,$2::timestamp,'blue','scheduled',true,false,7,$3::date,$4::uuid,'grid-previous','room-c',false)`,
		date+" 09:00", date+" 09:35", date, first.PlanID); err != nil {
		t.Fatal(err)
	}
	accepted := courseRulesRequest(t, api.saveAppointment, http.MethodPut, "/v1/appointments/grid-candidate", "grid-candidate", candidate)
	if accepted.Code != http.StatusOK {
		t.Fatalf("a same-plan mandatory chain should still permit the off-grid continuation: %d %s", accepted.Code, accepted.Body.String())
	}
}

func TestManualMoveRespectsRollingWeeklyCourseLimitIntegration(t *testing.T) {
	db := isolatedScheduleDatabase(t)
	api := &server{db: db}
	day := "2099-01-05"
	p := []procedure{{ID: "weekly-relax", Name: "Relax", DurationMinutes: 40, MinIntervalDays: 1, DefaultWeeklyCount: 1, IsRelaxing: true}}
	if r := courseRulesCatalogSave(t, api, p); r.Code != 200 {
		t.Fatalf("save: %d %s", r.Code, r.Body.String())
	}
	plan := dayPlan{Date: day, Plans: []patientPlan{{PatientNumber: 1, Severity: "high", StayDays: 9, ProcedureIDs: []string{"weekly-relax"}, ProcedureCounts: map[string]int{"weekly-relax": 2}}}}
	if r := courseRulesRequest(t, api.saveDayPlan, "PUT", "/v1/day-plans", "", plan); r.Code != 200 {
		t.Fatalf("plan: %d %s", r.Code, r.Body.String())
	}
	result := courseRulesRequest(t, api.generate, "POST", "/v1/schedules/generate", "", scheduleRequest{Date: day})
	if result.Code != 200 {
		t.Fatalf("generate: %d %s", result.Code, result.Body.String())
	}
	var output scheduleResponse
	if err := json.Unmarshal(result.Body.Bytes(), &output); err != nil {
		t.Fatal(err)
	}
	if len(output.Appointments) != 2 {
		t.Fatalf("expected two weekly sessions: %+v", output)
	}
	latest := output.Appointments[1]
	latest.StartAt, latest.EndAt = "2099-01-06T09:00", "2099-01-06T09:40"
	if r := courseRulesRequest(t, api.saveAppointment, "PUT", "/v1/appointments/"+latest.ID, latest.ID, latest); r.Code != http.StatusConflict {
		t.Fatalf("move must not exceed weekly count: %d %s", r.Code, r.Body.String())
	}
}

func TestAbsenceMovesMandatoryPairTogetherIntegration(t *testing.T) {
	db := isolatedScheduleDatabase(t)
	api := &server{db: db}
	day := "2099-01-05"
	createPairedPatientForTest(t, api, day, 2)
	preview := courseRulesRequest(t, api.savePatientAbsence, "POST", "/v1/patient-absences", "", patientAbsence{
		Date: day, PatientNumber: 1, From: day, To: day, Reason: "illness", Preview: true,
	})
	if preview.Code != 200 {
		t.Fatalf("absence preview: %d %s", preview.Code, preview.Body.String())
	}
	var output absenceResult
	if err := json.Unmarshal(preview.Body.Bytes(), &output); err != nil {
		t.Fatal(err)
	}
	if output.UnscheduledCount != 0 || output.RescheduledCount != 2 {
		t.Fatalf("absence should relocate the entire pair: %+v", output)
	}
	if output.SnapshotToken == "" {
		t.Fatal("absence preview did not return snapshotToken")
	}
	if output.Appointments[0].StartAt[:10] != "2099-01-06" || output.Appointments[1].StartAt[:10] != "2099-01-06" {
		t.Fatalf("pair must relocate to the same following date: %+v", output.Appointments)
	}
	apply := courseRulesRequest(t, api.savePatientAbsence, "POST", "/v1/patient-absences", "", patientAbsence{
		Date: day, PatientNumber: 1, From: day, To: day, Reason: "illness", SnapshotToken: output.SnapshotToken,
	})
	if apply.Code != 200 {
		t.Fatalf("apply pair relocation: %d %s", apply.Code, apply.Body.String())
	}
}
