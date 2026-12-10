package main

import (
	"testing"
	"time"
)

func TestPreviewRefinementComplexityUsesOnlyCurrentScheduleAndInput(t *testing.T) {
	day, plans, catalog, cfg := previewTestInput()
	plans[0].PatientNumber = 417
	plans[0].StayDays = 7
	plans[0].ProcedureCounts["p"] = 2
	second := testCoursePlan(1, 1, "medium", "p")
	second.PatientNumber = 921
	second.ProcedureCounts["p"] = 2
	plans = append(plans, second)
	makeAppointment := func(patient int) appointment {
		return appointment{PatientNumber: &patient, ProcedureID: "p", Room: "room-a"}
	}

	// One patient's incumbent occupies a shared room while another patient
	// still has demand there. The trigger uses no reference case or target.
	got := previewRefinementComplexity(day, plans, catalog, cfg, nil,
		scheduleResponse{Appointments: []appointment{makeAppointment(417)}})
	if !got.Eligible || got.ContendedRooms != 1 || got.DeficitPatients != 2 ||
		got.Reason != "shared-room-contention" {
		t.Fatalf("shared room should trigger refinement: %+v", got)
	}

	// Two patients with deficits in the same room also trigger refinement
	// before any appointment has been found for that resource.
	got = previewRefinementComplexity(day, plans, catalog, cfg, nil, scheduleResponse{})
	if !got.Eligible || got.SharedDeficitRooms != 1 || got.ContendedRooms != 0 {
		t.Fatalf("shared deficits should trigger refinement: %+v", got)
	}

	// A complete incumbent never triggers a repair pass.
	complete := []appointment{makeAppointment(417), makeAppointment(417), makeAppointment(921), makeAppointment(921)}
	got = previewRefinementComplexity(day, plans, catalog, cfg, nil,
		scheduleResponse{Appointments: complete})
	if got.Eligible || got.Missing != 0 || got.Reason != "complete" {
		t.Fatalf("complete schedule must not be refined: %+v", got)
	}
}

func TestPreviewRefinementComplexityDetectsTightAndMultiSeriesDeficits(t *testing.T) {
	day, plans, catalog, cfg := previewTestInput()
	plans[0].StayDays = 2
	plans[0].ProcedureCounts["p"] = 2
	catalog["q"] = procedure{ID: "q", Room: "room-b", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7}
	plans[0].ProcedureIDs = append(plans[0].ProcedureIDs, "q")
	plans[0].ProcedureCounts["q"] = 2
	got := previewRefinementComplexity(day, plans, catalog, cfg, nil, scheduleResponse{})
	if !got.Eligible || got.TightWindowSeries != 2 || got.MultiSeriesPatients != 1 ||
		got.Reason != "tight-patient-windows" {
		t.Fatalf("tight multi-series deficits should trigger refinement: %+v", got)
	}
}

func TestPreviewAdaptiveRefinementOptInAndBudgets(t *testing.T) {
	t.Setenv("CLINIC_CP_PREVIEW_REFINEMENT", "")
	if previewAdaptiveRefinementEnabled(true) {
		t.Fatal("short-trial refinement must remain opt-in")
	}
	if !previewAdaptiveRefinementEnabled(false) {
		t.Fatal("explicit adaptive preview should enable refinement by default")
	}
	t.Setenv("CLINIC_CP_PREVIEW_REFINEMENT", "1")
	if !previewAdaptiveRefinementEnabled(true) {
		t.Fatal("explicit short-trial opt-in was ignored")
	}
	t.Setenv("CLINIC_CP_PREVIEW_REFINEMENT", "0")
	if previewAdaptiveRefinementEnabled(false) {
		t.Fatal("explicit disable was ignored")
	}

	for _, tc := range []struct {
		seconds   int
		remaining time.Duration
		reserve   bool
		want      int
	}{
		{3, 10 * time.Second, true, 3},
		{3, 7 * time.Second, true, 2},
		{3, 6 * time.Second, true, 1},
		{3, 4 * time.Second, true, 3},
		{3, 7 * time.Second, false, 3},
	} {
		if got := previewAdaptiveRefinementExactSeconds(tc.seconds, tc.remaining, tc.reserve); got != tc.want {
			t.Fatalf("exact-pass budget for %+v: got %d want %d", tc, got, tc.want)
		}
	}
	for _, tc := range []struct {
		remaining time.Duration
		want      int
	}{{3 * time.Second, 0}, {4 * time.Second, 1}, {7 * time.Second, 4}, {12 * time.Second, 4}} {
		if got := previewAdaptiveRefinementSeconds(tc.remaining); got != tc.want {
			t.Fatalf("repair budget for %+v: got %d want %d", tc, got, tc.want)
		}
	}
}
