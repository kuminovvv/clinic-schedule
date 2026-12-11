package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// Fault injection is test-only, on synthetic courses, in the Linux
// experiment container. No failure switch is added to the real solver.
func TestSegmentCheckpointInterruptedProcess(t *testing.T) {
	if os.Getenv("CLINIC_SEGMENT_CHECKPOINT_TEST") != "1" || runtime.GOOS != "linux" {
		t.Skip("opt-in Linux subprocess fault injection")
	}
	script := filepath.Join(t.TempDir(), "checkpoint_fixture.py")
	code := `import json, os, signal, sys, time
data = json.load(sys.stdin)
mode = os.environ["CLINIC_CP_TEST_CHECKPOINT_MODE"]
day = data["startDate"]
row = dict(patientNumber=1, procedureId="p", startAt=day+"T09:00", endAt=day+"T09:30")
if mode == "invalid":
    row["startAt"], row["endAt"] = day+"T13:00", day+"T13:30"
record = dict(appointments=[row], scheduledCount=1, unscheduledCount=1,
              optimizerStatus="FEASIBLE", fullStatus="UNKNOWN", searchPhase="segment-checkpoint")
if mode != "empty":
    print("SEGMENT_CHECKPOINT "+json.dumps(record), end="" if mode == "truncated" else "\n", flush=True)
if mode == "timeout":
    time.sleep(60)
os.kill(os.getpid(), signal.SIGKILL)
`
	if err := os.WriteFile(script, []byte(code), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLINIC_OPTIMIZER_SCRIPT", script)
	day := time.Date(2026, 10, 22, 0, 0, 0, 0, time.Local)
	plans := []patientPlan{testCoursePlan(7, 2, "medium", "p")}
	catalog := map[string]procedure{"p": {ID: "p", Name: "Therapy", Room: "room-a", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7}}
	cfg := settings{TimeStepMinutes: 10, WorkWeek: defaultWorkWeek()}
	for _, tc := range []struct {
		mode string
		want bool
	}{
		{"killed", true}, {"timeout", true}, {"invalid", false}, {"truncated", false}, {"empty", false},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			var info optimizerResult
			options := map[string]string{"CLINIC_CP_SEARCH_SEGMENT_CHECKPOINT": "1", "CLINIC_CP_TEST_CHECKPOINT_MODE": tc.mode}
			got, err := createCourseScheduleCPTrialWithOptions(context.Background(), day, plans, catalog, cfg, nil, nil, nil,
				2*time.Second, &info, &optimizerInvocation{script: filepath.Base(script), env: options, canonicalRooms: true})
			if !tc.want {
				if err == nil {
					t.Fatal("unsafe or absent checkpoint accepted")
				}
				return
			}
			if err != nil || got.ScheduledCount != 1 || got.UnscheduledCount != 1 || info.SearchPhase != "segment-checkpoint" ||
				got.SearchStatus != "search_exhausted" || got.InfeasibilityProof != "" {
				t.Fatalf("valid partial checkpoint not recovered: placed=%d missing=%d phase=%s err=%v", got.ScheduledCount, got.UnscheduledCount, info.SearchPhase, err)
			}
			if err := jointAudit(day, plans, catalog, cfg, nil, nil, got); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Exercise a real SegmentDateTime solve, not only a fabricated protocol
// record. Kill the child immediately after its first actual checkpoint.
// The reference witness is never passed to the solver.
func TestSegmentCheckpointRealSolverKill(t *testing.T) {
	if os.Getenv("CLINIC_SEGMENT_CHECKPOINT_TEST") != "1" || runtime.GOOS != "linux" {
		t.Skip("opt-in Linux subprocess fault injection")
	}
	original, err := filepath.Abs(os.Getenv("CLINIC_OPTIMIZER_SCRIPT"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(original); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "kill_real_solver.py")
	code := fmt.Sprintf(`import builtins, os, signal, sys
sys.path.insert(0, %q)
original_print = builtins.print
def interrupt_after_checkpoint(*args, **kwargs):
    original_print(*args, **kwargs)
    if args and isinstance(args[0], str) and args[0].startswith("SEGMENT_CHECKPOINT "):
        sys.stdout.flush()
        os.kill(os.getpid(), signal.SIGKILL)
builtins.print = interrupt_after_checkpoint
from cpsat_compact import main
main()
`, filepath.Dir(original))
	if err := os.WriteFile(script, []byte(code), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLINIC_OPTIMIZER_SCRIPT", script)
	c, err := makeHardPlantedCase(14)
	if err != nil {
		t.Fatal(err)
	}
	opts := map[string]string{
		"CLINIC_CP_SECONDS": "20", "CLINIC_CP_WORKERS": "3", "CLINIC_CP_TIME_UNIT_MINUTES": "10",
		"CLINIC_CP_SEARCH_FULL_ONLY": "1", "CLINIC_CP_SEARCH_PACKING": "1",
		"CLINIC_CP_SEARCH_SEGMENT_DATE_TIME": "1", "CLINIC_CP_SEARCH_SEGMENT_ACTIVATE": "1",
		"CLINIC_CP_SEARCH_SEGMENT_COMPULSORY": "1", "CLINIC_CP_SEARCH_SEGMENT_REUSE": "2",
		"CLINIC_CP_SEARCH_SEGMENT_PARTIAL": "1", "CLINIC_CP_SEARCH_SEGMENT_CHECKPOINT": "1",
	}
	var info optimizerResult
	got, err := createCourseScheduleCPTrialWithOptions(context.Background(), c.input.start, c.input.plans, c.input.procedures,
		c.input.cfg, c.input.occupied, c.input.absences, nil, 22*time.Second, &info,
		&optimizerInvocation{script: filepath.Base(script), env: opts, canonicalRooms: true})
	if err != nil {
		t.Fatal(err)
	}
	if info.SearchPhase != "segment-checkpoint" || got.ScheduledCount <= 0 || got.UnscheduledCount <= 0 {
		t.Fatalf("no interrupted partial checkpoint: phase=%s placed=%d missing=%d", info.SearchPhase, got.ScheduledCount, got.UnscheduledCount)
	}
	if err := referenceValidate(c.input, got); err != nil {
		t.Fatal(err)
	}
	t.Logf("RECOVERED_REAL_CHECKPOINT placed=%d demand=%d rounds=%d cuts=%d", got.ScheduledCount, got.ScheduledCount+got.UnscheduledCount, info.DateRounds, info.DateCuts)
}
