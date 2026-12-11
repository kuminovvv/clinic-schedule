package main

import (
	"testing"
	"time"
)

func TestCourseSearchSeedIsStableAndInputDerived(t *testing.T) {
	start := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	plans := []patientPlan{{
		PatientNumber: 1, Severity: "medium", StayDays: 5,
		ProcedureIDs: []string{"therapy"}, ProcedureCounts: map[string]int{"therapy": 2},
	}}
	procedures := map[string]procedure{
		"therapy": {ID: "therapy", Name: "Therapy", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 3},
	}
	configuration := settings{TimeStepMinutes: 10, WorkWeek: defaultWorkWeek()}
	first := courseSearchRNG(start, plans, procedures, configuration, nil, nil)
	second := courseSearchRNG(start, plans, procedures, configuration, nil, nil)
	for i := 0; i < 8; i++ {
		if a, b := first.Int63(), second.Int63(); a != b {
			t.Fatalf("equivalent inputs must produce a repeatable search sequence: %d != %d", a, b)
		}
	}

	changed := append([]patientPlan(nil), plans...)
	changed[0].ProcedureCounts = map[string]int{"therapy": 3}
	third := courseSearchRNG(start, changed, procedures, configuration, nil, nil)
	fourth := courseSearchRNG(start, plans, procedures, configuration, nil, nil)
	if third.Int63() == fourth.Int63() {
		t.Fatal("a changed course must not reuse a fixed search seed")
	}
}
