package main

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Opt-in only: no database, no network requests and no writes to the calendar.
func TestCPCompactBenchmark(t *testing.T) {
	if os.Getenv("CLINIC_CP_SEARCH_CASE") == "" {
		t.Skip("explicit benchmark case required")
	}
	var plans []patientPlan
	var procedures map[string]procedure
	var occupied []timeSlot
	var absences map[int]map[string]bool
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)
	name := os.Getenv("CLINIC_CP_SEARCH_CASE")
	cfg := settings{TimeStepMinutes: 10, WorkWeek: defaultWorkWeek()}
	switch name {
	case "112":
		plans, procedures = makeFastPlans(4, 7, 14)
	case "336":
		plans, procedures = makeFastPlans(12, 7, 14)
	case "618":
		plans, procedures = linkedCourseFixture()
	case "five-patients":
		plans, procedures = decemberCourseFixture()
		plans = plans[:5]
	case "staggered":
		plans, procedures = linkedCourseFixture()
		for i := range plans {
			offset := (i % 3) * 3
			plans[i].StartOffset = offset
			plans[i].ArrivalDate = start.AddDate(0, 0, offset).Format("2006-01-02")
			plans[i].DepartureDate = start.AddDate(0, 0, offset+30).Format("2006-01-02")
		}
	case "absences-busy":
		plans, procedures = decemberCourseFixture()
		absences = map[int]map[string]bool{
			1: {"2026-12-03": true, "2026-12-04": true},
			2: {"2026-12-09": true},
			3: {"2026-12-14": true, "2026-12-15": true},
			4: {"2026-12-21": true},
			5: {"2026-12-23": true},
			6: {"2026-12-28": true, "2026-12-29": true},
		}
		other := 999
		for _, d := range []int{1, 8, 15, 22} {
			day := start.AddDate(0, 0, d)
			occupied = append(occupied, timeSlot{start: day.Add(9 * time.Hour), end: day.Add(12 * time.Hour), patient: &other, room: procedures["bath"].Room, sourcePlanDate: "2026-11-01"})
		}
	case "seven-patients":
		plans, procedures = decemberCourseFixture()
		extra, _ := decemberCourseFixture()
		extra[0].PatientNumber = 7
		plans = append(plans, extra[0])
	case "alternative-preps":
		plans, procedures = linkedCourseFixture()
		// One flexible target and one target requiring the bath specifically.
		delete(plans[5].ProcedurePrerequisites, "afk")
		plans[5].ProcedurePrerequisiteAlternatives = map[string][]string{"afk": {"pool", "bath"}}
		absences = map[int]map[string]bool{6: {"2026-12-02": true, "2026-12-16": true}}
	case "653", "653-blocked":
		plans, procedures = decemberCourseFixture()
		if name == "653-blocked" {
			// Four weekdays of immutable external bath-room occupancy.
			// The fixture needs 60 baths; at most 57 fit in 19 open days.
			other := 999
			for d := 0; d < 4; d++ {
				day := start.AddDate(0, 0, d)
				occupied = append(occupied, timeSlot{start: day.Add(9 * time.Hour), end: day.Add(16 * time.Hour), patient: &other, room: procedures["bath"].Room, sourcePlanDate: "2026-11-01"})
			}
		}
	default:
		var ok bool
		plans, procedures, occupied, absences, ok = largeCPBenchmarkFixture(name, start)
		if !ok {
			t.Fatal("unknown benchmark case")
		}
	}
	total := mandatoryDemand(plans, procedures)
	began := time.Now()
	var result scheduleResponse
	var err error
	mode := os.Getenv("CLINIC_CP_SEARCH_MODE")
	if mode == "room-bound" {
		bounds, err := cpBenchmarkRoomBounds(context.Background(), start, plans, procedures, cfg, occupied, absences)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Printf("ROOM BOUNDS %s: %+v\n", name, bounds)
		return
	}
	var info optimizerResult
	if mode == "adaptive" || mode == "neighborhood" || mode == "quality" || mode == "extended-quality" {
		result, err = cpAdaptiveBenchmark(t, start, plans, procedures, cfg, occupied, absences)
	} else if mode == "go" || mode == "hybrid" {
		result, err = createCourseScheduleFast(start, plans, procedures, cfg, occupied, absences)
		if err == nil {
			result, err = finishMandatoryCourseSearch(context.Background(), start, plans, procedures, cfg, occupied, absences, result)
		}
		if err == nil && mode == "hybrid" {
			err = validateGeneratedCourse(start, plans, procedures, cfg, occupied, absences, result)
			if err == nil {
				fmt.Printf("GO INCUMBENT placed=%d/%d elapsed=%s\n", result.ScheduledCount, total, time.Since(began))
				if result.UnscheduledCount > 0 {
					cp, cpErr := createCourseScheduleCPTrial(context.Background(), start, plans, procedures, cfg, occupied, absences, result.Appointments, cpBenchmarkTimeout(t), &info)
					if cpErr != nil {
						t.Logf("CP-SAT rejected; retained validated Go incumbent: %v", cpErr)
					} else {
						fmt.Printf("CP CANDIDATE placed=%d/%d\n", cp.ScheduledCount, total)
						if cp.ScheduledCount > result.ScheduledCount {
							result = cp
						}
					}
				}
			}
		}
	} else if mode == "cp-sat" {
		result, err = createCourseScheduleCPTrial(context.Background(), start, plans, procedures, cfg, occupied, absences, nil, cpBenchmarkTimeout(t), &info)
	} else {
		t.Fatal("unknown benchmark mode")
	}
	elapsed := time.Since(began)
	if err != nil {
		t.Fatalf("BENCH %s case=%s time=%s error=%v", mode, name, elapsed, err)
	}
	if err := validateGeneratedCourse(start, plans, procedures, cfg, occupied, absences, result); err != nil {
		t.Fatal(err)
	}
	fmt.Printf("BENCH %s case=%s patients=%d placed=%d/%d missing=%d time=%s status=%s\n", mode, name, len(plans), result.ScheduledCount, total, result.UnscheduledCount, elapsed, result.SearchStatus)
	if info.OptimizerStatus != "" {
		fmt.Printf("SOLVER status=%s full_status=%s phase=%s bound=%.0f hint_placed=%d model=%.3fs solve=%.3fs\n", info.OptimizerStatus, info.FullStatus, info.SearchPhase, info.BestObjectiveBound, info.HintPlaced, info.ModelSeconds, info.SolveSeconds)
		fmt.Printf("ROOM UPPER count=%d proven_shortage=%d\n", info.RoomUpperCount, info.RoomProvenShortage)
	}
	got := map[int]map[string]int{}
	for _, a := range result.Appointments {
		if a.PatientNumber == nil {
			continue
		}
		n := *a.PatientNumber
		if got[n] == nil {
			got[n] = map[string]int{}
		}
		got[n][a.ProcedureID]++
	}
	missing := []string{}
	for _, p := range plans {
		for _, id := range p.ProcedureIDs {
			if n := p.ProcedureCounts[id] - got[p.PatientNumber][id]; n > 0 {
				missing = append(missing, fmt.Sprintf("p%d/%s=%d", p.PatientNumber, id, n))
			}
		}
	}
	sort.Strings(missing)
	fmt.Printf("MISSING %s\n", strings.Join(missing, ", "))
}

func cpBenchmarkTimeout(t *testing.T) time.Duration {
	t.Helper()
	raw := os.Getenv("CLINIC_CP_SECONDS")
	if raw == "" {
		raw = "10"
	}
	seconds, err := strconv.ParseFloat(raw, 64)
	if err != nil || !(seconds > 0 && seconds <= 60) {
		t.Fatal("invalid benchmark solver budget")
	}
	return time.Duration(seconds*float64(time.Second)) + 5*time.Second
}
