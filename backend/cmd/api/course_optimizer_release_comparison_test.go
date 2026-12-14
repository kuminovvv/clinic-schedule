package main

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"
)

// Opt-in, unchanged representative fixtures; both modes use the same input,
// existing production search policy, and independent validator. Run each mode
// in its own identically resource-capped container to measure memory peaks.
func TestReleaseOptimizerComparison(t *testing.T) {
	mode := os.Getenv("CLINIC_RELEASE_COMPARE_MODE")
	if mode == "" {
		t.Skip("explicit release comparison required")
	}
	if mode != "fast" && mode != "adaptive-cp-sat" {
		t.Fatal("invalid comparison mode")
	}
	fixtures := []struct {
		name  string
		build func() (planted15Case, error)
	}{
		{"planted-05", func() (planted15Case, error) { return makePlanted15Case(5) }},
		{"planted-06", func() (planted15Case, error) { return makePlanted15Case(6) }},
		{"planted-11", func() (planted15Case, error) { return makePlanted15Case(11) }},
		{"planted-14", func() (planted15Case, error) { return makePlanted15Case(14) }},
		{"planted-15", func() (planted15Case, error) { return makePlanted15Case(15) }},
		{"linked-06", func() (planted15Case, error) { return makeLinkedProtectedCase(6) }},
		{"bounded-overload-12", func() (planted15Case, error) { c, _, err := makeBounded50Case(12, true); return c, err }},
	}
	for _, f := range fixtures {
		t.Run(f.name, func(t *testing.T) {
			c, err := f.build()
			if err != nil {
				t.Fatal(err)
			}
			in := c.input
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			started := time.Now()
			var result scheduleResponse
			if mode == "fast" {
				result, err = createCourseScheduleFastAttempt(ctx, in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences, nil)
				if err == nil {
					result, err = finishMandatoryCourseSearch(ctx, in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences, result)
				}
			} else {
				result, err = newProductionHybridOptimizer(adaptiveCoursePreview)(ctx, in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences)
			}
			elapsed := time.Since(started)
			if err != nil {
				t.Fatal(err)
			}
			if err := referenceValidate(in, result); err != nil {
				t.Fatal(err)
			}
			if err := jointAudit(in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences, result); err != nil {
				t.Fatal(err)
			}
			q, err := cpSnapshotQuality(result.Appointments, in.cfg)
			if err != nil {
				t.Fatal(err)
			}
			n, d := previewWorstRatio(in.plans, in.procedures, result)
			fmt.Printf("RELEASE_COMPARE mode=%s case=%s placed=%d/%d fixed=%d seconds=%.3f gap_mean=%.2f worst=%d/%d outcome=%s status=%s\n", mode, f.name, result.ScheduledCount+len(c.protected), result.ScheduledCount+result.UnscheduledCount+len(c.protected), len(c.protected), elapsed.Seconds(), q.GapMean, n, d, result.OptimizerOutcome, result.SearchStatus)
		})
	}
}
