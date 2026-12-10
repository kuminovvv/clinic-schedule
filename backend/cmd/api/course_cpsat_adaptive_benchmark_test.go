package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"
)

type cpRoomBound struct {
	Room           string `json:"room"`
	Demand         int    `json:"demand"`
	Status         string `json:"status"`
	Maximum        *int   `json:"maximum"`
	ProvenShortage *int   `json:"provenShortage"`
}

func cpBenchmarkRoomBounds(ctx context.Context, day time.Time, plans []patientPlan, procedures map[string]procedure, cfg settings, occupied []timeSlot, absences map[int]map[string]bool) ([]cpRoomBound, error) {
	input := optimizerPayload{StartDate: day.Format("2006-01-02"), CourseKey: day.Format("2006-01-02"), Plans: plans, Procedures: procedures, Settings: cfg, Absences: absences}
	for _, slot := range occupied {
		input.Occupied = append(input.Occupied, optimizerBusySlot{StartAt: slot.start.Format("2006-01-02T15:04"), EndAt: slot.end.Format("2006-01-02T15:04"), PatientNumber: slot.patient, ProcedureID: slot.procedureID, SourcePlanDate: slot.sourcePlanDate, Room: slot.room})
	}
	payload, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	python := os.Getenv("CLINIC_OPTIMIZER_PYTHON")
	if python == "" {
		python = "python3"
	}
	command := exec.CommandContext(ctx, python, "optimizer/cpsat_room_bound.py")
	command.Stdin = bytes.NewReader(payload)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	out, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("room bound failed: %w: %s", err, stderr.String())
	}
	var bounds []cpRoomBound
	if err = json.Unmarshal(out, &bounds); err != nil {
		return nil, err
	}
	return bounds, nil
}

// The proof is intentionally limited to the synthetic benchmark. An unknown
// room bound contributes zero shortage; never convert a timeout into a proof.
func cpBenchmarkUpperCount(total int, bounds []cpRoomBound) (int, error) {
	seen := map[string]bool{}
	demand, shortage := 0, 0
	for _, b := range bounds {
		key := roomKey(b.Room)
		if key == "" || seen[key] || b.Demand < 0 {
			return 0, fmt.Errorf("invalid room diagnostic")
		}
		seen[key] = true
		demand += b.Demand
		if b.Status != "OPTIMAL" {
			continue
		}
		if b.Maximum == nil || b.ProvenShortage == nil || *b.Maximum < 0 || *b.Maximum > b.Demand || *b.ProvenShortage != b.Demand-*b.Maximum {
			return 0, fmt.Errorf("invalid proven room bound")
		}
		shortage += *b.ProvenShortage
	}
	if demand > total || shortage > total {
		return 0, fmt.Errorf("room totals exceed demand")
	}
	return total - shortage, nil
}

type cpAdaptiveCandidate func(string, []appointment) (scheduleResponse, error)

// The caller provides independently validated candidates. Keep an incumbent
// even if a later search times out, is invalid, or is worse. A known shortage
// skips exact-demand search; it is not necessary to prove global feasibility
// to try the fast exact phase when there is no known shortage.
func chooseCPAdaptive(total, upper int, solve cpAdaptiveCandidate, logf func(string, ...any)) (scheduleResponse, error) {
	var best scheduleResponse
	haveBest := false
	var lastErr error
	try := func(phase string, hint []appointment) error {
		candidate, err := solve(phase, hint)
		if err != nil {
			lastErr = err
			logf("ADAPT phase=%s rejected=%v", phase, err)
			return nil
		}
		if candidate.ScheduledCount < 0 || candidate.ScheduledCount > total || candidate.ScheduledCount+candidate.UnscheduledCount != total {
			lastErr = fmt.Errorf("invalid candidate counts")
			logf("ADAPT phase=%s rejected=%v", phase, lastErr)
			return nil
		}
		if candidate.ScheduledCount > upper {
			return fmt.Errorf("validated candidate exceeds diagnostic bound: %d > %d", candidate.ScheduledCount, upper)
		}
		if !haveBest || candidate.ScheduledCount > best.ScheduledCount {
			best = candidate
			haveBest = true
		}
		logf("ADAPT phase=%s placed=%d/%d incumbent=%d upper=%d", phase, candidate.ScheduledCount, total, best.ScheduledCount, upper)
		return nil
	}
	if upper == total {
		if err := try("exact", nil); err != nil {
			return best, err
		}
		if haveBest && best.ScheduledCount == upper {
			return best, nil
		}
	} else {
		logf("ADAPT phase=exact skipped=proven_shortage")
	}
	if err := try("go", nil); err != nil {
		return best, err
	}
	if haveBest && best.ScheduledCount == upper {
		return best, nil
	}
	var hint []appointment
	if haveBest {
		hint = best.Appointments
	}
	if err := try("improve", hint); err != nil {
		return best, err
	}
	if !haveBest {
		return best, fmt.Errorf("no validated candidate: %v", lastErr)
	}
	return best, nil
}

func cpAdaptiveBenchmark(t *testing.T, day time.Time, plans []patientPlan, procedures map[string]procedure, cfg settings, occupied []timeSlot, absences map[int]map[string]bool) (scheduleResponse, error) {
	t.Helper()
	t.Setenv("CLINIC_CP_SEARCH_NEIGHBORHOOD", "")
	t.Setenv("CLINIC_CP_SEARCH_DATE_TIME", "0")
	mode := os.Getenv("CLINIC_CP_SEARCH_MODE")
	exactBudget := 2 * time.Second
	if mode == "extended-quality" {
		exactBudget = 30 * time.Second
		// Benchmark-only override for exercising the timeout fallback.
		if raw := os.Getenv("CLINIC_CP_SEARCH_EXACT_SECONDS"); raw != "" {
			seconds, err := strconv.Atoi(raw)
			if err != nil || seconds < 1 || seconds > 30 {
				return scheduleResponse{}, fmt.Errorf("invalid extended exact budget")
			}
			exactBudget = time.Duration(seconds) * time.Second
		}
	}
	total := mandatoryDemand(plans, procedures)
	started := time.Now()
	bounds, err := cpBenchmarkRoomBounds(context.Background(), day, plans, procedures, cfg, occupied, absences)
	upper := total
	if err != nil {
		t.Logf("ADAPT diagnostic unavailable; no shortage proof: %v", err)
	} else {
		upper, err = cpBenchmarkUpperCount(total, bounds)
		if err != nil {
			return scheduleResponse{}, err
		}
		for _, b := range bounds {
			if b.Status == "OPTIMAL" && b.ProvenShortage != nil && *b.ProvenShortage > 0 {
				fmt.Printf("ADAPT shortage room=%q demand=%d upper=%d missing=%d\n", b.Room, b.Demand, *b.Maximum, *b.ProvenShortage)
			}
		}
	}
	fmt.Printf("ADAPT bound=%d/%d diagnostic=%s\n", upper, total, time.Since(started))
	solve := func(phase string, hint []appointment) (scheduleResponse, error) {
		began := time.Now()
		defer func() { fmt.Printf("ADAPT elapsed phase=%s time=%s\n", phase, time.Since(began)) }()
		if phase == "go" {
			result, err := createCourseScheduleFast(day, plans, procedures, cfg, occupied, absences)
			if err != nil {
				return result, err
			}
			result, err = finishMandatoryCourseSearch(context.Background(), day, plans, procedures, cfg, occupied, absences, result)
			if err != nil {
				return result, err
			}
			return result, validateGeneratedCourse(day, plans, procedures, cfg, occupied, absences, result)
		}
		var info optimizerResult
		budget := 5 * time.Second
		t.Setenv("CLINIC_CP_SEARCH_FULL_ONLY", "0")
		t.Setenv("CLINIC_CP_SEARCH_MAX_ONLY", "1")
		t.Setenv("CLINIC_CP_SEARCH_ROOM_BOUNDS", "1")
		if phase == "exact" {
			budget = exactBudget
			t.Setenv("CLINIC_CP_SEARCH_FULL_ONLY", "1")
			t.Setenv("CLINIC_CP_SEARCH_MAX_ONLY", "0")
			t.Setenv("CLINIC_CP_SEARCH_ROOM_BOUNDS", "0")
		}
		t.Setenv("CLINIC_CP_SECONDS", fmt.Sprintf("%.0f", budget.Seconds()))
		result, err := createCourseScheduleCPTrial(context.Background(), day, plans, procedures, cfg, occupied, absences, hint, budget+5*time.Second, &info)
		if info.OptimizerStatus != "" {
			fmt.Printf("ADAPT solver phase=%s status=%s bound=%.0f hint=%d model=%.3fs solve=%.3fs\n", phase, info.OptimizerStatus, info.BestObjectiveBound, info.HintPlaced, info.ModelSeconds, info.SolveSeconds)
		}
		return result, err
	}
	result, err := chooseCPAdaptive(total, upper, solve, func(s string, a ...any) { fmt.Printf(s+"\n", a...) })
	if err == nil && (mode == "neighborhood" || mode == "quality" || mode == "extended-quality") && result.ScheduledCount < upper {
		result, err = cpNeighborhoodBenchmark(t, day, plans, procedures, cfg, occupied, absences, result, upper)
	}
	if err == nil {
		fmt.Printf("ADAPT FINAL placed=%d upper=%d proven_optimal=%t proven_shortage=%d unresolved=%d\n", result.ScheduledCount, upper, result.ScheduledCount == upper, total-upper, upper-result.ScheduledCount)
	}
	if err == nil && (mode == "quality" || mode == "extended-quality") {
		result = cpComfortBenchmark(t, day, plans, procedures, cfg, occupied, absences, result)
	}
	return result, err
}

// Extended opt-in mode only. Each phase starts from the latest validated
// incumbent; a restricted search's optimum is not a proof for the whole course.
func cpNeighborhoodBenchmark(t *testing.T, day time.Time, plans []patientPlan, procedures map[string]procedure, cfg settings, occupied []timeSlot, absences map[int]map[string]bool, best scheduleResponse, upper int) (scheduleResponse, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	started := time.Now()
	before := best.ScheduledCount
	defer func() { t.Setenv("CLINIC_CP_SEARCH_NEIGHBORHOOD", "") }()
	t.Setenv("CLINIC_CP_SEARCH_FULL_ONLY", "0")
	t.Setenv("CLINIC_CP_SEARCH_MAX_ONLY", "1")
	// The adaptive stage already computed an independent upper bound.
	// The neighborhood retains the entire original model, without recomputing
	// those room diagnostics in every subprocess.
	t.Setenv("CLINIC_CP_SEARCH_ROOM_BOUNDS", "0")
	for _, phase := range []struct {
		name    string
		seconds int
	}{{"room-fixed", 2}, {"room-times", 3}, {"patient-dates", 4}} {
		if best.ScheduledCount == upper || ctx.Err() != nil {
			break
		}
		t.Setenv("CLINIC_CP_SEARCH_NEIGHBORHOOD", phase.name)
		t.Setenv("CLINIC_CP_SECONDS", fmt.Sprint(phase.seconds))
		var info optimizerResult
		began := time.Now()
		candidate, err := createCourseScheduleCPTrial(ctx, day, plans, procedures, cfg, occupied, absences, best.Appointments, time.Duration(phase.seconds+3)*time.Second, &info)
		if err != nil {
			fmt.Printf("LOCAL phase=%s rejected=%v elapsed=%s kept=%d\n", phase.name, err, time.Since(began), best.ScheduledCount)
			continue
		}
		if candidate.ScheduledCount > upper {
			return best, fmt.Errorf("neighborhood contradicts independent bound")
		}
		old := best.ScheduledCount
		if candidate.ScheduledCount > best.ScheduledCount {
			best = candidate
		}
		fmt.Printf("LOCAL phase=%s candidate=%d incumbent=%d delta=%d status=%s frozen_dates=%d frozen_starts=%d elapsed=%s\n", phase.name, candidate.ScheduledCount, best.ScheduledCount, best.ScheduledCount-old, info.OptimizerStatus, info.FrozenDates, info.FrozenStarts, time.Since(began))
	}
	fmt.Printf("LOCAL FINAL before=%d after=%d gain=%d upper=%d elapsed=%s\n", before, best.ScheduledCount, best.ScheduledCount-before, upper, time.Since(started))
	return best, nil
}

func TestCPAdaptiveSelection(t *testing.T) {
	for _, tc := range []struct {
		name    string
		upper   int
		counts  map[string]int
		phases  string
		want    int
		wantErr bool
	}{
		{"exact", 10, map[string]int{"exact": 10}, "exact", 10, false},
		{"known shortage", 8, map[string]int{"go": 8}, "go", 8, false},
		{"improvement", 9, map[string]int{"go": 7, "improve": 9}, "go,improve", 9, false},
		{"worse", 10, map[string]int{"go": 8, "improve": 6}, "exact,go,improve", 8, false},
		{"failed improvement", 10, map[string]int{"go": 8}, "exact,go,improve", 8, false},
		{"go failure", 10, map[string]int{"improve": 9}, "exact,go,improve", 9, false},
		{"no candidate", 10, map[string]int{}, "exact,go,improve", 0, true},
		{"contradictory proof", 8, map[string]int{"go": 9}, "go", 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			phases := ""
			result, err := chooseCPAdaptive(10, tc.upper, func(phase string, hint []appointment) (scheduleResponse, error) {
				if phases != "" {
					phases += ","
				}
				phases += phase
				n, ok := tc.counts[phase]
				if !ok {
					return scheduleResponse{}, fmt.Errorf("mock timeout")
				}
				return scheduleResponse{ScheduledCount: n, UnscheduledCount: 10 - n}, nil
			}, t.Logf)
			if (err != nil) != tc.wantErr || result.ScheduledCount != tc.want || phases != tc.phases {
				t.Fatalf("result=%d phases=%s err=%v", result.ScheduledCount, phases, err)
			}
		})
	}
	max, shortage := 8, 2
	bounds := []cpRoomBound{{Room: "A", Demand: 10, Status: "OPTIMAL", Maximum: &max, ProvenShortage: &shortage}, {Room: "B", Demand: 5, Status: "UNKNOWN"}}
	if upper, err := cpBenchmarkUpperCount(15, bounds); err != nil || upper != 13 {
		t.Fatalf("upper=%d err=%v", upper, err)
	}
	bounds = append(bounds, bounds[0])
	if _, err := cpBenchmarkUpperCount(25, bounds); err == nil {
		t.Fatal("duplicate room accepted")
	}
}
