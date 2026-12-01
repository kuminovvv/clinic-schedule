package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDraftPlacementMedicalConstraints(t *testing.T) {
	day := time.Date(2099, 1, 5, 0, 0, 0, 0, time.Local)
	work := defaultWorkWeek()
	for i := range work {
		work[i].Open = true
	}
	config := settings{TimeStepMinutes: 10, WorkWeek: work}
	procedureMap := map[string]procedure{
		"p":     {ID: "p", Name: "Procedure", DurationMinutes: 20, PreparationMinutes: 10, MinIntervalDays: 2, DefaultWeeklyCount: 2, Room: "room-p"},
		"r":     {ID: "r", Name: "Relax", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7, IsRelaxing: true, Room: "room-r"},
		"b":     {ID: "b", Name: "Bath", DurationMinutes: 35, MinIntervalDays: 1, DefaultWeeklyCount: 7, IsRelaxing: true, Room: "room-b"},
		"q":     {ID: "q", Name: "Target", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7, Room: "room-q"},
		"extra": {ID: "extra", Name: "Extra", DurationMinutes: 30, MinIntervalDays: 1, IsOptional: true},
	}
	plan := testCoursePlan(14, 3, "medium", "p")
	plan.CourseKey = "2099-01-05"
	at := func(offset int, clock string) string {
		return day.AddDate(0, 0, offset).Format("2006-01-02") + "T" + clock
	}
	place := func(id string, offset int, clock string) draftPlacement {
		return draftPlacement{PatientNumber: 1, ProcedureID: id, StartAt: at(offset, clock)}
	}
	slotStart := day.Add(9 * time.Hour)
	patient := 1
	other := 9
	roomBusy := timeSlot{start: slotStart, end: slotStart.Add(time.Hour), patient: &other, room: "room-p", sourcePlanDate: "2099-01-04"}
	patientBusy := timeSlot{start: slotStart, end: slotStart.Add(time.Hour), patient: &patient, room: "another-room", sourcePlanDate: plan.CourseKey}
	block := timeSlot{start: slotStart, end: slotStart.Add(time.Hour)}
	tests := []struct {
		name, reason string
		placements   []draftPlacement
		occupied     []timeSlot
		absences     map[int]map[string]bool
	}{
		{name: "valid partial", placements: []draftPlacement{place("p", 0, "09:00")}},
		{name: "valid rolling boundary", placements: []draftPlacement{place("p", 0, "09:00"), place("p", 2, "09:00"), place("p", 7, "09:00")}},
		{name: "outside stay", reason: "outside patient treatment period", placements: []draftPlacement{place("p", 14, "09:00")}},
		{name: "absence", reason: "patient is absent", placements: []draftPlacement{place("p", 0, "09:00")}, absences: map[int]map[string]bool{1: {at(0, "09:00")[:10]: true}}},
		{name: "opening", reason: "outside organization hours", placements: []draftPlacement{place("p", 0, "08:50")}},
		{name: "preparation crosses closure", reason: "overlaps a closure", placements: []draftPlacement{place("p", 0, "12:40")}},
		{name: "off grid", reason: "calendar time step", placements: []draftPlacement{place("p", 0, "09:05")}},
		{name: "room across courses", reason: "room", placements: []draftPlacement{place("p", 0, "09:00")}, occupied: []timeSlot{roomBusy}},
		{name: "patient occupied", reason: "patient time is already occupied", placements: []draftPlacement{place("p", 0, "09:00")}, occupied: []timeSlot{patientBusy}},
		{name: "calendar blocked", reason: "calendar blocking event", placements: []draftPlacement{place("p", 0, "09:00")}, occupied: []timeSlot{block}},
		{name: "same day", reason: "full days between", placements: []draftPlacement{place("p", 0, "09:00"), place("p", 0, "11:00")}},
		{name: "minimum interval", reason: "full days between", placements: []draftPlacement{place("p", 0, "09:00"), place("p", 1, "09:00")}},
		{name: "rolling week across Sunday", reason: "seven days", placements: []draftPlacement{place("p", 2, "09:00"), place("p", 4, "09:00"), place("p", 7, "09:00")}},
		{name: "optional", reason: "invalid draft placement", placements: []draftPlacement{place("extra", 0, "09:00")}},
		{name: "not assigned", reason: "unassigned", placements: []draftPlacement{place("q", 0, "09:00")}},
		{name: "excess demand", reason: "placement count", placements: []draftPlacement{place("p", 0, "09:00"), place("p", 2, "09:00"), place("p", 7, "09:00"), place("p", 9, "09:00")}},
		{name: "wrong patient", reason: "unassigned", placements: []draftPlacement{{PatientNumber: 2, ProcedureID: "p", StartAt: at(0, "09:00")}}},
	}
	otherCourse := patientBusy
	otherCourse.sourcePlanDate = "2099-01-04"
	tests = append(tests, struct {
		name, reason string
		placements   []draftPlacement
		occupied     []timeSlot
		absences     map[int]map[string]bool
	}{name: "same number different course", placements: []draftPlacement{place("p", 0, "09:00")}, occupied: []timeSlot{otherCourse}})
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, err := validatedDraftSeed(context.Background(), day, []patientPlan{plan}, procedureMap, config, tc.occupied, tc.absences, tc.placements)
			if tc.reason != "" {
				if err == nil || !strings.Contains(err.Error(), tc.reason) {
					t.Fatalf("want %q, got %v", tc.reason, err)
				}
				return
			}
			if err != nil || result.ScheduledCount != len(tc.placements) || result.UnscheduledCount != 3-len(tc.placements) {
				t.Fatalf("valid placement rejected: %+v %v", result, err)
			}
			if result.Appointments[0].EndAt != result.Appointments[0].StartAt[:11]+"09:30" {
				t.Fatal("server did not include preparation")
			}
		})
	}
	high := testCoursePlan(3, 1, "high", "r", "b", "p", "q")
	high.ProcedurePrerequisiteAlternatives = map[string][]string{"p": {"r", "b"}, "q": {"r", "b"}}
	for _, tc := range []struct {
		name       string
		placements []draftPlacement
		valid      bool
	}{
		{"alternative bath and contiguous non-grid start", []draftPlacement{place("b", 0, "09:00"), place("q", 0, "09:35")}, true},
		{"target alone", []draftPlacement{place("q", 0, "09:00")}, false},
		{"one preparation cannot serve two targets", []draftPlacement{place("r", 0, "09:00"), place("q", 0, "09:30"), place("p", 0, "10:00")}, false},
		{"two distinct preparations", []draftPlacement{place("r", 0, "09:00"), place("b", 0, "09:30"), place("q", 0, "10:05"), place("p", 0, "10:35")}, true},
		{"preparation after target", []draftPlacement{place("r", 0, "09:00"), place("q", 0, "09:30"), place("b", 0, "10:00")}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := validatedDraftSeed(context.Background(), day, []patientPlan{high}, procedureMap, config, nil, nil, tc.placements)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v, error=%v", tc.valid, err)
			}
		})
	}
}

func TestDraftRequestAtPlacementLimit(t *testing.T) {
	placements := make([]draftPlacement, 3000)
	for i := range placements {
		placements[i] = draftPlacement{PatientNumber: i%100 + 1, ProcedureID: fmt.Sprintf("procedure-%036d", i), StartAt: "2099-01-05T09:00"}
	}
	body, err := json.Marshal(scheduleRequest{Date: "2099-01-05", Draft: &draftSeed{Basis: strings.Repeat("a", 64), Placements: placements}})
	if err != nil {
		t.Fatal(err)
	}
	var parsed scheduleRequest
	w := httptest.NewRecorder()
	if !decode(w, httptest.NewRequest(http.MethodPost, "/v1/schedules/generate", bytes.NewReader(body)), &parsed) || len(parsed.Draft.Placements) != 3000 {
		t.Fatalf("valid 3000 placement request rejected: %d bytes, %s", len(body), w.Body.String())
	}
}
