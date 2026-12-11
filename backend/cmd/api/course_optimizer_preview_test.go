package main

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func previewTestInput() (time.Time, []patientPlan, map[string]procedure, settings) {
	day := time.Date(2099, 2, 2, 0, 0, 0, 0, time.Local)
	plans := []patientPlan{testCoursePlan(2, 1, "medium", "p")}
	catalog := map[string]procedure{"p": {ID: "p", Name: "Therapy", Room: "room-a", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7}}
	cfg := settings{TimeStepMinutes: 10, WorkWeek: defaultWorkWeek()}
	return day, plans, catalog, cfg
}

func TestAdaptivePreviewNearFullLimit(t *testing.T) {
	for _, tc := range []struct {
		total int
		mode  string
		want  int
	}{
		{100, "3", 3}, {200, "3", 4}, {626, "3", 12}, {2000, "3", 12}, {626, "2", 3}, {2000, "1", 3},
	} {
		if got := previewNearFullLimit(tc.total, tc.mode); got != tc.want {
			t.Fatalf("unexpected near-full limit for %+v: %d", tc, got)
		}
	}
}

func TestAdaptivePreviewWindowRepairIsInputSizeIndependentAndOptIn(t *testing.T) {
	t.Setenv("CLINIC_CP_PREVIEW_WINDOW_REPAIR", "")
	if previewWindowRepairEnabled(true, 1, 2) {
		t.Fatal("window repair cannot be enabled by default")
	}
	t.Setenv("CLINIC_CP_PREVIEW_WINDOW_REPAIR", "1")
	for _, tc := range []struct {
		shortTrial bool
		placed     int
		upper      int
		want       bool
	}{
		{true, 1, 2, true},
		{true, 173, 176, true},
		{true, 0, 1, false},
		{true, 2, 2, false},
		{false, 1, 2, false},
	} {
		if got := previewWindowRepairEnabled(tc.shortTrial, tc.placed, tc.upper); got != tc.want {
			t.Fatalf("wrong repair eligibility for %+v: got %t", tc, got)
		}
	}
}

func TestAdaptivePreviewWindowRepairExactSeconds(t *testing.T) {
	for _, tc := range []struct {
		original  int
		remaining time.Duration
		eligible  bool
		want      int
	}{
		{14, 18 * time.Second, true, 13},
		{14, 16 * time.Second, true, 11},
		{14, 16 * time.Second, false, 14},
		{3, 16 * time.Second, true, 3},
		{14, 8 * time.Second, true, 14},
		{14, 10 * time.Second, true, 5},
	} {
		if got := previewWindowRepairExactSeconds(tc.original, tc.remaining, tc.eligible); got != tc.want {
			t.Fatalf("wrong repair budget for %+v: got %d", tc, got)
		}
	}
}

func TestAdaptivePreviewWindowRepairNearBound(t *testing.T) {
	for _, tc := range []struct {
		placed, upper int
		want          bool
	}{
		{0, 200, false}, {200, 200, false}, {201, 200, false},
		{197, 200, true}, {190, 200, false},
		{1, 3, true}, {1, 100, false},
		{1000, 1030, true}, {1000, 1050, false},
	} {
		if got := previewWindowRepairNearBound(tc.placed, tc.upper); got != tc.want {
			t.Fatalf("unexpected bound proximity for %+v: %t", tc, got)
		}
	}
}

func TestAdaptivePreviewWindowRepairProtectedScope(t *testing.T) {
	day, plans, catalog, cfg := previewTestInput()
	patient := plans[0].PatientNumber
	protected := []timeSlot{{
		start: day.Add(9 * time.Hour), end: day.Add(9*time.Hour + 30*time.Minute),
		patient: &patient, room: "room-a", procedureID: "p",
		sourcePlanDate: day.Format("2006-01-02"),
	}}
	if previewWindowRepairScopeSupported(day, plans, catalog, cfg, protected, true, false) {
		t.Fatal("protected repair requires independently gated fixed segment mode")
	}
	if !previewWindowRepairScopeSupported(day, plans, catalog, cfg, protected, true, true) {
		t.Fatal("explicit known unlinked protected appointment should be eligible")
	}
	bad := append([]timeSlot(nil), protected...)
	bad[0].procedureID = "unknown"
	if previewWindowRepairScopeSupported(day, plans, catalog, cfg, bad, true, true) {
		t.Fatal("unknown protected appointment cannot enter repair")
	}
	linked := append([]patientPlan(nil), plans...)
	linked[0].Severity = "high"
	linked[0].ProcedurePrerequisites = map[string]string{"p": "prep"}
	if previewWindowRepairScopeSupported(day, linked, catalog, cfg, protected, true, true) {
		t.Fatal("protected prerequisite-linked appointment cannot enter unlinked repair")
	}
	if !previewWindowRepairScopeSupported(day, plans, catalog, cfg, nil, false, false) {
		t.Fatal("existing unfixed path should remain eligible")
	}
}

func TestAdaptivePreviewSegmentMaxPartialOptIn(t *testing.T) {
	for key, val := range map[string]string{
		"CLINIC_CP_PREVIEW_SEGMENT_MAX_PARTIAL": "1", "CLINIC_CP_PREVIEW_SEGMENT_DATE_TIME": "1",
		"CLINIC_CP_PREVIEW_SEGMENT_PORTFOLIO": "release", "CLINIC_CP_PREVIEW_SEGMENT_RELEASE_ROUND": "1",
		"CLINIC_CP_PREVIEW_SEGMENT_WORKERS": "4", "CLINIC_CP_PREVIEW_SEGMENT_MEMORY": "2",
		"CLINIC_CP_PREVIEW_SEGMENT_REUSE": "2", "CLINIC_CP_PREVIEW_SEGMENT_ADAPTIVE_WORKERS": "0",
		"CLINIC_CP_PREVIEW_HYBRID_EXACT": "0",
	} {
		t.Setenv(key, val)
	}
	if previewSegmentMaxPartialEnabled(false) || !previewSegmentMaxPartialEnabled(true) {
		t.Fatal("partial maximum must be limited to explicit short trial")
	}
	// The isolated adaptive-worker profile is an alternative opt-in path:
	// it keeps the same four-worker ceiling but starts without ReleaseRound's
	// fixed portfolio so the worker count can be reduced from memory telemetry.
	t.Setenv("CLINIC_CP_PREVIEW_SEGMENT_PORTFOLIO", "off")
	t.Setenv("CLINIC_CP_PREVIEW_SEGMENT_RELEASE_ROUND", "0")
	t.Setenv("CLINIC_CP_PREVIEW_SEGMENT_ADAPTIVE_WORKERS", "1")
	if !previewSegmentMaxPartialEnabled(true) {
		t.Fatal("isolated adaptive-worker partial maximum should be enabled")
	}
	t.Setenv("CLINIC_CP_PREVIEW_SEGMENT_ADAPTIVE_WORKERS", "0")
	if previewSegmentMaxPartialEnabled(true) {
		t.Fatal("adaptive-worker profile must require its explicit flag")
	}
	t.Setenv("CLINIC_CP_PREVIEW_SEGMENT_PORTFOLIO", "release")
	t.Setenv("CLINIC_CP_PREVIEW_SEGMENT_RELEASE_ROUND", "1")
	t.Setenv("CLINIC_CP_PREVIEW_SEGMENT_ADAPTIVE_WORKERS", "0")
	t.Setenv("CLINIC_CP_PREVIEW_SEGMENT_MAX_PARTIAL", "0")
	if previewSegmentMaxPartialEnabled(true) {
		t.Fatal("disabled experiment was enabled")
	}
	t.Setenv("CLINIC_CP_PREVIEW_SEGMENT_MAX_PARTIAL", "1")
	t.Setenv("CLINIC_CP_PREVIEW_SEGMENT_WORKERS", "3")
	if previewSegmentMaxPartialEnabled(true) {
		t.Fatal("ReleaseRound must retain its fixed four-worker portfolio")
	}
	t.Setenv("CLINIC_CP_PREVIEW_SEGMENT_PORTFOLIO", "off")
	t.Setenv("CLINIC_CP_PREVIEW_SEGMENT_RELEASE_ROUND", "0")
	t.Setenv("CLINIC_CP_PREVIEW_SEGMENT_ADAPTIVE_WORKERS", "0")
	if !previewSegmentMaxPartialEnabled(true) {
		t.Fatal("isolated three-worker MaxPartial profile should be enabled")
	}
}

func TestAdaptivePreviewPartialCountFirst(t *testing.T) {
	_, plans, catalog, _ := previewTestInput()
	plans[0].ProcedureCounts["p"] = 3
	second := testCoursePlan(2, 1, "medium", "p")
	second.PatientNumber = 2
	plans = append(plans, second)
	a, b := plans[0].PatientNumber, second.PatientNumber
	result := func(ns ...int) scheduleResponse {
		r := scheduleResponse{ScheduledCount: len(ns)}
		for _, n := range ns {
			r.Appointments = append(r.Appointments, appointment{PatientNumber: &n})
		}
		return r
	}
	if !previewPartialFairer(plans, catalog, result(a, b), result(a, a)) ||
		previewPartialFairer(plans, catalog, result(a, b), result(a, a, a)) ||
		!previewPartialFairer(plans, catalog, result(a, a, a), result(a, b)) {
		t.Fatal("cardinality must precede coverage, which breaks count ties")
	}
}

func TestAdaptivePreviewSegmentCheckpointOutput(t *testing.T) {
	valid := `SEGMENT_CHECKPOINT {"appointments":[{}],"scheduledCount":1,"unscheduledCount":2,"optimizerStatus":"FEASIBLE","fullStatus":"UNKNOWN","searchPhase":"segment-checkpoint"}`
	better := `SEGMENT_CHECKPOINT {"appointments":[{},{}],"scheduledCount":2,"unscheduledCount":1,"optimizerStatus":"FEASIBLE","fullStatus":"UNKNOWN","searchPhase":"segment-checkpoint"}`
	invalid := `SEGMENT_CHECKPOINT {"appointments":[{}],"scheduledCount":3,"unscheduledCount":0,"optimizerStatus":"FEASIBLE","fullStatus":"UNKNOWN","searchPhase":"segment-checkpoint"}`
	final, best := segmentCheckpointOutput([]byte(valid + "\n" + better + "\n" + invalid + "\n" + valid + "\n" + `SEGMENT_CHECKPOINT {`))
	if final != nil || best == nil || *best.ScheduledCount != 2 {
		t.Fatal("must retain best complete well-formed checkpoint, not truncated output")
	}
	final, best = segmentCheckpointOutput([]byte(valid + "\n" + `{"scheduledCount":3}` + "\n"))
	if string(final) != `{"scheduledCount":3}` || best == nil || *best.ScheduledCount != 1 {
		t.Fatal("normal final response must remain separate from checkpoint")
	}
	_, best = segmentCheckpointOutput([]byte(valid))
	if best != nil {
		t.Fatal("unterminated checkpoint must not be accepted")
	}
}

func TestAdaptivePreviewSegmentMemorySamples(t *testing.T) {
	samples := segmentMemorySamples([]byte("private stderr\nSEGMENT_MEMORY before-master 0 100 200 1024 2048\nSEGMENT_MEMORY after-master 1 100 200 1024 2048 extra\nSEGMENT_MEMORY unknown 0 100 200 1024 2048\nSEGMENT_MEMORY after-days 1 120 240 2048 4096\n"))
	if len(samples) != 2 || samples[0].Stage != "before-master" || samples[1].PeakBytes != 4096 || samples[1].Round != 1 {
		t.Fatalf("invalid memory telemetry: %+v", samples)
	}
}

func TestAdaptivePreviewModeAndProcessIsolation(t *testing.T) {
	if mode, err := configuredCoursePreviewOptimizer(""); err != nil || mode != nil {
		t.Fatal("default preview must preserve existing scheduler")
	}
	if mode, err := configuredCoursePreviewOptimizer("adaptive-cp-sat"); err != nil || mode == nil {
		t.Fatal("adaptive preview opt-in is unavailable")
	}
	if _, err := configuredCoursePreviewOptimizer("unknown"); err == nil {
		t.Fatal("unknown preview mode must fail explicitly")
	}
	base := []string{"PATH=/bin", "CLINIC_CP_SEARCH_SEED=999", "CLINIC_CP_BENCH_CASE=fixture", "clinic_cp_seconds=60", "DATABASE_URL=fixture", "CLINIC_TEST_DATABASE_URL=fixture", "CLINIC_TEST_TOKEN=fixture", "CLINIC_BOUNDED50_CASE=fixture", "OTHER=preserve"}
	first := optimizerChildEnv(base, map[string]string{"CLINIC_CP_SEARCH_SEED": "1", "CLINIC_CP_BENCH_CASE": "fixture", "CLINIC_TEST_TOKEN": "fixture", "CLINIC_BOUNDED50_CASE": "fixture"})
	second := optimizerChildEnv(base, map[string]string{"CLINIC_CP_SEARCH_SEED": "2"})
	if !reflect.DeepEqual(first, []string{"PATH=/bin", "OTHER=preserve", "CLINIC_CP_SEARCH_SEED=1"}) ||
		!reflect.DeepEqual(second, []string{"PATH=/bin", "OTHER=preserve", "CLINIC_CP_SEARCH_SEED=2"}) {
		t.Fatal("solver options or database settings leaked between invocations")
	}
	if base[1] != "CLINIC_CP_SEARCH_SEED=999" {
		t.Fatal("parent environment was mutated")
	}
}

func TestPreviewFairnessEligibilityUsesConfiguredCalendarAndGrid(t *testing.T) {
	day, plans, catalog, cfg := previewTestInput()
	cfg.TimeStepMinutes = 5
	cfg.WorkWeek[0].Start = "08:35"
	cfg.WorkWeek[0].End = "17:05"
	cfg.WorkWeek[0].Breaks = []weeklyBreak{{ID: "break", Name: "Break", Start: "12:55", End: "13:35"}}
	if !previewFairnessEligible(day, plans, catalog, cfg, nil, 5) {
		t.Fatal("fairness must accept the configured calendar and compatible time grid")
	}
	catalog["p"] = procedure{ID: "p", Name: "Therapy", DurationMinutes: 31, MinIntervalDays: 1, DefaultWeeklyCount: 7}
	if previewFairnessEligible(day, plans, catalog, cfg, nil, 5) {
		t.Fatal("fairness must reject durations that do not fit its configured time grid")
	}
}

func TestAdaptivePreviewCompactOptionsAreScopedAndReversible(t *testing.T) {
	// The v15 improvements are automatic only for the experimental preview
	// and can be disabled independently for controlled comparisons.
	t.Setenv("CLINIC_CP_PREVIEW_SPARSE_FROZEN", "")
	t.Setenv("CLINIC_CP_PREVIEW_FAST_PRESOLVE", "")
	got := previewCompactModelOptions(2500, "room-target", "cpsat_compact.py")
	if !reflect.DeepEqual(got, map[string]string{
		"CLINIC_CP_SEARCH_SPARSE_FROZEN": "1",
		"CLINIC_CP_SEARCH_FAST_PRESOLVE": "1",
	}) {
		t.Fatalf("missing v15 experimental defaults: %+v", got)
	}
	if got := previewCompactModelOptions(2500, "hinted", "cpsat_compact.py"); len(got) != 1 ||
		got["CLINIC_CP_SEARCH_FAST_PRESOLVE"] != "1" {
		t.Fatalf("global hinted phase options: %+v", got)
	}
	if got := previewCompactModelOptions(2500, "quality-times", "cpsat_compact.py"); len(got) != 0 {
		t.Fatalf("comfort model must preserve original settings: %+v", got)
	}
	if got := previewCompactModelOptions(2500, "room-target", "cpsat_fairness.py"); len(got) != 0 {
		t.Fatalf("other solver inherited compact-only settings: %+v", got)
	}
	if got := previewCompactModelOptions(999, "room-target", "cpsat_compact.py"); len(got) != 1 ||
		got["CLINIC_CP_SEARCH_SPARSE_FROZEN"] != "1" {
		t.Fatalf("small course options: %+v", got)
	}
	t.Setenv("CLINIC_CP_PREVIEW_SPARSE_FROZEN", "0")
	t.Setenv("CLINIC_CP_PREVIEW_FAST_PRESOLVE", "0")
	if got := previewCompactModelOptions(2500, "room-target", "cpsat_compact.py"); len(got) != 0 {
		t.Fatalf("explicit opt-out was ignored: %+v", got)
	}
}

func TestAdaptivePreviewLargeCardinalityAndFairnessDefaults(t *testing.T) {
	t.Setenv("CLINIC_CP_PREVIEW_CARDINALITY_FOCUS", "")
	t.Setenv("CLINIC_CP_PREVIEW_FAIR_GREEDY", "")
	if !previewCardinalityFocus(2000) || previewCardinalityFocus(1999) ||
		!previewGreedyFairnessEnabled() {
		t.Fatal("large-course experimental preview defaults were not applied")
	}
	t.Setenv("CLINIC_CP_PREVIEW_CARDINALITY_FOCUS", "0")
	t.Setenv("CLINIC_CP_PREVIEW_FAIR_GREEDY", "0")
	if previewCardinalityFocus(3000) || previewGreedyFairnessEnabled() {
		t.Fatal("explicit preview search policy opt-out was ignored")
	}
	t.Setenv("CLINIC_CP_PREVIEW_CARDINALITY_FOCUS", "1")
	t.Setenv("CLINIC_CP_PREVIEW_FAIR_GREEDY", "1")
	if !previewCardinalityFocus(3000) || !previewGreedyFairnessEnabled() {
		t.Fatal("explicit preview search policy opt-in was ignored")
	}
}

func TestAdaptivePreviewStrictNeighborIsOptIn(t *testing.T) {
	t.Setenv("CLINIC_CP_PREVIEW_STRICT_NEIGHBOR", "")
	if previewStrictNeighborEligible(2241, 2029, 2080) {
		t.Fatal("strict neighborhood must be opt-in")
	}
	t.Setenv("CLINIC_CP_PREVIEW_STRICT_NEIGHBOR", "1")
	if !previewStrictNeighborEligible(2241, 2029, 2080) {
		t.Fatal("near-bound large-course strict search was not enabled")
	}
	for _, tc := range []struct {
		total, placed, upper int
	}{
		{2748, 2309, 2426},
		{1500, 1450, 1490},
		{2241, 2080, 2080},
		{2241, 2081, 2080},
		{2241, 2029, 0},
	} {
		if previewStrictNeighborEligible(tc.total, tc.placed, tc.upper) {
			t.Fatalf("strict search included unsuitable course: %+v", tc)
		}
	}
	t.Setenv("CLINIC_CP_PREVIEW_STRICT_NEIGHBOR", "0")
	if previewStrictNeighborEligible(2241, 2029, 2080) {
		t.Fatal("explicit opt-out ignored")
	}
}

func TestAdaptivePreviewMediumLastChanceIsOptIn(t *testing.T) {
	t.Setenv("CLINIC_CP_PREVIEW_MEDIUM_LAST_CHANCE", "")
	if previewMediumLastChance(1500, 1450, 1490) {
		t.Fatal("medium last-chance search must be opt-in")
	}
	t.Setenv("CLINIC_CP_PREVIEW_MEDIUM_LAST_CHANCE", "1")
	if !previewMediumLastChance(1500, 1450, 1490) ||
		previewMediumLastChance(999, 900, 950) ||
		previewMediumLastChance(2000, 1900, 1950) ||
		previewMediumLastChance(1500, 1490, 1490) {
		t.Fatal("medium last-chance eligibility incorrect")
	}
	t.Setenv("CLINIC_CP_PREVIEW_MEDIUM_LAST_CHANCE", "0")
	if previewMediumLastChance(1500, 1450, 1490) {
		t.Fatal("explicit opt-out ignored")
	}
}

func TestAdaptivePreviewExtraCountBudget(t *testing.T) {
	t.Setenv("CLINIC_CP_PREVIEW_EXTRA_COUNT", "")
	if previewExtraCountSeconds(30*time.Second, 8*time.Second) != 0 {
		t.Fatal("extra count must be opt-in")
	}
	t.Setenv("CLINIC_CP_PREVIEW_EXTRA_COUNT", "1")
	for _, tc := range []struct {
		budget, left time.Duration
		want         int
	}{
		{20 * time.Second, 8 * time.Second, 0},
		{30 * time.Second, 3499 * time.Millisecond, 0},
		{30 * time.Second, 3500 * time.Millisecond, 2},
		{30 * time.Second, 4500 * time.Millisecond, 3},
		{30 * time.Second, 8 * time.Second, 3},
	} {
		if got := previewExtraCountSeconds(tc.budget, tc.left); got != tc.want {
			t.Fatalf("budget=%v left=%v: got %d want %d", tc.budget, tc.left, got, tc.want)
		}
	}
}

func TestAdaptivePreviewExtraCountPolicyIsIsolated(t *testing.T) {
	t.Setenv("CLINIC_CP_PREVIEW_EXTRA_COUNT", "1")
	if previewExtraCountSeconds(adaptivePreviewBudget, 8*time.Second) != 0 ||
		previewTrialExtraCountSeconds(true, 8*time.Second) != 3 {
		t.Fatal("short trial budget policy must not affect ordinary preview")
	}
}

func TestAdaptivePreviewFinalQualityBudget(t *testing.T) {
	for _, tc := range []struct{ left, want time.Duration }{
		{0, 0},
		{1499 * time.Millisecond, 0},
		{1500 * time.Millisecond, 600 * time.Millisecond},
		{1900 * time.Millisecond, time.Second},
		{2550 * time.Millisecond, 1650 * time.Millisecond},
		{4900 * time.Millisecond, 4 * time.Second},
		{10 * time.Second, 4 * time.Second},
	} {
		if got := previewFinalQualityBudget(tc.left); got != tc.want {
			t.Errorf("left=%s: got %s want %s", tc.left, got, tc.want)
		}
	}
}

func TestAdaptivePreviewComfortAfterFairnessBudget(t *testing.T) {
	t.Setenv("CLINIC_CP_PREVIEW_COMFORT_AFTER_FAIRNESS", "")
	if previewComfortSeconds(true, 2000, 2080, 10*time.Second) != 0 {
		t.Fatal("post-fairness comfort must be opt-in on overloaded courses")
	}
	if previewComfortSeconds(false, 2000, 2080, 3*time.Second) != 2 ||
		previewComfortSeconds(true, 2080, 2080, 3*time.Second) != 2 {
		t.Fatal("existing non-cardinality-focused comfort policy changed")
	}
	t.Setenv("CLINIC_CP_PREVIEW_COMFORT_AFTER_FAIRNESS", "1")
	if previewComfortSeconds(true, 2000, 2080, 2700*time.Millisecond) != 0 ||
		previewComfortSeconds(true, 2000, 2080, 2800*time.Millisecond) != 1 {
		t.Fatal("short quality pass must be limited by the remaining preview budget")
	}
	t.Setenv("CLINIC_CP_PREVIEW_COMFORT_AFTER_FAIRNESS", "0")
	if previewComfortSeconds(true, 2000, 2080, 10*time.Second) != 0 {
		t.Fatal("explicit opt-out was ignored")
	}
}

func TestPreviewGreedyComfortPreservesMedicalAndDailyAssignments(t *testing.T) {
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)
	plans := []patientPlan{{PatientNumber: 1, Severity: "medium", StayDays: 1,
		ProcedureIDs: []string{"a", "b"}, ProcedureCounts: map[string]int{"a": 1, "b": 1}}}
	catalog := map[string]procedure{
		"a": {ID: "a", Name: "A", Room: "A", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7},
		"b": {ID: "b", Name: "B", Room: "B", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7},
	}
	cfg := settings{TimeStepMinutes: 10, WorkWeek: defaultWorkWeek()}
	slots := []optimizedSlot{
		{PatientNumber: 1, ProcedureID: "a", StartAt: "2026-12-01T09:00", EndAt: "2026-12-01T09:30"},
		{PatientNumber: 1, ProcedureID: "b", StartAt: "2026-12-01T10:00", EndAt: "2026-12-01T10:30"},
	}
	before, err := validateOptimizedSchedule(day, plans, catalog, cfg, nil, nil, slots)
	if err != nil {
		t.Fatal(err)
	}
	after, improved := previewGreedyComfort(context.Background(), day, plans, catalog, cfg, nil, nil, before)
	if !improved || after.ScheduledCount != before.ScheduledCount {
		t.Fatalf("expected count-preserving comfort improvement: %t %+v", improved, after)
	}
	if oldGap, newGap, err := cpComfortCompare(before.Appointments, after.Appointments); err != nil || oldGap != 30 || newGap != 0 {
		t.Fatalf("old=%d new=%d err=%v", oldGap, newGap, err)
	}
	if err := validateGeneratedCourse(day, plans, catalog, cfg, nil, nil, after); err != nil {
		t.Fatal(err)
	}
	otherPatient := 9
	blocked := []timeSlot{{start: day.Add(9*time.Hour + 30*time.Minute), end: day.Add(10 * time.Hour), room: "B", patient: &otherPatient}}
	blockedBefore, err := validateOptimizedSchedule(day, plans, catalog, cfg, blocked, nil, slots)
	if err != nil {
		t.Fatal(err)
	}
	blockedAfter, improved := previewGreedyComfort(context.Background(), day, plans, catalog, cfg, blocked, nil, blockedBefore)
	if !improved || blockedAfter.Appointments[0].StartAt != "2026-12-01T09:30" {
		t.Fatal("preceding procedure must move later when the next procedure cannot move earlier")
	}
	if _, newGap, err := cpComfortCompare(blockedBefore.Appointments, blockedAfter.Appointments); err != nil || newGap != 0 {
		t.Fatalf("reverse gap improvement was invalid: %d %v", newGap, err)
	}
	if err := validateGeneratedCourse(day, plans, catalog, cfg, blocked, nil, blockedAfter); err != nil {
		t.Fatal(err)
	}
	fullyBlocked := append(append([]timeSlot(nil), blocked...), timeSlot{
		start: day.Add(9*time.Hour + 30*time.Minute), end: day.Add(10 * time.Hour), room: "A", patient: &otherPatient,
	})
	fullyBlockedBefore, err := validateOptimizedSchedule(day, plans, catalog, cfg, fullyBlocked, nil, slots)
	if err != nil {
		t.Fatal(err)
	}
	fullyBlockedAfter, improved := previewGreedyComfort(context.Background(), day, plans, catalog, cfg, fullyBlocked, nil, fullyBlockedBefore)
	if improved || !reflect.DeepEqual(fullyBlockedBefore.Appointments, fullyBlockedAfter.Appointments) {
		t.Fatal("must retain incumbent when both movements violate room occupancy")
	}
}

func TestPreviewGreedyComfortSwapsBusyRoomSlotsSafely(t *testing.T) {
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)
	plans := []patientPlan{
		{PatientNumber: 1, Severity: "medium", StayDays: 1, ProcedureIDs: []string{"a", "b"}, ProcedureCounts: map[string]int{"a": 1, "b": 1}},
		{PatientNumber: 2, Severity: "medium", StayDays: 1, ProcedureIDs: []string{"b"}, ProcedureCounts: map[string]int{"b": 1}},
		{PatientNumber: 3, Severity: "medium", StayDays: 1, ProcedureIDs: []string{"a"}, ProcedureCounts: map[string]int{"a": 1}},
	}
	catalog := map[string]procedure{
		"a": {ID: "a", Name: "A", Room: "A", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7},
		"b": {ID: "b", Name: "B", Room: "B", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7},
	}
	cfg := settings{TimeStepMinutes: 10, WorkWeek: defaultWorkWeek()}
	slots := []optimizedSlot{
		{PatientNumber: 1, ProcedureID: "a", StartAt: "2026-12-01T09:00", EndAt: "2026-12-01T09:30"},
		{PatientNumber: 1, ProcedureID: "b", StartAt: "2026-12-01T10:00", EndAt: "2026-12-01T10:30"},
		{PatientNumber: 2, ProcedureID: "b", StartAt: "2026-12-01T09:30", EndAt: "2026-12-01T10:00"},
		{PatientNumber: 3, ProcedureID: "a", StartAt: "2026-12-01T09:30", EndAt: "2026-12-01T10:00"},
	}
	before, err := validateOptimizedSchedule(day, plans, catalog, cfg, nil, nil, slots)
	if err != nil {
		t.Fatal(err)
	}
	after, improved := previewGreedyComfort(context.Background(), day, plans, catalog, cfg, nil, nil, before)
	if !improved || after.ScheduledCount != 4 {
		t.Fatalf("expected safe two-patient swap: improved=%t count=%d", improved, after.ScheduledCount)
	}
	oldGap, newGap, err := cpComfortCompare(before.Appointments, after.Appointments)
	if err != nil || oldGap != 30 || newGap != 0 {
		t.Fatalf("swap must lower one patient's gap without increasing another: old=%d new=%d err=%v", oldGap, newGap, err)
	}
	if err := validateGeneratedCourse(day, plans, catalog, cfg, nil, nil, after); err != nil {
		t.Fatal(err)
	}
}

func TestAdaptivePreviewRoomProofGuards(t *testing.T) {
	day, plans, catalog, cfg := previewTestInput()
	if !previewRoomBoundEligible(day, plans, catalog, cfg, nil) || previewTimeUnit(plans, catalog, cfg) != 10 {
		t.Fatal("expected eligible simple synthetic course")
	}
	n := plans[0].PatientNumber
	fixed := timeSlot{patient: &n, start: day.Add(9 * time.Hour), end: day.Add(9*time.Hour + 30*time.Minute), sourcePlanDate: day.Format("2006-01-02"), procedureID: "p", room: "room-a"}
	if previewRoomBoundEligible(day, plans, catalog, cfg, []timeSlot{fixed}) {
		t.Fatal("room relaxation must not prove bounds for fixed course sessions")
	}
	offMinute := fixed
	offMinute.patient = nil
	offMinute.end = offMinute.end.Add(time.Second)
	if previewRoomBoundEligible(day, plans, catalog, cfg, []timeSlot{offMinute}) {
		t.Fatal("minute-only relaxation must not use subminute occupancy")
	}
	p := catalog["p"]
	p.Room = "Straße"
	p.DurationMinutes = 35
	catalog["p"] = p
	if !previewRoomBoundEligible(day, plans, catalog, cfg, nil) || previewTimeUnit(plans, catalog, cfg) != 1 {
		t.Fatal("Unicode rooms must be supported without incompatible time compression")
	}
	if previewRoomID("Straße") == previewRoomID("STRASSE") ||
		previewRoomID(" Кабинет А ") != previewRoomID("кабинет а") ||
		previewRoomID("") != "" {
		t.Fatal("room alias must preserve Go room equivalence")
	}
	input := courseOptimizerPayload(day, plans, catalog, cfg, []timeSlot{fixed}, nil, nil)
	aliased := previewOptimizerPayload(input)
	if input.Procedures["p"].Room != "Straße" || input.Occupied[0].Room != "room-a" ||
		aliased.Procedures["p"].Room != previewRoomID("Straße") ||
		aliased.Occupied[0].Room != previewRoomID("room-a") {
		t.Fatal("aliasing changed the original Go input")
	}
}

func TestAdaptivePreviewOnlyExactRoomCaps(t *testing.T) {
	_, plans, catalog, _ := previewTestInput()
	plans[0].ProcedureCounts["p"] = 3
	m, shortage := 2, 1
	row := previewRoomBound{Room: previewRoomID("ROOM-A"), Demand: 3, Status: "FEASIBLE", Maximum: &m, ProvenShortage: &shortage}
	upper, caps, err := previewRoomCaps(plans, catalog, []previewRoomBound{row})
	if err != nil || upper != 3 || len(caps) != 0 {
		t.Fatal("FEASIBLE must not tighten proof")
	}
	row.Status = "OPTIMAL"
	upper, caps, err = previewRoomCaps(plans, catalog, []previewRoomBound{row})
	if err != nil || upper != 2 || caps[previewRoomID("room-a")] != 2 {
		t.Fatal("exact room bound was not accepted")
	}
	if _, _, err := previewRoomCaps(plans, catalog, []previewRoomBound{row, row}); err == nil {
		t.Fatal("duplicate diagnostic room must be rejected")
	}
	bad := 2
	row.ProvenShortage = &bad
	if _, _, err := previewRoomCaps(plans, catalog, []previewRoomBound{row}); err == nil {
		t.Fatal("inconsistent proof arithmetic must be rejected")
	}
}

func TestAdaptivePreviewRetainsValidatedFallback(t *testing.T) {
	day, plans, catalog, cfg := previewTestInput()
	plans[0].StayDays = 1
	second := testCoursePlan(1, 1, "medium", "p")
	second.PatientNumber = 2
	plans = append(plans, second)
	occupied := []timeSlot{{start: day.Add(9*time.Hour + 30*time.Minute), end: day.Add(16 * time.Hour)}}
	// Deliberately unavailable solver: the existing validated Go result must
	// survive every failed attempt, with no invented proof of impossibility.
	t.Setenv("CLINIC_OPTIMIZER_PYTHON", filepath.Join(t.TempDir(), "missing-python"))
	got, stats, err := adaptiveCoursePreview(context.Background(), day, plans, catalog, cfg, occupied, nil, 12*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if got.ScheduledCount != 1 || got.UnscheduledCount != 1 || stats.Upper != 2 || stats.SolverCalls == 0 ||
		got.SearchStatus != "search_exhausted" || got.InfeasibilityProof != "" {
		t.Fatalf("unexpected fallback: counts %d/%d status=%s stats=%+v", got.ScheduledCount, got.UnscheduledCount, got.SearchStatus, stats)
	}
	if err := validateGeneratedCourse(day, plans, catalog, cfg, occupied, nil, got); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := adaptiveCoursePreview(ctx, day, plans, catalog, cfg, occupied, nil, time.Second); err == nil {
		t.Fatal("canceled request cannot be reported as successful")
	}
}

func TestAdaptivePreviewPreservesFixedSession(t *testing.T) {
	day, plans, catalog, cfg := previewTestInput()
	n := plans[0].PatientNumber
	fixed := timeSlot{patient: &n, start: day.Add(9 * time.Hour), end: day.Add(9*time.Hour + 30*time.Minute), sourcePlanDate: day.Format("2006-01-02"), procedureID: "p", room: "room-a"}
	got, stats, err := adaptiveCoursePreview(context.Background(), day, plans, catalog, cfg, []timeSlot{fixed}, nil, time.Second)
	if err != nil || got.ScheduledCount != 1 || got.UnscheduledCount != 0 || stats.RoomBoundCalls != 0 || stats.SolverCalls != 0 {
		t.Fatalf("fixed fallback failed: %v %+v %+v", err, got, stats)
	}
	if len(got.Appointments) != 1 || !strings.HasPrefix(got.Appointments[0].StartAt, day.AddDate(0, 0, 1).Format("2006-01-02")) {
		t.Fatal("fixed treatment was repeated on the same day")
	}
	if err := validateGeneratedCourse(day, plans, catalog, cfg, []timeSlot{fixed}, nil, got); err != nil {
		t.Fatal(err)
	}
}

func TestAdaptivePreviewSegmentFixedEligibility(t *testing.T) {
	day, plans, catalog, _ := previewTestInput()
	n := plans[0].PatientNumber
	fixed := timeSlot{patient: &n, procedureID: "p", sourcePlanDate: day.Format("2006-01-02")}
	if !previewSegmentFixedEligible(day, plans, catalog, []timeSlot{fixed}) {
		t.Fatal("ordinary fixed procedure must be eligible")
	}
	plans[0].Severity = "high"
	plans[0].ProcedurePrerequisites = map[string]string{"target": "p"}
	if previewSegmentFixedEligible(day, plans, catalog, []timeSlot{fixed}) {
		t.Fatal("linked fixed preparation must use fallback")
	}
	plans[0].ProcedurePrerequisites = map[string]string{"p": "prep"}
	if previewSegmentFixedEligible(day, plans, catalog, []timeSlot{fixed}) {
		t.Fatal("linked fixed target must use fallback")
	}
}

func TestAdaptivePreviewLinkedFixedMatching(t *testing.T) {
	day, plans, catalog, _ := previewTestInput()
	p := &plans[0]
	p.Severity = "high"
	p.ProcedurePrerequisites = map[string]string{"target2": "p"}
	p.ProcedurePrerequisiteAlternatives = map[string][]string{"target1": {"p", "prep2"}}
	catalog["p"] = procedure{ID: "p", IsRelaxing: true}
	catalog["prep2"] = procedure{ID: "prep2", IsRelaxing: true}
	catalog["target1"] = procedure{ID: "target1"}
	catalog["target2"] = procedure{ID: "target2"}
	n := p.PatientNumber
	slot := func(pid string, hour int) timeSlot {
		return timeSlot{patient: &n, procedureID: pid, start: day.Add(time.Duration(hour) * time.Hour), end: day.Add(time.Duration(hour)*time.Hour + 30*time.Minute)}
	}
	complete := []timeSlot{slot("p", 9), slot("prep2", 10), slot("target1", 11), slot("target2", 12)}
	if !previewSegmentFixedTrialEligible(day, plans, catalog, complete, true) {
		t.Fatal("injective alternative matching must accept complete fixed pairs")
	}
	if previewSegmentFixedTrialEligible(day, plans, catalog, []timeSlot{complete[0], complete[2], complete[3]}, true) {
		t.Fatal("cannot share one protected preparation")
	}
	if previewSegmentFixedTrialEligible(day, plans, catalog, []timeSlot{slot("p", 13), complete[3]}, true) {
		t.Fatal("late preparation must not satisfy a protected target")
	}
	if previewSegmentFixedTrialEligible(day, plans, catalog, complete[2:], true) {
		t.Fatal("missing preparation must be rejected")
	}
}

func TestAdaptivePreviewFixedComfortIncludesProtected(t *testing.T) {
	day, plans, catalog, _ := previewTestInput()
	n := plans[0].PatientNumber
	fixed := []timeSlot{{patient: &n, procedureID: "p", start: day.Add(9*time.Hour + 5*time.Minute), end: day.Add(9*time.Hour + 35*time.Minute)}}
	makeRow := func(minutes int) appointment {
		at := day.Add(time.Duration(minutes) * time.Minute)
		return appointment{PatientNumber: &n, ProcedureID: "p", StartAt: at.Format("2006-01-02T15:04"), EndAt: at.Add(30 * time.Minute).Format("2006-01-02T15:04")}
	}
	old, next, err := cpFixedComfortCompare(day, plans, catalog, fixed, []appointment{makeRow(660)}, []appointment{makeRow(580)})
	if err != nil || old != 85 || next != 5 {
		t.Fatalf("fixed gap %d -> %d, %v", old, next, err)
	}
	if _, _, err := cpFixedComfortCompare(day, plans, catalog, fixed, []appointment{makeRow(580)}, []appointment{makeRow(660)}); err == nil {
		t.Fatal("must reject increased patient-day waiting")
	}
}
