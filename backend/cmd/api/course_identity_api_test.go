package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func identityAPIRequest(t *testing.T, api *server, method, path string, payload any, handler func(http.ResponseWriter, *http.Request), pathID string) *httptest.ResponseRecorder {
	t.Helper()
	if path == "/v1/schedules/generate" || path == "/v1/schedules/supplement" {
		return scheduleAPIRequest(t, method, path, payload, handler)
	}
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if pathID != "" {
		req.SetPathValue("id", pathID)
	}
	rec := httptest.NewRecorder()
	handler(rec, req)
	return rec
}

func TestSameDatePlansKeepCoursesAppointmentsAndAbsencesIndependent(t *testing.T) {
	db := isolatedScheduleDatabase(t)
	api := &server{db: db}
	ctx := context.Background()
	const date = "2099-08-03"
	for _, statement := range []string{
		`INSERT INTO procedures(id,name,duration_minutes,preparation_minutes,min_interval_days,default_weekly_count,default_session_count,room,is_optional)
		 VALUES('identity-room-a','Room A',30,0,1,7,1,'room-a',false)`,
		`INSERT INTO procedures(id,name,duration_minutes,preparation_minutes,min_interval_days,default_weekly_count,default_session_count,room,is_optional)
		 VALUES('identity-room-b','Room B',30,0,1,7,1,'room-b',false)`,
		`INSERT INTO procedures(id,name,duration_minutes,preparation_minutes,min_interval_days,default_weekly_count,default_session_count,room,is_optional)
		 VALUES('identity-extra','Extra',30,0,1,7,1,'room-a',false)`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}

	create := func(name string) dayPlan {
		rec := identityAPIRequest(t, api, http.MethodPost, "/v1/day-plans", createDayPlanRequest{Date: date, Name: name}, api.createDayPlan, "")
		if rec.Code != http.StatusCreated {
			t.Fatalf("create plan %q: HTTP %d %s", name, rec.Code, rec.Body.String())
		}
		var plan dayPlan
		if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil {
			t.Fatal(err)
		}
		return plan
	}
	first := create("Morning course")
	second := create("Afternoon course")
	if first.PlanID == "" || second.PlanID == "" || first.PlanID == second.PlanID {
		t.Fatalf("plans on one date must have independent UUIDs: first=%+v second=%+v", first, second)
	}

	save := func(plan dayPlan, procedureID string) dayPlan {
		plan.Plans = []patientPlan{{
			PatientNumber: 7, Severity: "medium", StayDays: 3,
			ArrivalDate: date, DepartureDate: "2099-08-05",
			ProcedureIDs: []string{procedureID}, ProcedureCounts: map[string]int{procedureID: 1},
		}}
		rec := identityAPIRequest(t, api, http.MethodPut, "/v1/day-plans/"+plan.PlanID, plan, api.saveDayPlan, plan.PlanID)
		if rec.Code != http.StatusOK {
			t.Fatalf("save plan %s: HTTP %d %s", plan.PlanID, rec.Code, rec.Body.String())
		}
		var saved dayPlan
		if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil {
			t.Fatal(err)
		}
		return saved
	}
	first = save(first, "identity-room-a")
	second = save(second, "identity-room-b")
	if first.Plans[0].CourseID == "" || second.Plans[0].CourseID == "" || first.Plans[0].CourseID == second.Plans[0].CourseID {
		t.Fatalf("same patient number in different plans must have distinct course UUIDs: first=%+v second=%+v", first.Plans[0], second.Plans[0])
	}

	for _, planID := range []string{first.PlanID, second.PlanID} {
		rec := identityAPIRequest(t, api, http.MethodPost, "/v1/schedules/generate", scheduleRequest{PlanID: planID}, api.generate, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("generate plan %s: HTTP %d %s", planID, rec.Code, rec.Body.String())
		}
	}

	var firstAppointments, secondAppointments int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM appointments WHERE source_plan_id=$1 AND source_course_id=$2 AND patient_number=7`, first.PlanID, first.Plans[0].CourseID).Scan(&firstAppointments); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM appointments WHERE source_plan_id=$1 AND source_course_id=$2 AND patient_number=7`, second.PlanID, second.Plans[0].CourseID).Scan(&secondAppointments); err != nil {
		t.Fatal(err)
	}
	if firstAppointments != 1 || secondAppointments != 1 {
		t.Fatalf("generated appointments were mixed across same-date plans: first=%d second=%d", firstAppointments, secondAppointments)
	}

	dateLookup := httptest.NewRecorder()
	api.getDayPlan(dateLookup, httptest.NewRequest(http.MethodGet, "/v1/day-plans?date="+date, nil))
	if dateLookup.Code != http.StatusConflict {
		t.Fatalf("date-only plan lookup must be ambiguous: HTTP %d %s", dateLookup.Code, dateLookup.Body.String())
	}
	reportLookup := httptest.NewRecorder()
	api.getScheduleReport(reportLookup, httptest.NewRequest(http.MethodGet, "/v1/schedule-report?date="+date, nil))
	if reportLookup.Code != http.StatusConflict {
		t.Fatalf("date-only report lookup must be ambiguous: HTTP %d %s", reportLookup.Code, reportLookup.Body.String())
	}

	added := identityAPIRequest(t, api, http.MethodPost, "/v1/course-sessions", addCourseSessionRequest{
		PlanID: first.PlanID, CourseID: first.Plans[0].CourseID, PatientNumber: 7,
		ProcedureID: "identity-extra", Title: "Additional session",
		StartAt: "2099-08-03T10:00", EndAt: "2099-08-03T10:30", Color: "teal", Room: "room-a",
	}, api.addCourseSession, "")
	if added.Code != http.StatusCreated {
		t.Fatalf("add session by plan/course UUID: HTTP %d %s", added.Code, added.Body.String())
	}
	var addedAppointment appointment
	if err := json.Unmarshal(added.Body.Bytes(), &addedAppointment); err != nil {
		t.Fatal(err)
	}
	if addedAppointment.SourcePlanID != first.PlanID || addedAppointment.SourceCourseID != first.Plans[0].CourseID {
		t.Fatalf("added appointment lost stable course identity: %+v", addedAppointment)
	}

	absenceInput := patientAbsence{
		PlanID: first.PlanID, CourseID: first.Plans[0].CourseID, Date: date,
		PatientNumber: 7, From: "2099-08-05", To: "2099-08-05", Reason: "other",
		Preview: true,
	}
	absencePreview := identityAPIRequest(t, api, http.MethodPost, "/v1/patient-absences", absenceInput, api.savePatientAbsence, "")
	if absencePreview.Code != http.StatusOK {
		t.Fatalf("preview absence by course UUID: HTTP %d %s", absencePreview.Code, absencePreview.Body.String())
	}
	var absenceResultPreview absenceResult
	if err := json.Unmarshal(absencePreview.Body.Bytes(), &absenceResultPreview); err != nil || absenceResultPreview.SnapshotToken == "" {
		t.Fatalf("absence preview must return snapshotToken: result=%+v err=%v", absenceResultPreview, err)
	}
	absenceInput.Preview = false
	absenceInput.SnapshotToken = absenceResultPreview.SnapshotToken
	absence := identityAPIRequest(t, api, http.MethodPost, "/v1/patient-absences", absenceInput, api.savePatientAbsence, "")
	if absence.Code != http.StatusOK {
		t.Fatalf("save absence by course UUID: HTTP %d %s", absence.Code, absence.Body.String())
	}
	var firstAbsences, secondAbsences int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM patient_absences WHERE course_id=$1", first.Plans[0].CourseID).Scan(&firstAbsences); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, "SELECT count(*) FROM patient_absences WHERE course_id=$1", second.Plans[0].CourseID).Scan(&secondAbsences); err != nil {
		t.Fatal(err)
	}
	if firstAbsences != 1 || secondAbsences != 0 {
		t.Fatalf("absence crossed course boundary: first=%d second=%d", firstAbsences, secondAbsences)
	}
}
