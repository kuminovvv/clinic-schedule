package main

import (
	"reflect"
	"testing"
	"time"
)

func TestMandatoryCoursePlanSeparatesOptional(t *testing.T) {
	input := []patientPlan{{PatientNumber: 1, Severity: "medium", StayDays: 10, ProcedureIDs: []string{"a", "b", "c"}, ProcedureCounts: map[string]int{"a": 5, "b": 2, "c": 1}}}
	catalog := map[string]procedure{"b": {IsOptional: true}}
	classified := catalogOptionalPlans(input, catalog)
	plans, optional, err := mandatoryCoursePlans(classified)
	if err != nil || optional != 2 {
		t.Fatalf("optional=%d err=%v", optional, err)
	}
	if !reflect.DeepEqual(plans[0].ProcedureIDs, []string{"a", "c"}) || !reflect.DeepEqual(plans[0].ProcedureCounts, map[string]int{"a": 5, "c": 1}) {
		t.Fatalf("required=%+v", plans[0])
	}
	if input[0].ProcedureCounts["a"] != 5 || len(input[0].ProcedureIDs) != 3 {
		t.Fatal("input mutated")
	}
	for _, counts := range []map[string]int{{"a": -1}, {"a": 6}, {"a": 2}, {"unknown": 1}} {
		input[0].OptionalProcedureCounts = counts
		if _, _, err := mandatoryCoursePlans(input); err == nil {
			t.Fatalf("accepted invalid counts %v", counts)
		}
	}
	input[0].OptionalProcedureCounts = map[string]int{"a": 5}
	input[0].ProcedurePrerequisites = map[string]string{"a": "b"}
	if _, _, err := mandatoryCoursePlans(input); err == nil {
		t.Fatal("accepted optional linked target")
	}
	input[0].OptionalProcedureCounts = map[string]int{"b": 2}
	if _, _, err := mandatoryCoursePlans(input); err == nil {
		t.Fatal("accepted optional prerequisite")
	}
}

func TestOptionalSessionsOnlyFillMandatoryGaps(t *testing.T) {
	const key = "2026-12-01"
	patient := 1
	makeAppointment := func(id, from, to string) appointment {
		return appointment{ID: id, ProcedureID: id, PatientNumber: &patient, StartAt: key + "T" + from, EndAt: key + "T" + to}
	}
	mandatory := []appointment{makeAppointment("a", "09:00", "09:30"), makeAppointment("b", "11:00", "11:30"), makeAppointment("c", "12:30", "13:00"), makeAppointment("d", "14:00", "14:30")}
	before := append([]appointment(nil), mandatory...)
	plans := []patientPlan{{PatientNumber: patient, Severity: "medium", CourseKey: key, ArrivalDate: key, DepartureDate: key, StayDays: 1, ProcedureIDs: []string{"e", "f"}, ProcedureCounts: map[string]int{"e": 2, "f": 1}, OptionalProcedureCounts: map[string]int{"e": 2, "f": 1}}}
	procedures := map[string]procedure{"e": {ID: "e", Name: "E", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7, Room: "room"}, "f": {ID: "f", Name: "F", DurationMinutes: 120, MinIntervalDays: 1, DefaultWeeklyCount: 7}}
	config := settings{TimeStepMinutes: 10, WorkWeek: defaultWorkWeek()}
	blockStart, _ := time.ParseInLocation("2006-01-02T15:04", key+"T09:30", time.Local)
	other := 2
	occupied := []timeSlot{{start: blockStart, end: blockStart.Add(30 * time.Minute), patient: &other, room: "ROOM"}}
	got, err := addOptionalCourseSessions(plans, procedures, config, occupied, mandatory, nil, nil, nil)
	if err != nil || len(got) != 1 {
		t.Fatalf("got %v, err=%v", got, err)
	}
	if !got[0].Optional || got[0].ProcedureID != "e" || got[0].StartAt != key+"T10:00" || got[0].EndAt != key+"T10:30" {
		t.Fatalf("wrong slot %+v", got[0])
	}
	if !reflect.DeepEqual(mandatory, before) {
		t.Fatal("mandatory graph changed")
	}
	for _, tc := range []struct {
		name      string
		mandatory []appointment
		absences  map[int]map[string]bool
	}{
		{"one anchor", mandatory[:1], nil}, {"absence", mandatory, map[int]map[string]bool{patient: {key: true}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			extra, err := addOptionalCourseSessions(plans, procedures, config, occupied, tc.mandatory, nil, nil, tc.absences)
			if err != nil || len(extra) != 0 {
				t.Fatalf("unexpected extras %v err %v", extra, err)
			}
		})
	}
	// A prior occurrence is included in the rolling weekly cap even when
	// the candidate has a suitable gap.
	procedures["e"] = procedure{ID: "e", Name: "E", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 1, Room: "room"}
	previous := blockStart.AddDate(0, 0, -1)
	occupied = append(occupied, timeSlot{start: previous, end: previous.Add(30 * time.Minute), patient: &patient, sourcePlanDate: key, procedureID: "e"})
	got, err = addOptionalCourseSessions(plans, procedures, config, occupied, mandatory, nil, nil, nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("frequency ignored: %v %v", got, err)
	}
}
