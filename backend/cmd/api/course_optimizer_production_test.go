package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestProductionOptimizerExplicitModeAndFailure(t *testing.T) {
	for _, mode := range []string{"", "fast"} {
		if f, err := configuredProductionScheduleOptimizer(mode, false); err != nil || f != nil {
			t.Fatalf("unexpected mode %q: %v", mode, err)
		}
	}
	if f, err := configuredProductionScheduleOptimizer("adaptive-cp-sat", false); err != nil || f == nil {
		t.Fatal("hybrid not configured", err)
	}
	if _, err := configuredProductionScheduleOptimizer("adaptive-cp-sat", true); err == nil {
		t.Fatal("shadow accepted production mode")
	}
	if _, err := configuredProductionScheduleOptimizer("typo", false); err == nil {
		t.Fatal("invalid mode accepted")
	}
	optimizer := newProductionHybridOptimizer(func(context.Context, time.Time, []patientPlan, map[string]procedure, settings, []timeSlot, map[int]map[string]bool, time.Duration) (scheduleResponse, previewSearchStats, error) {
		return scheduleResponse{ScheduledCount: 1}, previewSearchStats{SolverCalls: 1}, nil
	})
	if _, err := optimizer(context.Background(), time.Time{}, nil, nil, settings{}, nil, nil); !errors.Is(err, errHybridUnavailable) {
		t.Fatalf("silent fallback: %v", err)
	}
}

// Run with the pinned Python runtime and disposable PostgreSQL. Exercise the
// writable API, not the shadow-only test server, and audit the result against
// a separately constructed reference witness with fixed prerequisite pairs.
func TestProductionHybridLiveHTTP(t *testing.T) {
	if os.Getenv("CLINIC_TEST_PRODUCTION_HYBRID") != "1" {
		t.Skip("explicit production hybrid integration required")
	}
	db := cpDisposablePreviewDatabase(t)
	if os.Getenv("CLINIC_OPTIMIZER_SCRIPT") == "" {
		path, err := filepath.Abs("../../optimizer/cpsat_compact.py")
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("CLINIC_OPTIMIZER_SCRIPT", path)
	}
	if err := verifyProductionHybridRuntime(context.Background()); err != nil {
		t.Fatal(err)
	}
	c, err := makeLinkedProtectedCase(6)
	if err != nil {
		t.Fatal(err)
	}
	seedCandidateCourse(t, db, c)
	before := candidateDBFingerprint(t, db)
	var stats previewSearchStats
	calls := 0
	api := &server{db: db, productionOptimizer: newProductionHybridOptimizer(func(ctx context.Context, day time.Time, plans []patientPlan, catalog map[string]procedure, cfg settings, occupied []timeSlot, absences map[int]map[string]bool, budget time.Duration) (scheduleResponse, previewSearchStats, error) {
		calls++
		result, measured, err := adaptiveCoursePreview(ctx, day, plans, catalog, cfg, occupied, absences, budget)
		stats = measured
		return result, measured, err
	})}
	srv := httptest.NewServer(api.routes())
	defer srv.Close()
	client := srv.Client()
	client.Timeout = 30 * time.Second
	post := func(req scheduleRequest, want int) scheduleResponse {
		t.Helper()
		body, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Post(srv.URL+"/v1/schedules/generate", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("HTTP %d, want %d", resp.StatusCode, want)
		}
		var result scheduleResponse
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	date := c.input.start.Format("2006-01-02")
	started := time.Now()
	preview := post(scheduleRequest{Date: date, Preview: true}, http.StatusOK)
	elapsed := time.Since(started)
	if preview.OptimizerMode != "adaptive-cp-sat" || stats.SolverCalls == 0 || stats.SolverResponses == 0 || preview.SnapshotToken == "" || calls != 1 {
		t.Fatalf("real hybrid not exercised: calls=%d responses=%d", stats.SolverCalls, stats.SolverResponses)
	}
	if preview.ScheduledCount+preview.UnscheduledCount != c.fullDemand || preview.ScheduledCount-len(c.protected) < stats.FallbackPlaced {
		t.Fatal("hybrid lost valid incumbent or demand")
	}
	residual := preview
	residual.ScheduledCount -= len(c.protected)
	if err := auditLinkedProtected(c, residual); err != nil {
		t.Fatalf("independent audit: %v", err)
	}
	if after := candidateDBFingerprint(t, db); after != before {
		t.Fatal("preview changed database")
	}
	request := scheduleRequest{Date: date, SnapshotToken: preview.SnapshotToken, PreserveAppointmentIDs: preview.PreserveAppointmentIDs}
	if preview.UnscheduledCount == 0 {
		applied := post(request, http.StatusOK)
		if !reflect.DeepEqual(applied.Appointments, preview.Appointments) {
			t.Fatal("applied schedule differs from preview")
		}
	} else {
		post(request, http.StatusUnprocessableEntity)
		if after := candidateDBFingerprint(t, db); after != before {
			t.Fatal("rejected partial result changed database")
		}
	}
	if calls != 1 {
		t.Fatal("confirmation ran solver again")
	}
	t.Logf("PRODUCTION_HYBRID_HTTP placed=%d/%d Go_incumbent=%d protected=%d elapsed=%s solver_calls=%d solver_responses=%d", preview.ScheduledCount, c.fullDemand, stats.FallbackPlaced+len(c.protected), len(c.protected), elapsed, stats.SolverCalls, stats.SolverResponses)
}

func TestProductionOptimizerRejectsConcurrentSearch(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	optimizer := newProductionHybridOptimizer(func(ctx context.Context, _ time.Time, _ []patientPlan, _ map[string]procedure, _ settings, _ []timeSlot, _ map[int]map[string]bool, _ time.Duration) (scheduleResponse, previewSearchStats, error) {
		close(entered)
		<-release
		return scheduleResponse{}, previewSearchStats{}, ctx.Err()
	})
	done := make(chan error, 1)
	go func() {
		_, err := optimizer(context.Background(), time.Time{}, nil, nil, settings{}, nil, nil)
		done <- err
	}()
	<-entered
	_, err := optimizer(context.Background(), time.Time{}, nil, nil, settings{}, nil, nil)
	close(release)
	if firstErr := <-done; firstErr != nil {
		t.Fatal(firstErr)
	}
	if !errors.Is(err, errHybridBusy) {
		t.Fatalf("expected busy, got %v", err)
	}
}

func TestProductionHybridApplyExactPreviewBothOperations(t *testing.T) {
	f := newScheduleSupplementFixture(t, 1)
	ctx := context.Background()
	calls := 0
	f.api.productionOptimizer = newProductionHybridOptimizer(func(ctx context.Context, day time.Time, plans []patientPlan, catalog map[string]procedure, cfg settings, occupied []timeSlot, absences map[int]map[string]bool, _ time.Duration) (scheduleResponse, previewSearchStats, error) {
		calls++
		result, err := createCourseScheduleFastAttempt(ctx, day, plans, catalog, cfg, occupied, absences, nil)
		return result, previewSearchStats{SolverCalls: 1, SolverResponses: 1}, err
	})
	first := f.preview(t, "generate")
	second := f.preview(t, "generate")
	if first.SnapshotToken == second.SnapshotToken || first.OptimizerMode != "adaptive-cp-sat" {
		t.Fatal("preview identity or mode missing")
	}
	checkApply := func(operation string, preview scheduleResponse, expectedCalls int) {
		t.Helper()
		applied := f.apply(t, operation, preview)
		if applied.Code != http.StatusOK {
			t.Fatalf("apply: HTTP %d %s", applied.Code, applied.Body)
		}
		var result scheduleResponse
		if err := json.Unmarshal([]byte(applied.Body), &result); err != nil {
			t.Fatal(err)
		}
		if calls != expectedCalls || !reflect.DeepEqual(preview.Appointments, result.Appointments) || result.OptimizerMode != preview.OptimizerMode {
			t.Fatal("apply recalculated or changed confirmed preview")
		}
		for _, a := range preview.Appointments {
			var start, end, planID, courseID string
			if err := f.api.db.QueryRow(ctx, `SELECT to_char(start_at,'YYYY-MM-DD"T"HH24:MI'),to_char(end_at,'YYYY-MM-DD"T"HH24:MI'),source_plan_id::text,source_course_id::text FROM appointments WHERE id=$1`, a.ID).Scan(&start, &end, &planID, &courseID); err != nil || start != a.StartAt || end != a.EndAt || planID != a.SourcePlanID || courseID != a.SourceCourseID {
				t.Fatalf("stored row differs from preview: %v", err)
			}
		}
	}
	checkApply("generate", first, 2)
	if r := f.apply(t, "generate", second); r.Code != http.StatusConflict {
		t.Fatalf("accepted stale second preview: %d", r.Code)
	}
	f.updateSessionCount(t, 2)
	preview := f.preview(t, "supplement")
	if preview.PreservedCount != 1 || preview.AddedCount != 1 || preview.RemovedCount != 0 {
		t.Fatalf("invalid supplement counts: %+v", preview)
	}
	checkApply("supplement", preview, 3)
	if r := f.apply(t, "supplement", preview); r.Code != http.StatusConflict {
		t.Fatalf("reused token: %d", r.Code)
	}
	var count int
	if err := f.api.db.QueryRow(ctx, "SELECT count(*) FROM appointments WHERE id=$1", first.Appointments[0].ID).Scan(&count); err != nil || count != 1 {
		t.Fatal("supplement deleted original", err)
	}
}
