package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestActiveWorkspaceIsStableAndCoursesAreNotBoundToItsAnchorDate(t *testing.T) {
	db := isolatedScheduleDatabase(t)
	api := &server{db: db}
	ctx := context.Background()

	getActive := func() dayPlan {
		t.Helper()
		rec := httptest.NewRecorder()
		api.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/day-plans/active", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("get active workspace: HTTP %d %s", rec.Code, rec.Body.String())
		}
		var plan dayPlan
		if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil {
			t.Fatal(err)
		}
		return plan
	}

	initial := getActive()
	if initial.PlanID == "" || initial.Name != "Рабочий план" || len(initial.Plans) != 0 {
		t.Fatalf("migration must initialize one empty active workspace: %+v", initial)
	}

	patientNumber := 71
	payload := dayPlan{
		Revision:              initial.Revision,
		SelectedPatientNumber: &patientNumber,
		Plans: []patientPlan{{
			PatientNumber:   patientNumber,
			Severity:        "medium",
			ArrivalDate:     "2028-04-10",
			DepartureDate:   "2028-04-14",
			StayDays:        5,
			ProcedureIDs:    []string{},
			ProcedureCounts: map[string]int{},
		}},
	}
	// Exercise the real router: manually setting PathValue masks literal-route bugs.
	rec := scheduleAPIRawRequest(t, http.MethodPut, "/v1/day-plans/active", payload, api.routes().ServeHTTP)
	if rec.Code != http.StatusOK {
		t.Fatalf("save active workspace without plan date: HTTP %d %s", rec.Code, rec.Body.String())
	}
	var saved dayPlan
	if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.PlanID != initial.PlanID || len(saved.Plans) != 1 || saved.Plans[0].CourseID == "" || saved.Plans[0].ArrivalDate != "2028-04-10" || saved.Plans[0].DepartureDate != "2028-04-14" {
		t.Fatalf("course must keep stable workspace/course IDs and independent treatment dates: before=%+v after=%+v", initial, saved)
	}

	var planCount, activeCount int
	if err := db.QueryRow(ctx, "SELECT count(*),count(*) FILTER (WHERE is_active) FROM day_plans").Scan(&planCount, &activeCount); err != nil {
		t.Fatal(err)
	}
	if planCount != 1 || activeCount != 1 {
		t.Fatalf("expected exactly one active workspace, got plans=%d active=%d", planCount, activeCount)
	}

	loaded := getActive()
	if loaded.PlanID != initial.PlanID || loaded.Plans[0].CourseID != saved.Plans[0].CourseID {
		t.Fatalf("active workspace/course identity changed after reload: %+v", loaded)
	}
}
