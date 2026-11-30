package main

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// December 2026 course transcribed from the six patient screenshots and
// catalog screenshot. The work week and ten-minute step are assumptions from
// the recovered workbook; external and protected occupancy are unknown.
func decemberCourseFixture() ([]patientPlan, map[string]procedure) {
	type catalogRow struct {
		id, name                         string
		minutes, interval, weekly, count int
		relaxing                         bool
	}
	rows := []catalogRow{
		{"aroma", "Ароматерапия", 30, 1, 2, 6, false},
		{"afk", "АФК", 60, 1, 5, 15, false},
		{"massage", "Массаж", 40, 1, 5, 15, false},
		{"pool", "Бассейн", 60, 1, 3, 10, true},
		{"bath", "Ванна", 90, 2, 3, 10, true},
		{"montessori", "Монтессори", 40, 1, 3, 10, false},
		{"defectologist", "Дефектолог", 40, 1, 2, 8, false},
		{"paraffin", "Парафин", 30, 1, 5, 15, false},
		{"electro", "Электрофорез", 30, 1, 5, 15, false},
		{"bak", "БАК", 30, 1, 5, 10, false},
		{"magnet", "Магнитотерапия", 30, 1, 5, 10, false},
		{"halo", "Галакамера", 30, 1, 5, 15, false},
	}
	procedures := make(map[string]procedure, len(rows))
	for i, r := range rows {
		procedures[r.id] = procedure{ID: r.id, Position: i, Name: r.name, DurationMinutes: r.minutes, MinIntervalDays: r.interval, DefaultWeeklyCount: r.weekly, DefaultSessionCount: r.count, IsRelaxing: r.relaxing, Room: "Тест: " + r.name}
	}
	plans := make([]patientPlan, 6)
	for i := range plans {
		n := i + 1
		severity := "medium"
		if n <= 2 {
			severity = "high"
		}
		plan := patientPlan{PatientNumber: n, Severity: severity, StayDays: 31, ArrivalDate: "2026-12-01", DepartureDate: "2026-12-31", CourseKey: "2026-12-01", ProcedureCounts: map[string]int{}}
		for _, r := range rows {
			if r.id == "aroma" || r.id == "halo" || (r.id == "electro" && n == 2) || (r.id == "magnet" && n != 1 && n != 6) {
				continue
			}
			plan.ProcedureIDs = append(plan.ProcedureIDs, r.id)
			plan.ProcedureCounts[r.id] = r.count
		}
		plans[i] = plan
	}
	return plans, procedures
}

func TestDecemberCourse653Diagnostic(t *testing.T) {
	plans, procedures := decemberCourseFixture()
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)
	config := settings{TimeStepMinutes: 10, WorkWeek: defaultWorkWeek()}
	want := []int{118, 93, 108, 108, 108, 118}
	for i, plan := range plans {
		total := 0
		for _, count := range plan.ProcedureCounts {
			total += count
		}
		if total != want[i] {
			t.Fatalf("patient %d: %d, expected %d", plan.PatientNumber, total, want[i])
		}
	}
	begin := time.Now()
	result, err := createCourseScheduleFast(start, plans, procedures, config, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.ScheduledCount+result.UnscheduledCount != 653 {
		t.Fatalf("incorrect total: %d + %d", result.ScheduledCount, result.UnscheduledCount)
	}
	assertFastScheduleValid(t, result, start, plans, procedures)
	counts := map[int]map[string]int{}
	for _, a := range result.Appointments {
		if a.PatientNumber == nil {
			t.Fatal("appointment without patient")
		}
		if counts[*a.PatientNumber] == nil {
			counts[*a.PatientNumber] = map[string]int{}
		}
		counts[*a.PatientNumber][a.ProcedureID]++
	}
	t.Logf("Fast Go: %d/653 placed, %d missing, elapsed %s", result.ScheduledCount, result.UnscheduledCount, time.Since(begin))
	for _, p := range plans {
		missing := 0
		for _, id := range p.ProcedureIDs {
			if n := p.ProcedureCounts[id] - counts[p.PatientNumber][id]; n > 0 {
				missing += n
				t.Logf("patient %d: missing %d %s", p.PatientNumber, n, procedures[id].Name)
			}
		}
		t.Log(fmt.Sprintf("patient %d: %d/%d", p.PatientNumber, want[p.PatientNumber-1]-missing, want[p.PatientNumber-1]))
	}
	result, err = finishMandatoryCourseSearch(context.Background(), start, plans, procedures, config, nil, nil, result)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("Global: %d/653, elapsed %s", result.ScheduledCount, time.Since(begin))
	if result.ScheduledCount != 653 || result.UnscheduledCount != 0 || result.SearchStatus != "complete" {
		t.Fatalf("expected 653 mandatory sessions, got %d", result.ScheduledCount)
	}
	if proof := courseCapacityProof(start, plans, procedures, config, nil); proof != "" {
		t.Fatal(proof)
	}
	if err := validateGeneratedCourse(start, plans, procedures, config, nil, nil, result); err != nil {
		t.Fatal(err)
	}
}
