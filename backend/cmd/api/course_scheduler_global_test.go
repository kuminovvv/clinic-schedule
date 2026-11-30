package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestGlobalSearchRearrangesEarlierPatient(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	config := settings{TimeStepMinutes: 10, WorkWeek: defaultWorkWeek()}
	p := procedure{ID: "bath", Name: "Ванна", Room: "bath", DurationMinutes: 90, MinIntervalDays: 1, DefaultWeeklyCount: 5}
	procedures := map[string]procedure{p.ID: p}
	// The first patient can attend on either day. The second can only
	// attend on day one. External occupancy leaves one slot on each day.
	plans := []patientPlan{
		{PatientNumber: 1, Severity: "medium", StayDays: 2, ProcedureIDs: []string{p.ID}, ProcedureCounts: map[string]int{p.ID: 1}},
		{PatientNumber: 2, Severity: "medium", StayDays: 1, ProcedureIDs: []string{p.ID}, ProcedureCounts: map[string]int{p.ID: 1}},
	}
	var occupied []timeSlot
	other := 99
	for i := 0; i < 2; i++ {
		day := start.AddDate(0, 0, i)
		occupied = append(occupied, timeSlot{start: time.Date(day.Year(), day.Month(), day.Day(), 10, 30, 0, 0, time.Local), end: time.Date(day.Year(), day.Month(), day.Day(), 16, 0, 0, 0, time.Local), patient: &other, room: "BATH"})
	}
	initial, err := createCourseScheduleFast(start, plans, procedures, config, occupied, nil)
	if err != nil {
		t.Fatal(err)
	}
	if initial.ScheduledCount != 1 {
		t.Fatalf("expected initial dead end, got %+v", initial)
	}
	result, err := finishMandatoryCourseSearch(context.Background(), start, plans, procedures, config, occupied, nil, initial)
	if err != nil || result.SearchStatus != "complete" || result.ScheduledCount != 2 {
		t.Fatalf("rearrangement failed: %+v %v", result, err)
	}
	for _, a := range result.Appointments {
		if *a.PatientNumber == 1 && a.StartAt != "2026-12-02T09:00" || *a.PatientNumber == 2 && a.StartAt != "2026-12-01T09:00" {
			t.Fatal(a)
		}
	}
}

func TestGlobalSearchProvesRoomCapacity(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)
	config := settings{TimeStepMinutes: 10, WorkWeek: defaultWorkWeek()}
	p := procedure{ID: "bath", Name: "Ванна", Room: "Ванна", DurationMinutes: 90, MinIntervalDays: 1, DefaultWeeklyCount: 5}
	procedures := map[string]procedure{p.ID: p}
	var plans []patientPlan
	for i := 1; i <= 4; i++ {
		plans = append(plans, patientPlan{PatientNumber: i, Severity: "medium", StayDays: 1, ProcedureIDs: []string{p.ID}, ProcedureCounts: map[string]int{p.ID: 1}})
	}
	initial, err := createCourseScheduleFast(start, plans, procedures, config, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := finishMandatoryCourseSearch(context.Background(), start, plans, procedures, config, nil, nil, initial)
	if err != nil || result.SearchStatus != "infeasible" || result.ScheduledCount != 3 || !strings.Contains(result.InfeasibilityProof, "не более 3 сеансов") {
		t.Fatalf("expected proved room bound, got %+v %v", result, err)
	}
}

func TestGlobalSearchHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := createCourseScheduleGlobal(ctx, time.Now(), nil, nil, settings{}, nil, nil, scheduleResponse{UnscheduledCount: 1})
	if err != context.Canceled {
		t.Fatalf("expected cancellation, got %v", err)
	}
}
