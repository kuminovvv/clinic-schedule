package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"testing"
	"time"
)

// This is an experimental coordinator for the synthetic mandatory matrix.
// No saved certificate is used unless the benchmark explicitly loads one.
type cp30UnifiedStats struct {
	FirstPassSeconds float64 `json:"firstPassSeconds"`
	FirstPassPlaced  int     `json:"firstPassPlaced"`
	CertifiedUpper   int     `json:"certifiedUpper"`
	ProofStatus      string  `json:"proofStatus"`
	BudgetSeconds    int     `json:"budgetSeconds"`
}

func cp30ProofUpper(b cpCombinedBoundResult, upper int) int {
	if b.Status == "OPTIMAL" && b.Maximum != nil && *b.Maximum == b.Upper {
		return min(upper, b.Upper)
	}
	if b.Status == "INFEASIBLE" && b.DecisionStatus == "INFEASIBLE" && b.TestedTarget != nil &&
		b.Maximum == nil && b.Incumbent == nil && b.Upper <= *b.TestedTarget-1 {
		return min(upper, b.Upper)
	}
	return upper
}

func TestCP30UnifiedProofSelection(t *testing.T) {
	v, target := 9, 10
	for _, tc := range []struct {
		name string
		b    cpCombinedBoundResult
		want int
	}{
		{"feasible", cpCombinedBoundResult{cpPatientBoundResult: cpPatientBoundResult{Status: "FEASIBLE", Upper: 9}}, 10},
		{"unknown", cpCombinedBoundResult{cpPatientBoundResult: cpPatientBoundResult{Status: "UNKNOWN", Upper: 9}}, 10},
		{"exact", cpCombinedBoundResult{cpPatientBoundResult: cpPatientBoundResult{Status: "OPTIMAL", Upper: 9, Maximum: &v}}, 9},
		{"decision", cpCombinedBoundResult{cpPatientBoundResult: cpPatientBoundResult{Status: "INFEASIBLE", Upper: 9}, DecisionStatus: "INFEASIBLE", TestedTarget: &target}, 9},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := cp30ProofUpper(tc.b, 10); got != tc.want {
				t.Fatalf("upper=%d want=%d", got, tc.want)
			}
		})
	}
}

func cp30Unified(t *testing.T, in referenceInput, caseName string, initial *scheduleResponse, budget int) (scheduleResponse, []cpRoomBound, int, cp30UnifiedStats, error) {
	t.Helper()
	started := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(budget)*time.Second)
	defer cancel()
	total := mandatoryDemand(in.plans, in.procedures)
	stats := cp30UnifiedStats{BudgetSeconds: budget, CertifiedUpper: total, ProofStatus: "NOT_RUN"}
	best := scheduleResponse{}
	have := false
	if initial != nil {
		if err := referenceValidate(in, *initial); err != nil {
			return best, nil, total, stats, err
		}
		best = *initial
		have = true
	}
	t.Setenv("CLINIC_CP_SEARCH_DATE_TIME", "0")
	t.Setenv("CLINIC_CP_SEARCH_NEIGHBORHOOD", "")
	t.Setenv("CLINIC_CP_SEARCH_CACHED_ROOM_CAPS", "")
	t.Setenv("CLINIC_CP_SEARCH_ROOM_BOUNDS", "0")
	t.Setenv("CLINIC_CP_SEARCH_DAILY_PATTERNS", "0")
	t.Setenv("CLINIC_CP_SEARCH_PACKING", "1")
	t.Setenv("CLINIC_CP_SEARCH_SEED", "1")
	t.Setenv("CLINIC_CP_COMBINED_BOUND_TARGET", "")
	t.Setenv("CLINIC_OPTIMIZER_SCRIPT", "optimizer/cpsat_compact.py")
	boundCtx, stop := context.WithTimeout(ctx, 6*time.Second)
	bounds, err := cpBenchmarkRoomBounds(boundCtx, in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences)
	stop()
	upper := total
	if err != nil {
		fmt.Printf("UNIFIED room bound unavailable=%v\n", err)
		bounds = nil
	} else if upper, err = cpBenchmarkUpperCount(total, bounds); err != nil {
		return best, bounds, total, stats, err
	}
	roomUpper := upper
	stats.CertifiedUpper = upper
	if have && best.ScheduledCount > upper {
		return best, bounds, roomUpper, stats, fmt.Errorf("initial certificate exceeds room bound")
	}
	caps := map[string]int{}
	for _, b := range bounds {
		if b.Status == "OPTIMAL" && b.Maximum != nil {
			caps[b.Room] = *b.Maximum
		}
	}
	capJSON, err := json.Marshal(caps)
	if err != nil {
		return best, bounds, roomUpper, stats, err
	}
	t.Setenv("CLINIC_CP_SEARCH_CACHED_ROOM_CAPS", string(capJSON))
	fmt.Printf("UNIFIED room_upper=%d/%d elapsed=%s\n", upper, total, time.Since(started))
	accept := func(phase string, candidate scheduleResponse, solveErr error) error {
		if solveErr == nil {
			solveErr = referenceValidate(in, candidate)
		}
		if solveErr != nil {
			fmt.Printf("UNIFIED phase=%s rejected=%v\n", phase, solveErr)
			return nil
		}
		if candidate.ScheduledCount > upper {
			return fmt.Errorf("validated candidate exceeds certified upper: %d > %d", candidate.ScheduledCount, upper)
		}
		old := best.ScheduledCount
		if !have || candidate.ScheduledCount > old {
			best = candidate
			have = true
		} else if candidate.ScheduledCount == old {
			a, e1 := cpSnapshotQuality(best.Appointments, in.cfg)
			b, e2 := cpSnapshotQuality(candidate.Appointments, in.cfg)
			if e1 == nil && e2 == nil && b.GapTotal < a.GapTotal {
				best = candidate
			}
		}
		fmt.Printf("UNIFIED phase=%s candidate=%d retained=%d upper=%d elapsed=%s\n", phase, candidate.ScheduledCount, best.ScheduledCount, upper, time.Since(started))
		return nil
	}
	compact := func(parent context.Context, phase string, seconds int, exact bool, hint []appointment) error {
		if parent.Err() != nil || (have && best.ScheduledCount == upper) {
			return nil
		}
		t.Setenv("CLINIC_CP_SEARCH_FULL_ONLY", "0")
		t.Setenv("CLINIC_CP_SEARCH_MAX_ONLY", "1")
		if exact {
			t.Setenv("CLINIC_CP_SEARCH_FULL_ONLY", "1")
			t.Setenv("CLINIC_CP_SEARCH_MAX_ONLY", "0")
		}
		t.Setenv("CLINIC_CP_SECONDS", strconv.Itoa(seconds))
		t.Setenv("CLINIC_CP_SEARCH_NEIGHBORHOOD", "")
		t.Setenv("CLINIC_CP_SEARCH_CACHED_ROOM_CAPS", string(capJSON))
		var info optimizerResult
		candidate, e := createCourseScheduleCPTrial(parent, in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences, hint, time.Duration(seconds+3)*time.Second, &info)
		fmt.Printf("UNIFIED solver=%s status=%s model=%.3fs solve=%.3fs\n", phase, info.OptimizerStatus, info.ModelSeconds, info.SolveSeconds)
		return accept(phase, candidate, e)
	}
	if initial == nil {
		// A short full-demand decision is useful on courses with no proven
		// room shortage. Always retain a concrete validated Go fallback.
		exactSeconds := 6
		if total > 1000 {
			exactSeconds = 10
		}
		if upper == total {
			if err = compact(ctx, "exact", exactSeconds, true, nil); err != nil {
				return best, bounds, roomUpper, stats, err
			}
		}
		if !have || best.ScheduledCount < upper {
			candidate, e := createCourseScheduleFastAttempt(ctx, in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences, nil)
			if err = accept("go-fast", candidate, e); err != nil {
				return best, bounds, roomUpper, stats, err
			}
			if have && best.ScheduledCount < upper && ctx.Err() == nil {
				fallback, done := context.WithTimeout(ctx, 3*time.Second)
				candidate, e = finishMandatoryCourseSearch(fallback, in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences, best)
				done()
				// A bounded Go improvement may return a valid incumbent
				// together with deadline exceeded. Audit it before keeping it.
				if e == context.DeadlineExceeded {
					e = nil
				}
				if err = accept("go-improve", candidate, e); err != nil {
					return best, bounds, roomUpper, stats, err
				}
			}
		}
		if !have || best.ScheduledCount < upper {
			if err = compact(ctx, "hinted", 4, false, best.Appointments); err != nil {
				return best, bounds, roomUpper, stats, err
			}
		}
	}
	if !have {
		return best, bounds, roomUpper, stats, fmt.Errorf("no validated first incumbent")
	}
	stats.FirstPassPlaced = best.ScheduledCount
	stats.FirstPassSeconds = time.Since(started).Seconds()
	fmt.Printf("UNIFIED first placed=%d elapsed=%.3fs\n", best.ScheduledCount, stats.FirstPassSeconds)
	remaining := func() time.Duration { return time.Duration(budget)*time.Second - time.Since(started) }
	// Proof is useful for small unresolved deficits or compact courses.
	// A failure or timeout leaves the independently proven room bound intact.
	if best.ScheduledCount < upper && remaining() > 12*time.Second && (total <= 900 || upper-best.ScheduledCount <= 3) {
		t.Setenv("CLINIC_CP_COMBINED_BOUND_SECONDS", "4")
		t.Setenv("CLINIC_CP_PATIENT_BOUND_SECONDS", "0.5")
		if upper-best.ScheduledCount <= 3 {
			t.Setenv("CLINIC_CP_COMBINED_BOUND_TARGET", strconv.Itoa(best.ScheduledCount+1))
		}
		proofCtx, done := context.WithTimeout(ctx, 10*time.Second)
		b, e := cp30CombinedBoundContext(proofCtx, in)
		done()
		t.Setenv("CLINIC_CP_COMBINED_BOUND_TARGET", "")
		if e == nil {
			stats.ProofStatus = b.Status
			hash, e := in.fingerprint()
			if e != nil {
				return best, bounds, roomUpper, stats, e
			}
			raw, e := json.Marshal(struct {
				Case string `json:"case"`
				Hash string `json:"inputSHA256"`
				cpCombinedBoundResult
			}{caseName, hash, b})
			if e != nil {
				return best, bounds, roomUpper, stats, e
			}
			fmt.Printf("COMBINED_BOUND_JSON %s\n", raw)
			upper = cp30ProofUpper(b, upper)
			if upper < best.ScheduledCount {
				return best, bounds, roomUpper, stats, fmt.Errorf("combined proof contradicts validated schedule")
			}
		} else {
			fmt.Printf("UNIFIED proof unavailable=%v\n", e)
		}
	}
	stats.CertifiedUpper = upper
	// Reserve three seconds for a final time-only comfort pass.
	searchCtx, finish := context.WithDeadline(ctx, started.Add(time.Duration(budget-3)*time.Second))
	defer finish()
	for round := 0; best.ScheduledCount < upper && searchCtx.Err() == nil && remaining() > 5*time.Second; round++ {
		before := best.ScheduledCount
		t.Setenv("CLINIC_CP_SEARCH_SEED", strconv.Itoa(round+2))
		t.Setenv("CLINIC_CP_SEARCH_PACKING", strconv.Itoa(1-round%2))
		t.Setenv("CLINIC_CP_SEARCH_DAILY_PATTERNS", strconv.Itoa(round%2))
		// Give a high-value room-targeted move the first opportunity when
		// close to the upper bound; for a wide gap release broader windows.
		if round%3 == 0 && upper-before <= 12 {
			best, err = cp30TargetRoomRepair(searchCtx, t, in, best, bounds, upper, 4, 2)
		} else if round%3 == 1 {
			best, err = cp30TargetRoomRepair(searchCtx, t, in, best, bounds, upper, 4, 2)
		} else {
			best, err = cp30MaskRepair(searchCtx, t, in, best, bounds, upper, 4, 2, true)
		}
		if err != nil {
			return best, bounds, roomUpper, stats, err
		}
		if err = referenceValidate(in, best); err != nil {
			return best, bounds, roomUpper, stats, err
		}
		fmt.Printf("UNIFIED repair_round=%d before=%d after=%d upper=%d elapsed=%s\n", round, before, best.ScheduledCount, upper, time.Since(started))
	}
	// Unlike the historical helper, this pass uses the same overall deadline.
	if remaining() > time.Second && best.ScheduledCount > 0 {
		t.Setenv("CLINIC_CP_SEARCH_NEIGHBORHOOD", "quality-times")
		t.Setenv("CLINIC_CP_SEARCH_CACHED_ROOM_CAPS", "")
		t.Setenv("CLINIC_CP_SEARCH_ROOM_BOUNDS", "0")
		t.Setenv("CLINIC_CP_SEARCH_DAILY_PATTERNS", "0")
		t.Setenv("CLINIC_CP_SEARCH_FULL_ONLY", "0")
		t.Setenv("CLINIC_CP_SEARCH_MAX_ONLY", "1")
		t.Setenv("CLINIC_CP_SECONDS", "2")
		var info optimizerResult
		candidate, e := createCourseScheduleCPTrial(ctx, in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences, best.Appointments, 4*time.Second, &info)
		if e == nil {
			_, _, e = cpComfortCompare(best.Appointments, candidate.Appointments)
		}
		if e == nil {
			if err = accept("comfort", candidate, nil); err != nil {
				return best, bounds, roomUpper, stats, err
			}
		} else {
			fmt.Printf("UNIFIED comfort rejected=%v\n", e)
		}
	}
	if err = referenceValidate(in, best); err != nil {
		return best, bounds, roomUpper, stats, err
	}
	return best, bounds, roomUpper, stats, nil
}
