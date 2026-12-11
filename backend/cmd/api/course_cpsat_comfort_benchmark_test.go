package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func cpComfortBenchmark(t *testing.T, day time.Time, plans []patientPlan, procedures map[string]procedure, cfg settings, occupied []timeSlot, absences map[int]map[string]bool, best scheduleResponse) scheduleResponse {
	t.Helper()
	// The current objective includes only generated appointments. Do not
	// claim a patient comfort improvement if same-course fixed sessions
	// could alter the actual daily span.
	course := day.Format("2006-01-02")
	if len(plans) > 0 && plans[0].CourseKey != "" {
		course = plans[0].CourseKey
	}
	for _, s := range occupied {
		if s.patient != nil && (s.sourcePlanDate == "" || s.sourcePlanDate == course) {
			fmt.Println("COMFORT skipped=potential_fixed_patient_appointments")
			return best
		}
	}
	if len(best.Appointments) == 0 {
		return best
	}
	t.Setenv("CLINIC_CP_SEARCH_NEIGHBORHOOD", "quality-times")
	defer t.Setenv("CLINIC_CP_SEARCH_NEIGHBORHOOD", "")
	t.Setenv("CLINIC_CP_SEARCH_FULL_ONLY", "0")
	t.Setenv("CLINIC_CP_SEARCH_MAX_ONLY", "1")
	t.Setenv("CLINIC_CP_SEARCH_ROOM_BOUNDS", "0")
	t.Setenv("CLINIC_CP_SECONDS", "5")
	var info optimizerResult
	started := time.Now()
	candidate, err := createCourseScheduleCPTrial(context.Background(), day, plans, procedures, cfg, occupied, absences, best.Appointments, 10*time.Second, &info)
	if err != nil {
		fmt.Printf("COMFORT rejected=%v elapsed=%s kept=%d\n", err, time.Since(started), best.ScheduledCount)
		return best
	}
	oldGap, newGap, err := cpComfortCompare(best.Appointments, candidate.Appointments)
	if err != nil || candidate.ScheduledCount != best.ScheduledCount || candidate.UnscheduledCount != best.UnscheduledCount {
		fmt.Printf("COMFORT rejected=assignment_or_quality_check elapsed=%s kept=%d\n", time.Since(started), best.ScheduledCount)
		return best
	}
	accepted := newGap < oldGap
	fmt.Printf("COMFORT before_gap=%d after_gap=%d reduction=%d placed=%d accepted=%t status=%s frozen_dates=%d elapsed=%s\n", oldGap, newGap, oldGap-newGap, best.ScheduledCount, accepted, info.OptimizerStatus, info.FrozenDates, time.Since(started))
	if accepted {
		return candidate
	}
	return best
}

func TestCPComfortCompare(t *testing.T) {
	n := 1
	before := []appointment{
		{PatientNumber: &n, ProcedureID: "a", StartAt: "2026-12-01T09:00", EndAt: "2026-12-01T09:30"},
		{PatientNumber: &n, ProcedureID: "b", StartAt: "2026-12-01T10:00", EndAt: "2026-12-01T10:30"},
	}
	after := append([]appointment(nil), before...)
	after[1].StartAt = "2026-12-01T09:30"
	after[1].EndAt = "2026-12-01T10:00"
	if a, b, err := cpComfortCompare(before, after); err != nil || a != 30 || b != 0 {
		t.Fatalf("a=%d b=%d err=%v", a, b, err)
	}
	if _, _, err := cpComfortCompare(after, before); err == nil {
		t.Fatal("worse gap accepted")
	}
	if _, _, err := cpComfortCompare(before, after[:1]); err == nil {
		t.Fatal("missing appointment accepted")
	}
	after[1].StartAt = "2026-12-02T09:30"
	after[1].EndAt = "2026-12-02T10:00"
	if _, _, err := cpComfortCompare(before, after); err == nil {
		t.Fatal("changed date accepted")
	}
}

// Replay comfort against identical, independently validated synthetic
// incumbents, excluding variation in the preceding cardinality search.
func TestCP30SavedComfortReplay(t *testing.T) {
	run := os.Getenv("CLINIC_CP_30_COMFORT_REPLAY_RUN")
	if run == "" {
		t.Skip("opt-in saved synthetic comfort replay")
	}
	if filepath.Base(run) != run || run == "." || run == ".." {
		t.Fatal("invalid synthetic run")
	}
	dir := filepath.Join(filepath.Dir(referenceDirectory()), "benchmark30_results", run)
	for _, index := range []int{29, 30} {
		in, meta, err := cp30Case(index)
		if err != nil {
			t.Fatal(err)
		}
		before, err := cp30ReadCertificate(filepath.Join(dir, meta.Case+".certificate.json"), in, meta.Case, meta.Demand)
		if err != nil {
			t.Fatal(err)
		}
		oldN, oldD := previewWorstRatio(in.plans, in.procedures, before)
		started := time.Now()
		after, improved := previewGreedyComfort(context.Background(), in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences, before)
		elapsed := time.Since(started)
		oldGap, newGap, err := cpComfortCompare(before.Appointments, after.Appointments)
		if err != nil || newGap > oldGap ||
			(improved != (newGap < oldGap)) || before.ScheduledCount != after.ScheduledCount ||
			before.UnscheduledCount != after.UnscheduledCount {
			t.Fatalf("%s comfort changed assignments or failed gap check: old=%d new=%d improved=%t err=%v", meta.Case, oldGap, newGap, improved, err)
		}
		newN, newD := previewWorstRatio(in.plans, in.procedures, after)
		if newN*oldD < oldN*newD {
			t.Fatalf("%s worst patient regressed", meta.Case)
		}
		if err := referenceValidate(in, after); err != nil {
			t.Fatalf("%s independent audit: %v", meta.Case, err)
		}
		fmt.Printf("COMFORT_REPLAY run=%s case=%s placed=%d beforeGap=%d afterGap=%d reduction=%d improved=%t elapsed=%s\n",
			run, meta.Case, after.ScheduledCount, oldGap, newGap, oldGap-newGap, improved, elapsed)
	}
}
