package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestPreviewFinalFairScoreOrdersExactFractionsAndCoverage(t *testing.T) {
	ids := []int{1, 2, 3}
	required := map[int]int{1: 2, 2: 3, 3: 6}
	before := previewFinalFairScore(ids, required, map[int]int{1: 2, 2: 0, 3: 3})
	after := previewFinalFairScore(ids, required, map[int]int{1: 1, 2: 1, 3: 3})
	if !previewFinalFairBetter(after, before) || previewFinalFairBetter(before, after) {
		t.Fatal("coverage must be preferred before worst fraction")
	}
	sameCovered := previewFinalFairScore(ids, required, map[int]int{1: 1, 2: 2, 3: 3})
	lessFair := previewFinalFairScore(ids, required, map[int]int{1: 2, 2: 1, 3: 3})
	if !previewFinalFairBetter(sameCovered, lessFair) || previewFinalFairBetter(lessFair, sameCovered) {
		t.Fatal("exact worst-fraction comparison must be lexicographic")
	}
}

// Offline, read-only diagnostic on a PREVIOUS FRESH solver result. The
// reference is used only for independent clinical auditing after the
// improvement; it is never an optimizer hint or an initial assignment.
func TestBounded50FinalFairnessSavedIncumbent(t *testing.T) {
	dir := os.Getenv("CLINIC_BOUNDED50_INPUT_DIR")
	run := os.Getenv("CLINIC_BOUNDED50_FINAL_FAIR_RUN")
	name := os.Getenv("CLINIC_BOUNDED50_FINAL_FAIR_CASE")
	if dir == "" || run == "" || name == "" {
		t.Skip("explicit read-only saved-incumbent diagnostic required")
	}
	in, err := bounded50ReadInput(dir, name)
	if err != nil {
		t.Fatal(err)
	}
	before, err := cp30ReadCertificate(filepath.Join(run, name+".certificate.json"),
		in, name, mandatoryDemand(in.plans, in.procedures))
	if err != nil {
		t.Fatal(err)
	}
	_, oldFair, err := bounded50AuditResult(dir, name, in, before)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	after, improved := previewGreedyFinalFairness(context.Background(), in.start, in.plans,
		in.procedures, in.cfg, in.occupied, in.absences, before, 900*time.Millisecond)
	_, newFair, err := bounded50AuditResult(dir, name, in, after)
	if err != nil {
		t.Fatalf("saved incumbent fairness candidate failed independent audit: %v", err)
	}
	if after.ScheduledCount != before.ScheduledCount || newFair.WorstRatio < oldFair.WorstRatio {
		t.Fatal("final fairness phase reduced count or worst-patient completion")
	}
	t.Logf("FINAL_FAIR_DIAGNOSTIC %s count=%d oldWorst=%.4f newWorst=%.4f changed=%t seconds=%.3f",
		name, after.ScheduledCount, oldFair.WorstRatio, newFair.WorstRatio,
		improved, time.Since(start).Seconds())
}

func TestPreviewGreedyFinalFairnessPreservesSlotsAndUpdatesUnscheduled(t *testing.T) {
	day := time.Date(2026, 12, 7, 0, 0, 0, 0, time.Local)
	plans := []patientPlan{
		{PatientNumber: 1, Severity: "medium", StayDays: 2, ProcedureIDs: []string{"p"}, ProcedureCounts: map[string]int{"p": 2}},
		{PatientNumber: 2, Severity: "medium", StayDays: 2, ProcedureIDs: []string{"p"}, ProcedureCounts: map[string]int{"p": 2}},
	}
	catalog := map[string]procedure{"p": {ID: "p", Name: "Therapy", Room: "A", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7}}
	cfg := settings{TimeStepMinutes: 10, WorkWeek: defaultWorkWeek()}
	slots := []optimizedSlot{
		{PatientNumber: 1, ProcedureID: "p", StartAt: "2026-12-07T09:00", EndAt: "2026-12-07T09:30"},
		{PatientNumber: 1, ProcedureID: "p", StartAt: "2026-12-08T09:00", EndAt: "2026-12-08T09:30"},
	}
	before, err := validateOptimizedSchedule(day, plans, catalog, cfg, nil, nil, slots)
	if err != nil {
		t.Fatal(err)
	}
	after, changed := previewGreedyFinalFairness(context.Background(), day, plans, catalog, cfg, nil, nil, before, time.Second)
	if !changed || after.ScheduledCount != before.ScheduledCount || after.UnscheduledCount != before.UnscheduledCount {
		t.Fatalf("fixed-count fairness improvement not found: changed=%t, count=%d", changed, after.ScheduledCount)
	}
	if n, d := previewWorstRatio(plans, catalog, after); n*2 != d || len(after.UnscheduledPatients) != 2 {
		t.Fatalf("expected 1/2 completion for each patient and correct missing counts: ratio=%d/%d missing=%v", n, d, after.UnscheduledPatients)
	}
	for _, a := range after.Appointments {
		want := "Пациент 1 · Therapy"
		if *a.PatientNumber == 2 {
			want = "Пациент 2 · Therapy"
		}
		if a.Title != want {
			t.Fatalf("displayed patient differs from assigned patient: got %q want %q", a.Title, want)
		}
	}
	for i := range slots {
		if before.Appointments[i].StartAt != after.Appointments[i].StartAt ||
			before.Appointments[i].EndAt != after.Appointments[i].EndAt ||
			before.Appointments[i].Room != after.Appointments[i].Room ||
			before.Appointments[i].ProcedureID != after.Appointments[i].ProcedureID {
			t.Fatal("final fairness pass changed room inventory, treatment or time")
		}
	}
	if err := validateGeneratedCourse(day, plans, catalog, cfg, nil, nil, after); err != nil {
		t.Fatal(err)
	}
	// The input was never mutated; the original remains the safe fallback.
	if *before.Appointments[0].PatientNumber != 1 || *before.Appointments[1].PatientNumber != 1 {
		t.Fatal("final fairness pass mutated the original incumbent")
	}
}

func TestPreviewGreedyFinalFairnessDoesNotMoveProtectedOrAbsent(t *testing.T) {
	day := time.Date(2026, 12, 7, 0, 0, 0, 0, time.Local)
	plans := []patientPlan{
		{PatientNumber: 1, Severity: "medium", StayDays: 2, ProcedureIDs: []string{"p"}, ProcedureCounts: map[string]int{"p": 1}},
		{PatientNumber: 2, Severity: "medium", StayDays: 2, ProcedureIDs: []string{"p"}, ProcedureCounts: map[string]int{"p": 1}},
	}
	catalog := map[string]procedure{"p": {ID: "p", Name: "Therapy", Room: "A", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7}}
	cfg := settings{TimeStepMinutes: 10, WorkWeek: defaultWorkWeek()}
	n := 1
	protected := []timeSlot{{patient: &n, procedureID: "p", room: "A", sourcePlanDate: "2026-12-07",
		start: day.Add(9 * time.Hour), end: day.Add(9*time.Hour + 30*time.Minute)}}
	before, err := validateOptimizedSchedule(day, plans, catalog, cfg, protected, nil,
		[]optimizedSlot{{PatientNumber: 1, ProcedureID: "p", StartAt: "2026-12-08T09:00", EndAt: "2026-12-08T09:30"}})
	if err != nil {
		t.Fatal(err)
	}
	// Patient 2 is unavailable on the only remaining date. The protected
	// first-day appointment cannot be used as a movable slot.
	absences := map[int]map[string]bool{2: {"2026-12-08": true}}
	after, changed := previewGreedyFinalFairness(context.Background(), day, plans, catalog, cfg, protected, absences, before, time.Second)
	if changed || !reflect.DeepEqual(before.Appointments, after.Appointments) {
		t.Fatal("absent patient received a slot or protected session was moved")
	}
	if err := validateGeneratedCourse(day, plans, catalog, cfg, protected, nil, after); err != nil {
		t.Fatal(err)
	}
}

func TestPreviewGreedyFinalFairnessHonorsMandatoryPreparation(t *testing.T) {
	day := time.Date(2026, 12, 7, 0, 0, 0, 0, time.Local)
	plans := []patientPlan{
		{PatientNumber: 1, Severity: "medium", StayDays: 1,
			ProcedureIDs: []string{"t"}, ProcedureCounts: map[string]int{"t": 1}},
		{PatientNumber: 2, Severity: "high", StayDays: 1,
			ProcedureIDs: []string{"t", "prep"}, ProcedureCounts: map[string]int{"t": 1, "prep": 1},
			ProcedurePrerequisites: map[string]string{"t": "prep"}},
	}
	catalog := map[string]procedure{
		"t":    {ID: "t", Name: "Therapy", Room: "A", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7},
		"prep": {ID: "prep", Name: "Relaxation", Room: "B", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7, IsRelaxing: true},
	}
	cfg := settings{TimeStepMinutes: 10, WorkWeek: defaultWorkWeek()}
	before, err := validateOptimizedSchedule(day, plans, catalog, cfg, nil, nil,
		[]optimizedSlot{{PatientNumber: 1, ProcedureID: "t", StartAt: "2026-12-07T09:00", EndAt: "2026-12-07T09:30"}})
	if err != nil {
		t.Fatal(err)
	}
	after, changed := previewGreedyFinalFairness(context.Background(), day, plans, catalog, cfg,
		nil, nil, before, time.Second)
	if changed || !reflect.DeepEqual(before.Appointments, after.Appointments) {
		t.Fatal("cannot give target treatment to high-severity patient without its required preparation")
	}
}
