package main

import (
	"context"
	"math/rand"
	"reflect"
	"testing"
	"time"
)

// Snapshot of the mandatory assignments from the local 30 November course.
// The live catalog permits daily baths (no full rest day) in this snapshot.
func linkedCourseFixture() ([]patientPlan, map[string]procedure) {
	_, procedures := decemberCourseFixture()
	bath := procedures["bath"]
	bath.MinIntervalDays = 1
	procedures["bath"] = bath
	plans := make([]patientPlan, 6)
	for i := range plans {
		n := i + 1
		severity := "medium"
		if n%2 == 0 {
			severity = "high"
		}
		p := patientPlan{PatientNumber: n, Severity: severity, StayDays: 31, ArrivalDate: "2026-12-01", DepartureDate: "2026-12-31", CourseKey: "2026-11-30", ProcedureCounts: map[string]int{}, ProcedurePrerequisites: map[string]string{}}
		for _, id := range []string{"afk", "massage", "pool", "bath", "montessori", "defectologist", "paraffin", "electro", "bak", "magnet"} {
			if id == "paraffin" && n == 4 || id == "electro" && n%2 == 0 || id == "magnet" && n != 3 && n != 5 {
				continue
			}
			p.ProcedureIDs = append(p.ProcedureIDs, id)
			p.ProcedureCounts[id] = procedures[id].DefaultSessionCount
		}
		if n == 6 {
			p.ProcedureCounts["bath"] = 15
			p.ProcedureCounts["pool"] = 15
			p.ProcedurePrerequisites["afk"] = "pool"
			p.ProcedurePrerequisites["massage"] = "bath"
		}
		plans[i] = p
	}
	return plans, procedures
}

func TestGlobalPairsSharePrerequisiteWithoutReusingSession(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)
	config := settings{TimeStepMinutes: 10, WorkWeek: defaultWorkWeek()}
	prep := procedure{ID: "prep", Name: "Preparation", IsRelaxing: true, DurationMinutes: 30, MinIntervalDays: 2, DefaultWeeklyCount: 2, Room: "prep"}
	a := procedure{ID: "a", Name: "A", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 5, Room: "a"}
	b := procedure{ID: "b", Name: "B", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 5, Room: "b"}
	procedures := map[string]procedure{"prep": prep, "a": a, "b": b}
	plans := []patientPlan{{PatientNumber: 1, Severity: "high", StayDays: 14, ProcedureIDs: []string{"prep", "a", "b"}, ProcedureCounts: map[string]int{"prep": 4, "a": 2, "b": 2}, ProcedurePrerequisites: map[string]string{"a": "prep", "b": "prep"}}}
	absences := map[int]map[string]bool{1: {"2026-12-02": true}}
	occupied := []timeSlot{{start: time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local), end: time.Date(2026, 12, 1, 16, 0, 0, 0, time.Local), room: "PREP", patient: new(int)}}
	initial := scheduleResponse{UnscheduledCount: 8}
	result, err := finishMandatoryCourseSearch(context.Background(), start, plans, procedures, config, occupied, absences, initial)
	if err != nil || result.ScheduledCount != 8 || result.SearchStatus != "complete" {
		t.Fatalf("shared prerequisite schedule: %+v, %v", result, err)
	}
	if err := validateGeneratedCourse(start, plans, procedures, config, occupied, absences, result); err != nil {
		t.Fatal(err)
	}
}

func TestGlobalPairRepackingDoesNotChangeOtherOccupancy(t *testing.T) {
	day := globalDay{start: 540, end: 780, patients: map[int][]minuteRange{}, rooms: map[string][]minuteRange{}, generated: map[int][]globalPlacement{}}
	a := procedure{ID: "a", DurationMinutes: 30, IsRelaxing: true, Room: "a"}
	b := procedure{ID: "b", DurationMinutes: 30, Room: "b"}
	c := procedure{ID: "c", DurationMinutes: 30, IsRelaxing: true, Room: "c"}
	d := procedure{ID: "d", DurationMinutes: 30, Room: "d"}
	old := []globalPlacement{{proc: a, slot: minuteRange{start: 540, end: 570, relaxing: true}}, {proc: b, slot: minuteRange{start: 570, end: 600}}}
	globalReplacePatientDay(&day, 1, old)
	external := minuteRange{start: 570, end: 600}
	day.rooms[roomKey("c")] = []minuteRange{external}
	packed, ok := globalPackPair(&day, 1, c, d, 10, 0)
	if !ok || len(packed) != 4 {
		t.Fatalf("expected four repacked sessions, got %v", packed)
	}
	if !reflect.DeepEqual(day.generated[1], old) || !reflect.DeepEqual(day.rooms[roomKey("c")], []minuteRange{external}) {
		t.Fatal("trial changed original occupancy")
	}
	// Both relaxing sessions must now finish before either target begins.
	globalReplacePatientDay(&day, 1, packed)
	lastRelaxingEnd := 0
	for _, r := range day.generated[1] {
		if r.proc.IsRelaxing {
			lastRelaxingEnd = max(lastRelaxingEnd, r.slot.end)
		}
	}
	for _, r := range day.generated[1] {
		if !r.proc.IsRelaxing && r.slot.start < lastRelaxingEnd {
			t.Fatalf("target not moved after relaxation: %+v", r)
		}
	}
	day.blocks = []minuteRange{{start: 540, end: 780}}
	before := append([]globalPlacement(nil), day.generated[1]...)
	if _, ok := globalPackPair(&day, 1, c, d, 10, 0); ok {
		t.Fatal("impossible pair accepted")
	}
	if !reflect.DeepEqual(day.generated[1], before) {
		t.Fatal("failed trial changed occupancy")
	}
}

func TestGlobalPairedAttemptRebuildsWholeGroup(t *testing.T) {
	plans, procedures := linkedCourseFixture()
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)
	config := settings{TimeStepMinutes: 10, WorkWeek: defaultWorkWeek()}
	result, err := globalCourseAttempt(context.Background(), start, plans, procedures, config, nil, nil, rand.New(rand.NewSource(20261129)), 0)
	if err != nil {
		t.Fatal(err)
	}
	if result.ScheduledCount != 618 {
		t.Fatalf("direct global attempt scheduled %d/618", result.ScheduledCount)
	}
	if err := validateGeneratedCourse(start, plans, procedures, config, nil, nil, result); err != nil {
		t.Fatal(err)
	}
}

func TestLinkedCourse618(t *testing.T) {
	plans, procedures := linkedCourseFixture()
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)
	config := settings{TimeStepMinutes: 10, WorkWeek: defaultWorkWeek()}
	if mandatoryDemand(plans, procedures) != 618 {
		t.Fatal("wrong fixture total")
	}
	if proof := courseCapacityProof(start, plans, procedures, config, nil); proof != "" {
		t.Fatal(proof)
	}
	initial, err := createCourseScheduleFast(start, plans, procedures, config, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	result, err := finishMandatoryCourseSearch(context.Background(), start, plans, procedures, config, nil, nil, initial)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("initial %d/618; global %d/618 (%s) in %s", initial.ScheduledCount, result.ScheduledCount, result.SearchStatus, time.Since(began))
	if err := validateGeneratedCourse(start, plans, procedures, config, nil, nil, result); err != nil {
		t.Fatal(err)
	}
	if result.ScheduledCount != 618 || result.SearchStatus != "complete" {
		t.Fatalf("incomplete linked course: %d/618", result.ScheduledCount)
	}
}
