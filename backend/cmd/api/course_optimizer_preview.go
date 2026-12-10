package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"time"
)

// The preview has a 30-second HTTP write timeout. Keep room for the
// database snapshot, optional appointments and the final Go audit.
const adaptivePreviewBudget = 20 * time.Second

type coursePreviewOptimizer func(context.Context, time.Time, []patientPlan, map[string]procedure, settings, []timeSlot, map[int]map[string]bool) (scheduleResponse, error)

func configuredCoursePreviewOptimizer(mode string) (coursePreviewOptimizer, error) {
	switch mode {
	case "":
		return nil, nil
	case "adaptive-cp-sat":
		return createAdaptiveCoursePreview, nil
	default:
		return nil, fmt.Errorf("invalid CLINIC_COURSE_PREVIEW_OPTIMIZER")
	}
}

// These performance options apply only to the explicitly selected
// experimental preview. The ordinary CP-SAT optimizer and the normal
// generation path retain their existing solver configuration.
func previewCompactModelOptions(total int, phase, script string) map[string]string {
	if script != "cpsat_compact.py" {
		return nil
	}
	opts := map[string]string{}
	if os.Getenv("CLINIC_CP_PREVIEW_SPARSE_FROZEN") != "0" &&
		(phase == "room-target" || phase == "patient-dates" ||
			phase == "room-fixed" || phase == "room-times" || phase == "near-full-patient" || phase == "near-full-linked" || phase == "near-full-room") {
		opts["CLINIC_CP_SEARCH_SPARSE_FROZEN"] = "1"
	}
	if os.Getenv("CLINIC_CP_PREVIEW_FAST_PRESOLVE") != "0" &&
		phase != "exact" && phase != "quality-times" && total >= 1000 {
		opts["CLINIC_CP_SEARCH_FAST_PRESOLVE"] = "1"
	}
	return opts
}

// Search policy is enabled only inside the explicitly selected adaptive
// preview coordinator. Benchmark runs can disable each policy independently
// to compare identical inputs against the previous v15 configuration.
func previewCardinalityFocus(total int) bool {
	return total >= 2000 && os.Getenv("CLINIC_CP_PREVIEW_CARDINALITY_FOCUS") != "0"
}

func previewGreedyFairnessEnabled() bool {
	return os.Getenv("CLINIC_CP_PREVIEW_FAIR_GREEDY") != "0"
}

// A strict neighborhood can waste the remaining window when many mandatory
// sessions are still missing. Limit the opt-in cutoff to large courses whose
// incumbent is already within 3% of the independently audited room bound.
// This percentage is a search heuristic, never a proof of optimality.
func previewStrictNeighborEligible(total, placed, upper int) bool {
	return total >= 2000 && upper > 0 && placed < upper &&
		int64(upper-placed)*100 <= int64(upper)*3 &&
		os.Getenv("CLINIC_CP_PREVIEW_STRICT_NEIGHBOR") == "1"
}

// Optional medium-course search replaces otherwise secondary comfort time
// with one more count-focused room neighborhood when demand is still unmet.
func previewMediumLastChance(total, placed, upper int) bool {
	return total >= 1000 && total < 2000 && placed < upper &&
		os.Getenv("CLINIC_CP_PREVIEW_MEDIUM_LAST_CHANCE") == "1"
}

// Keep the unmeasured comfort-after-fairness experiment opt-in. Only use
// otherwise unused time after the cardinality and fairness searches.
func previewComfortSeconds(cardinalityFocus bool, placed, upper int, left time.Duration) int {
	if cardinalityFocus && placed < upper {
		if os.Getenv("CLINIC_CP_PREVIEW_COMFORT_AFTER_FAIRNESS") == "1" && left > 2700*time.Millisecond {
			return 1
		}
		return 0
	}
	if left > 2*time.Second {
		return 2
	}
	return 0
}

// Only called after a complete incumbent exists. Keep the existing final
// audit reserve and allow fractional quality budgets when time is tight.
func previewFinalQualityBudget(left time.Duration) time.Duration {
	available := min(4*time.Second, left-900*time.Millisecond)
	if available < 600*time.Millisecond {
		return 0
	}
	return available
}

// The extra budget is opt-in and only available beyond the normal preview
// deadline. Reserve time for subprocess startup, model build and final audit.
func previewExtraCountSeconds(budget, left time.Duration) int {
	return previewTrialExtraCountSeconds(budget > adaptivePreviewBudget, left)
}

func previewTrialExtraCountSeconds(enabled bool, left time.Duration) int {
	if !enabled || os.Getenv("CLINIC_CP_PREVIEW_EXTRA_COUNT") != "1" || left < 3500*time.Millisecond {
		return 0
	}
	return min(3, int((left-1500*time.Millisecond)/time.Second))
}

type previewRoomBound struct {
	Room           string `json:"room"`
	Demand         int    `json:"demand"`
	Status         string `json:"status"`
	Maximum        *int   `json:"maximum"`
	ProvenShortage *int   `json:"provenShortage"`
}

type previewSearchStats struct {
	FallbackPlaced           int                 `json:"fallbackPlaced"`
	FallbackSeconds          float64             `json:"fallbackSeconds"`
	GoImprovedPlaced         int                 `json:"goImprovedPlaced"`
	GoImproveSeconds         float64             `json:"goImproveSeconds"`
	FirstPlaced              int                 `json:"firstPlaced"`
	FirstSeconds             float64             `json:"firstSeconds"`
	Upper                    int                 `json:"upper"`
	SolverCalls              int                 `json:"solverCalls"`
	SolverResponses          int                 `json:"solverResponses"`
	RoomBoundCalls           int                 `json:"roomBoundCalls"`
	RoomBoundRows            int                 `json:"roomBoundRows"`
	RefinementAttempts       int                 `json:"refinementAttempts"`
	RefinementImproved       int                 `json:"refinementImproved"`
	RefinementBudgetReserved bool                `json:"refinementBudgetReserved"`
	RefinementScore          int                 `json:"refinementScore"`
	RefinementReason         string              `json:"refinementReason,omitempty"`
	Phases                   []previewPhaseStats `json:"phases,omitempty"`
}

type previewPhaseStats struct {
	Name                string                   `json:"name"`
	Seconds             float64                  `json:"seconds"`
	Status              string                   `json:"status"`
	Placed              int                      `json:"placed"`
	ModelSeconds        float64                  `json:"modelSeconds"`
	SolveSeconds        float64                  `json:"solveSeconds"`
	OldGapMinutes       int                      `json:"oldGapMinutes,omitempty"`
	NewGapMinutes       int                      `json:"newGapMinutes,omitempty"`
	CheckpointRecovered bool                     `json:"checkpointRecovered,omitempty"`
	SegmentMemory       []segmentMemorySample    `json:"segmentMemory,omitempty"`
	SegmentTrace        []segmentTraceSample     `json:"segmentTrace,omitempty"`
	SegmentMerge        *segmentMergeStats       `json:"segmentMerge,omitempty"`
	SegmentLinks        *segmentLinkStats        `json:"segmentLinks,omitempty"`
	SegmentFrequency    *segmentFrequencyStats   `json:"segmentFrequency,omitempty"`
	SegmentPortfolio    []segmentPortfolioSample `json:"segmentPortfolio,omitempty"`
	SearchPhase         string                   `json:"searchPhase,omitempty"`
	GridUpper           *float64                 `json:"gridUpper,omitempty"`
}

func previewCourseScope(day time.Time, plans []patientPlan, occupied []timeSlot) (fixed, minuteAligned bool) {
	course := day.Format("2006-01-02")
	if len(plans) > 0 && plans[0].CourseKey != "" {
		course = plans[0].CourseKey
	}
	patients := map[int]bool{}
	for _, p := range plans {
		patients[p.PatientNumber] = true
	}
	minuteAligned = true
	for _, s := range occupied {
		if s.start.Second() != 0 || s.start.Nanosecond() != 0 || s.end.Second() != 0 || s.end.Nanosecond() != 0 {
			minuteAligned = false
		}
		if s.patient != nil && patients[*s.patient] && (s.sourcePlanDate == "" || s.sourcePlanDate == course) {
			fixed = true
		}
	}
	return
}

// Fixed sessions outside prerequisite chains can be modeled as immutable
// occupancy and residual rolling-frequency capacity. Linked protected pairs
// still use the existing path until their matching is modeled explicitly.
func previewSegmentFixedEligible(day time.Time, plans []patientPlan, catalog map[string]procedure, occupied []timeSlot) bool {
	return previewSegmentFixedTrialEligible(day, plans, catalog, occupied, false)
}

// Protected targets must have their own earlier protected preparation.
// Generated sessions continue to match only generated preparations.
// The original full-plan protected audit remains required upstream.
func previewSegmentFixedTrialEligible(day time.Time, plans []patientPlan, catalog map[string]procedure, occupied []timeSlot, linked bool) bool {
	course := day.Format("2006-01-02")
	if len(plans) > 0 && plans[0].CourseKey != "" {
		course = plans[0].CourseKey
	}
	byPatient := map[int]patientPlan{}
	fixedSessions := map[int][]courseSession{}
	for _, p := range plans {
		byPatient[p.PatientNumber] = p
	}
	for _, s := range occupied {
		if s.patient == nil || (s.sourcePlanDate != "" && s.sourcePlanDate != course) {
			continue
		}
		p, ok := byPatient[*s.patient]
		if !ok {
			continue
		}
		if _, known := catalog[s.procedureID]; !known {
			return false
		}
		if linked {
			if s.start.IsZero() || !s.end.After(s.start) || !sameCalendarDate(s.start, s.end) {
				return false
			}
			fixedSessions[p.PatientNumber] = append(fixedSessions[p.PatientNumber], courseSession{
				id: strconv.Itoa(len(fixedSessions[p.PatientNumber])), procedureID: s.procedureID,
				start: s.start, end: s.end, optional: catalog[s.procedureID].IsOptional,
			})
			continue
		}
		for target, choices := range prerequisiteChoices(p) {
			if target == s.procedureID {
				return false
			}
			for _, prep := range choices {
				if prep == s.procedureID {
					return false
				}
			}
		}
	}
	if linked {
		for n, sessions := range fixedSessions {
			rules := map[string]courseProcedureRule{}
			p := byPatient[n]
			if p.Severity != "high" {
				continue
			}
			for id, prep := range p.ProcedurePrerequisites {
				rules[id] = courseProcedureRule{prerequisite: prep, alternatives: p.ProcedurePrerequisiteAlternatives[id]}
			}
			for id, choices := range p.ProcedurePrerequisiteAlternatives {
				rules[id] = courseProcedureRule{prerequisite: p.ProcedurePrerequisites[id], alternatives: choices}
			}
			if _, err := matchCoursePrerequisites(n, rules, sessions); err != nil {
				return false
			}
		}
	}
	return true
}

// A bounded relative deficit makes completion search available on larger
// courses without sending substantially incomplete schedules to this phase.
func previewNearFullLimit(total int, mode string) int {
	if mode == "3" {
		return max(3, min(12, total/50))
	}
	return 3
}

func previewTimeUnit(plans []patientPlan, catalog map[string]procedure, cfg settings) int {
	step := cfg.TimeStepMinutes
	if step <= 0 {
		step = 10
	}
	if step%10 != 0 {
		return 1
	}
	for _, p := range plans {
		for _, id := range p.ProcedureIDs {
			proc := catalog[id]
			if (proc.DurationMinutes+proc.PreparationMinutes)%10 != 0 {
				return 1
			}
		}
	}
	return 10
}

// Encode Go's exact room equivalence classes as opaque ASCII identifiers.
// Python's Unicode casefold must not merge distinct Go rooms (e.g. ß and ss).
// The empty room still means an appointment without a room resource.
func previewRoomID(room string) string {
	key := roomKey(room)
	if key == "" {
		return ""
	}
	return "r" + hex.EncodeToString([]byte(key))
}

func previewOptimizerPayload(input optimizerPayload) optimizerPayload {
	catalog := make(map[string]procedure, len(input.Procedures))
	for id, proc := range input.Procedures {
		proc.Room = previewRoomID(proc.Room)
		catalog[id] = proc
	}
	input.Procedures = catalog
	input.Occupied = append([]optimizerBusySlot(nil), input.Occupied...)
	for i := range input.Occupied {
		input.Occupied[i].Room = previewRoomID(input.Occupied[i].Room)
	}
	input.Settings.WorkWeek = input.Settings.week()
	return input
}

// Only use the relaxation as a stopping bound for compatible admissions
// and minute-aligned occupancy. Fixed sessions are excluded.
func previewRoomBoundEligible(day time.Time, plans []patientPlan, catalog map[string]procedure, cfg settings, occupied []timeSlot) bool {
	fixed, aligned := previewCourseScope(day, plans, occupied)
	if fixed || !aligned || !validWorkWeek(cfg.week()) {
		return false
	}
	course := day.Format("2006-01-02")
	if len(plans) > 0 && plans[0].CourseKey != "" {
		course = plans[0].CourseKey
	}
	seen := map[int]bool{}
	horizon := 0
	for _, p := range plans {
		if seen[p.PatientNumber] || p.StartOffset < 0 || p.StayDays < 1 || p.StartOffset+p.StayDays > 365 ||
			(p.CourseKey != "" && p.CourseKey != course) {
			return false
		}
		seen[p.PatientNumber] = true
		a := day.AddDate(0, 0, p.StartOffset)
		z := a.AddDate(0, 0, p.StayDays-1)
		if (p.ArrivalDate != "" && p.ArrivalDate != a.Format("2006-01-02")) ||
			(p.DepartureDate != "" && p.DepartureDate != z.Format("2006-01-02")) {
			return false
		}
		horizon = max(horizon, p.StartOffset+p.StayDays)
		ids := map[string]bool{}
		for _, id := range p.ProcedureIDs {
			v, ok := catalog[id]
			if !ok || ids[id] || v.IsOptional || p.ProcedureCounts[id] <= 0 ||
				v.DurationMinutes+v.PreparationMinutes <= 0 || v.MinIntervalDays < 1 ||
				v.DefaultWeeklyCount < 1 || v.DefaultWeeklyCount > 7 {
				return false
			}
			ids[id] = true
		}
	}
	// Wall-clock minute arithmetic is not a capacity proof over a DST day.
	for d := 0; d < horizon; d++ {
		a := day.AddDate(0, 0, d)
		if a.AddDate(0, 0, 1).Sub(a) != 24*time.Hour {
			return false
		}
	}
	for _, s := range occupied {
		if !s.start.Before(s.end) {
			return false
		}
	}
	return true
}

func previewFairnessEligible(day time.Time, plans []patientPlan, catalog map[string]procedure,
	cfg settings, occupied []timeSlot, unit int) bool {
	if unit < 1 || !previewRoomBoundEligible(day, plans, catalog, cfg, occupied) {
		return false
	}
	for _, plan := range plans {
		if len(plan.ProcedurePrerequisiteOverrides) > 0 || len(plan.ProcedurePrerequisiteAlternatives) > 0 {
			return false
		}
		for _, id := range plan.ProcedureIDs {
			proc, ok := catalog[id]
			if !ok || proc.IsOptional || (proc.DurationMinutes+proc.PreparationMinutes)%unit != 0 {
				return false
			}
		}
	}
	return true
}

func previewRoomCaps(plans []patientPlan, catalog map[string]procedure, bounds []previewRoomBound) (int, map[string]int, error) {
	demand := map[string]int{}
	total := mandatoryDemand(plans, catalog)
	for _, p := range plans {
		for _, id := range p.ProcedureIDs {
			if key := previewRoomID(catalog[id].Room); key != "" {
				demand[key] += p.ProcedureCounts[id]
			}
		}
	}
	seen := map[string]bool{}
	caps := map[string]int{}
	upper := total
	for _, b := range bounds {
		key := b.Room
		if key == "" || seen[key] || demand[key] != b.Demand || b.Demand <= 0 {
			return total, nil, fmt.Errorf("invalid preview room diagnostic")
		}
		seen[key] = true
		if b.Status != "OPTIMAL" {
			continue
		}
		if b.Maximum == nil || b.ProvenShortage == nil || *b.Maximum < 0 || *b.Maximum > b.Demand ||
			*b.ProvenShortage != b.Demand-*b.Maximum {
			return total, nil, fmt.Errorf("invalid preview room maximum")
		}
		caps[key] = *b.Maximum
		upper -= *b.ProvenShortage
	}
	return upper, caps, nil
}

func previewCapsCompatible(result scheduleResponse, caps map[string]int) bool {
	counts := map[string]int{}
	for _, a := range result.Appointments {
		key := previewRoomID(a.Room)
		counts[key]++
		if limit, ok := caps[key]; ok && counts[key] > limit {
			return false
		}
	}
	return true
}

// Choose rooms by remaining possible assignments, not the already proven
// shortage. The selection is only a search heuristic.
func previewTargetRooms(plans []patientPlan, catalog map[string]procedure, best scheduleResponse, caps map[string]int, round int) []string {
	demand := map[string]int{}
	for _, p := range plans {
		for _, id := range p.ProcedureIDs {
			if r := previewRoomID(catalog[id].Room); r != "" {
				demand[r] += p.ProcedureCounts[id]
			}
		}
	}
	for r, n := range caps {
		demand[r] = n
	}
	for _, a := range best.Appointments {
		demand[previewRoomID(a.Room)]--
	}
	rooms := []string{}
	for r, n := range demand {
		if r != "" && n > 0 {
			rooms = append(rooms, r)
		}
	}
	sort.Slice(rooms, func(i, j int) bool {
		if demand[rooms[i]] != demand[rooms[j]] {
			return demand[rooms[i]] > demand[rooms[j]]
		}
		return rooms[i] < rooms[j]
	})
	if len(rooms) == 0 {
		return nil
	}
	at := round % len(rooms)
	return rooms[at : at+1]
}

func previewWorstRatio(plans []patientPlan, catalog map[string]procedure, result scheduleResponse) (int, int) {
	counts := map[int]int{}
	for _, a := range result.Appointments {
		if a.PatientNumber != nil {
			counts[*a.PatientNumber]++
		}
	}
	n, d := 1, 1
	for _, p := range plans {
		demand := mandatoryDemand([]patientPlan{p}, catalog)
		if demand > 0 && counts[p.PatientNumber]*d < n*demand {
			n, d = counts[p.PatientNumber], demand
		}
	}
	return n, d
}

// Experiment only. Count precedes all fairness comparisons. The secondary
// objective is patient coverage, followed by worst residual patient ratio.
func previewPartialFairer(plans []patientPlan, catalog map[string]procedure, candidate, best scheduleResponse) bool {
	if candidate.ScheduledCount != best.ScheduledCount {
		return candidate.ScheduledCount > best.ScheduledCount
	}
	coverage := func(r scheduleResponse) int {
		seen := map[int]bool{}
		for _, a := range r.Appointments {
			if a.PatientNumber != nil {
				seen[*a.PatientNumber] = true
			}
		}
		return len(seen)
	}
	n, d := previewWorstRatio(plans, catalog, candidate)
	oldN, oldD := previewWorstRatio(plans, catalog, best)
	return coverage(candidate) > coverage(best) ||
		(coverage(candidate) == coverage(best) && n*oldD > oldN*d)
}

func previewSegmentMaxPartialEnabled(shortTrial bool) bool {
	portfolio := os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_PORTFOLIO")
	workerCount := os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_WORKERS")
	releaseMode := (portfolio == "release" || portfolio == "release-quick" || portfolio == "release-lp" || portfolio == "combined") &&
		os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_RELEASE_ROUND") == "1" &&
		workerCount == "4" && os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_ADAPTIVE_WORKERS") != "1"
	adaptiveMode := portfolio == "off" &&
		os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_RELEASE_ROUND") != "1" &&
		workerCount == "4" && os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_ADAPTIVE_WORKERS") == "1"
	reducedWorkerMode := portfolio == "off" &&
		os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_RELEASE_ROUND") != "1" &&
		workerCount == "3" && os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_ADAPTIVE_WORKERS") != "1"
	return shortTrial &&
		os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_MAX_PARTIAL") == "1" &&
		os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_DATE_TIME") == "1" &&
		(releaseMode || adaptiveMode || reducedWorkerMode) &&
		os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_MEMORY") == "2" &&
		os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_REUSE") == "2" &&
		os.Getenv("CLINIC_CP_PREVIEW_HYBRID_EXACT") != "1" &&
		os.Getenv("CLINIC_CP_PREVIEW_HYBRID_EXACT") != "2"
}

// An unfinished valid schedule may benefit from an input-derived repair.
// Keep it opt-in and short-trial only; no fixed case sizes or patient IDs.
func previewWindowRepairEnabled(shortTrial bool, placed, upper int) bool {
	return shortTrial && os.Getenv("CLINIC_CP_PREVIEW_WINDOW_REPAIR") == "1" &&
		placed > 0 && placed < upper
}

// Permit explicitly protected, unlinked course sessions only in the same
// guarded offline short-trial that already supports fixed segment search.
// Protected slots remain in occupied and are never a generated appointment.
// The Python repair rejects ambiguous fixed rows and the independent Go
// validator audits the reconstructed schedule before accept().
func previewWindowRepairScopeSupported(day time.Time, plans []patientPlan, catalog map[string]procedure, cfg settings, occupied []timeSlot, fixed, segmentFixed bool) bool {
	if fixed {
		return segmentFixed && previewSegmentFixedTrialEligible(day, plans, catalog, occupied, false)
	}
	return previewRoomBoundEligible(day, plans, catalog, cfg, occupied)
}

// Prefer the local repair only when there is a small residual shortage.
// With a large search gap the unrestricted CP-SAT solve needs its time;
// patient-window repair cannot reliably replace that global exploration.
// The input-derived bound is used for search scheduling, never as a proof.
func previewWindowRepairNearBound(placed, upper int) bool {
	if placed <= 0 || placed >= upper {
		return false
	}
	gap := upper - placed
	return gap <= 2 || 100*int64(gap) <= 3*int64(upper)
}

// Leave a bounded part of the same 20-second request for the independent
// incumbent repair. The exact solve remains the default allocation and the
// reserve is used only for an explicitly enabled, eligible partial search.
func previewWindowRepairExactSeconds(seconds int, remaining time.Duration, eligible bool) int {
	if !eligible || remaining <= 8*time.Second {
		return seconds
	}
	// A child can consume ~1s for process startup / validation in addition to
	// its CP-SAT solve. Reserve five seconds of the *remaining* request time;
	// never extend the original budget, and never starve the first exact solve.
	return min(seconds, max(2, int((remaining-5*time.Second)/time.Second)))
}

func createAdaptiveCoursePreview(ctx context.Context, day time.Time, plans []patientPlan, catalog map[string]procedure, cfg settings, occupied []timeSlot, absences map[int]map[string]bool) (scheduleResponse, error) {
	result, _, err := adaptiveCoursePreview(ctx, day, plans, catalog, cfg, occupied, absences, adaptivePreviewBudget)
	return result, err
}

func adaptiveCoursePreview(parent context.Context, day time.Time, plans []patientPlan, catalog map[string]procedure, cfg settings, occupied []timeSlot, absences map[int]map[string]bool, budget time.Duration) (scheduleResponse, previewSearchStats, error) {
	return adaptiveCoursePreviewTrial(parent, day, plans, catalog, cfg, occupied, absences, budget, false)
}

// Short experimental mode is passed explicitly by the offline benchmark.
// Production and other callers cannot enable it through environment flags.
func adaptiveCoursePreviewTrial(parent context.Context, day time.Time, plans []patientPlan, catalog map[string]procedure, cfg settings, occupied []timeSlot, absences map[int]map[string]bool, budget time.Duration, shortTrial bool) (scheduleResponse, previewSearchStats, error) {
	experimentalBudget := budget > adaptivePreviewBudget || shortTrial
	started := time.Now()
	ctx, cancel := context.WithTimeout(parent, budget)
	defer cancel()
	total := mandatoryDemand(plans, catalog)
	stats := previewSearchStats{Upper: total}
	upper := total
	caps := map[string]int{}
	best := scheduleResponse{}
	have := false
	partialExperiment := previewSegmentMaxPartialEnabled(shortTrial)
	accept := func(candidate scheduleResponse, err error) bool {
		if err != nil || validateGeneratedCourse(day, plans, catalog, cfg, occupied, absences, candidate) != nil {
			return false
		}
		if candidate.ScheduledCount > upper || !previewCapsCompatible(candidate, caps) {
			// An independently valid witness always takes precedence over a
			// diagnostic. Discard a contradicted search bound.
			upper = total
			caps = map[string]int{}
		}
		if !have || candidate.ScheduledCount > best.ScheduledCount ||
			(partialExperiment && candidate.ScheduledCount < total &&
				previewPartialFairer(plans, catalog, candidate, best)) {
			best = candidate
			have = true
			return true
		}
		return false
	}
	for _, p := range plans {
		if err := validateCoursePrerequisites(p, catalog); err != nil {
			return best, stats, err
		}
	}
	// Obtain a concrete audited fallback before spending the rest of the
	// deadline on Python. A full valid schedule already attains demand.
	// Large courses can spend several seconds building a complete Go
	// incumbent. Starving this phase forces CP-SAT to start from scratch.
	fastBudget := min(11*time.Second, max(2*time.Second, time.Duration(total)*4*time.Millisecond))
	fastBudget = min(fastBudget, budget*3/5)
	fastCtx, stop := context.WithTimeout(ctx, fastBudget)
	candidate, err := createCourseScheduleFastAttempt(fastCtx, day, plans, catalog, cfg, occupied, absences, nil)
	stop()
	if err == context.DeadlineExceeded && len(candidate.Appointments) > 0 {
		// Fast search emits completed patient schedules before it finalizes
		// its aggregate counts. Recount the actual rows; never accept a
		// truncated or invalid patient graph without the independent audit.
		candidate.ScheduledCount = len(candidate.Appointments)
		candidate.UnscheduledCount = total - candidate.ScheduledCount
		placed := map[int]int{}
		for _, a := range candidate.Appointments {
			if a.PatientNumber != nil {
				placed[*a.PatientNumber]++
			}
		}
		candidate.UnscheduledPatients = []int{}
		for _, p := range plans {
			if placed[p.PatientNumber] < mandatoryDemand([]patientPlan{p}, catalog) {
				candidate.UnscheduledPatients = append(candidate.UnscheduledPatients, p.PatientNumber)
			}
		}
		err = nil
	}
	accept(candidate, err)
	stats.FallbackPlaced = best.ScheduledCount
	stats.FallbackSeconds = time.Since(started).Seconds()
	deadline, _ := ctx.Deadline()
	strictEndgame := experimentalBudget && os.Getenv("CLINIC_CP_PREVIEW_NEAR_FULL") == "4"
	tightDeadline := strictEndgame || shortTrial
	finalComfort := shortTrial &&
		os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_PORTFOLIO") == "release" &&
		os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_RELEASE_ROUND") == "1" &&
		os.Getenv("CLINIC_CP_PREVIEW_DAY_QUALITY") == "1" &&
		os.Getenv("CLINIC_CP_PREVIEW_FINAL_COMFORT") == "1"
	remaining := func() time.Duration {
		left := time.Until(deadline)
		if tightDeadline {
			left -= 500 * time.Millisecond
		}
		return left
	}
	fixed, aligned := previewCourseScope(day, plans, occupied)
	segmentLinkedFixed := os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_LINKED_FIXED") == "1"
	segmentFixed := fixed && os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_FIXED") == "1" &&
		previewSegmentFixedTrialEligible(day, plans, catalog, occupied, segmentLinkedFixed)
	unit := previewTimeUnit(plans, catalog, cfg)
	// Experimental search-budget alternative for large overloaded courses:
	// trade the final waiting-time pass for more cardinality search.
	cardinalityFocus := previewCardinalityFocus(total)
	if aligned && (!have || best.ScheduledCount < total) && remaining() > 8*time.Second && previewRoomBoundEligible(day, plans, catalog, cfg, occupied) {
		stats.RoomBoundCalls++
		var rows []previewRoomBound
		input := courseOptimizerPayload(day, plans, catalog, cfg, occupied, absences, nil)
		roomBoundEnv := map[string]string{"CLINIC_CP_ROOM_BOUND_SECONDS": "2.5"}
		if partialExperiment {
			roomBoundEnv["CLINIC_CP_ROOM_BOUND_PRIORITY"] = "pressure"
		}
		err = runCourseOptimizer(ctx, input, 4*time.Second, &optimizerInvocation{script: "cpsat_room_bound.py", env: roomBoundEnv, canonicalRooms: true}, &rows)
		if err == nil {
			bound, c, e := previewRoomCaps(plans, catalog, rows)
			if e == nil && (!have || (bound >= best.ScheduledCount && previewCapsCompatible(best, c))) {
				upper, caps = bound, c
				stats.RoomBoundRows = len(c)
			}
		}
	}
	// The global Go search is particularly effective when the fast
	// patient-ordered heuristic encounters heavily shared rooms. Give it
	// a short opportunity before spending CP-SAT time on a weak hint.
	if have && best.ScheduledCount < upper && remaining() > 6*time.Second {
		began := time.Now()
		seconds := 3 * time.Second
		if total >= 1000 {
			seconds = 4 * time.Second
		}
		fallbackCtx, finish := context.WithTimeout(ctx, min(seconds, remaining()-5*time.Second))
		c, e := createCourseScheduleGlobal(fallbackCtx, day, plans, catalog, cfg, occupied, absences, best)
		finish()
		if e == context.DeadlineExceeded {
			e = nil
		}
		accept(c, e)
		stats.GoImproveSeconds = time.Since(began).Seconds()
	}
	stats.GoImprovedPlaced = best.ScheduledCount
	refinementSignals := previewRefinementComplexity(day, plans, catalog, cfg, absences, best)
	refinementReserved := previewAdaptiveRefinementEnabled(shortTrial) && have &&
		best.ScheduledCount < upper && len(best.Appointments) > 0 && refinementSignals.Eligible &&
		previewWindowRepairScopeSupported(day, plans, catalog, cfg, occupied, fixed, segmentFixed)
	stats.RefinementBudgetReserved = refinementReserved
	run := func(phase string, seconds int, seed int, packing bool, targets []string, script string, extras map[string]string) (scheduleResponse, error) {
		if ctx.Err() != nil || remaining() < time.Second {
			return scheduleResponse{}, context.DeadlineExceeded
		}
		qualityBudget := time.Duration(0)
		if finalComfort && phase == "quality-times" && best.ScheduledCount == total && upper == total {
			qualityBudget = previewFinalQualityBudget(remaining())
			if qualityBudget == 0 {
				return scheduleResponse{}, context.DeadlineExceeded
			}
			seconds = int((qualityBudget + time.Second - 1) / time.Second)
		} else if tightDeadline {
			seconds = min(seconds, int((remaining()-900*time.Millisecond)/time.Second))
			if seconds < 1 {
				return scheduleResponse{}, context.DeadlineExceeded
			}
		}
		workers := "2"
		if total >= 1000 {
			workers = "4"
		}
		opts := map[string]string{
			"CLINIC_CP_SECONDS": strconv.Itoa(seconds), "CLINIC_CP_WORKERS": workers,
			"CLINIC_CP_TIME_UNIT_MINUTES": strconv.Itoa(unit), "CLINIC_CP_SEARCH_SEED": strconv.Itoa(seed),
			"CLINIC_CP_SEARCH_FULL_ONLY": "0", "CLINIC_CP_SEARCH_MAX_ONLY": "1",
		}
		if script == "cpsat_preview_repair.py" {
			// An isolated whole-patient re-solve may require all four allowed
			// workers even when the course has fewer than 1000 appointments.
			opts["CLINIC_CP_WORKERS"] = "4"
			if shortTrial && os.Getenv("CLINIC_CP_PREVIEW_REPAIR_NEIGHBORS") == "1" {
				// Experimental, input-derived room co-owner and short-window
				// scopes. The parent still independently audits every candidate.
				opts["CLINIC_CP_PREVIEW_REPAIR_NEIGHBORS"] = "1"
			}
		}
		if packing {
			opts["CLINIC_CP_SEARCH_PACKING"] = "1"
		}
		if phase == "exact" {
			opts["CLINIC_CP_SEARCH_FULL_ONLY"] = "1"
			opts["CLINIC_CP_SEARCH_MAX_ONLY"] = "0"
		} else if phase != "hinted" && phase != "partial-exact" && script != "cpsat_preview_repair.py" {
			opts["CLINIC_CP_SEARCH_NEIGHBORHOOD"] = phase
		}
		for key, value := range previewCompactModelOptions(total, phase, script) {
			opts[key] = value
		}
		if phase == "room-target" && script == "cpsat_compact.py" &&
			previewStrictNeighborEligible(total, best.ScheduledCount, upper) {
			opts["CLINIC_CP_SEARCH_STRICT_IMPROVE"] = "1"
		}
		if len(caps) > 0 && (script == "cpsat_compact.py" || script == "cpsat_preview_repair.py") && phase != "quality-times" && (upper < total || phase == "partial-exact") {
			raw, _ := json.Marshal(caps)
			opts["CLINIC_CP_SEARCH_CACHED_ROOM_CAPS"] = string(raw)
		}
		if len(targets) > 0 {
			raw, _ := json.Marshal(targets)
			opts["CLINIC_CP_SEARCH_TARGET_ROOMS"] = string(raw)
		}
		for k, v := range extras {
			opts[k] = v
		}
		if qualityBudget > 0 {
			opts["CLINIC_CP_SECONDS"] = strconv.FormatFloat(qualityBudget.Seconds(), 'f', 3, 64)
		}
		if script == "cpsat_preview_repair.py" {
			// Reserve time for JSON output, independent validation and the
			// subprocess startup. Python's own budget starts after import.
			childDeadline := time.Now().Add(time.Duration(seconds+2) * time.Second)
			if deadline.Before(childDeadline) {
				childDeadline = deadline
			}
			opts["CLINIC_CP_PREVIEW_REPAIR_DEADLINE_MS"] = strconv.FormatInt(childDeadline.Add(-900*time.Millisecond).UnixMilli(), 10)
		}
		// A short post-fairness quality pass must leave time for the final
		// independent Go audit even if Python cannot return an incumbent.
		trialTimeout := time.Duration(seconds+2) * time.Second
		if tightDeadline {
			trialTimeout = min(trialTimeout, remaining())
		}
		if phase == "quality-times" && cardinalityFocus && best.ScheduledCount < upper {
			trialTimeout = min(trialTimeout, remaining()-500*time.Millisecond)
		}
		stats.SolverCalls++
		began := time.Now()
		var info optimizerResult
		candidate, err := createCourseScheduleCPTrialWithOptions(ctx, day, plans, catalog, cfg, occupied, absences, best.Appointments, trialTimeout, &info, &optimizerInvocation{script: script, env: opts, canonicalRooms: true})
		status := "rejected"
		if err == nil {
			stats.SolverResponses++
			status = info.OptimizerStatus
		} else if ctx.Err() != nil {
			status = "deadline"
		}
		stats.Phases = append(stats.Phases, previewPhaseStats{Name: phase, Seconds: time.Since(began).Seconds(), Status: status, Placed: candidate.ScheduledCount, ModelSeconds: info.ModelSeconds, SolveSeconds: info.SolveSeconds, CheckpointRecovered: err == nil && info.SearchPhase == "segment-checkpoint", SegmentMemory: info.SegmentMemory, SegmentTrace: info.SegmentTrace, SegmentMerge: info.SegmentMerge, SegmentLinks: info.SegmentLinks, SegmentFrequency: info.SegmentFrequency, SegmentPortfolio: info.SegmentPortfolio})
		if phase == "partial-exact" {
			p := &stats.Phases[len(stats.Phases)-1]
			p.SearchPhase = info.SearchPhase
			if err == nil {
				p.GridUpper = &info.BestObjectiveBound
			}
		}
		return candidate, err
	}
	proof := ""
	if !have || best.ScheduledCount < total {
		proof = courseCapacityProof(day, plans, catalog, cfg, absences)
	}
	fixedNearFull := false
	nearFullMode := os.Getenv("CLINIC_CP_PREVIEW_NEAR_FULL")
	partialEligible := partialExperiment && (!fixed || segmentFixed)
	worstN, _ := previewWorstRatio(plans, catalog, best)
	partialSearch := partialEligible && (upper < total || proof != "") &&
		(!have || best.ScheduledCount < upper || (best.ScheduledCount > 0 && worstN == 0))
	windowRepairReserved := partialSearch && aligned && have &&
		previewWindowRepairEnabled(shortTrial, best.ScheduledCount, upper) &&
		previewWindowRepairNearBound(best.ScheduledCount, upper) &&
		previewWindowRepairScopeSupported(day, plans, catalog, cfg, occupied, fixed, segmentFixed)
	if aligned && remaining() > 5*time.Second &&
		(((!have || best.ScheduledCount < upper) && upper == total && proof == "") || partialSearch) {
		seconds := 3
		exactCap := max(1, int(budget/time.Second))
		var exactOpts map[string]string
		if experimentalBudget && (!fixed || segmentFixed) && os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_DATE_TIME") == "1" {
			seconds = min(exactCap, int((remaining()-3*time.Second)/time.Second))
			if shortTrial {
				seconds = min(exactCap, int((remaining()-2*time.Second)/time.Second))
				seconds = previewWindowRepairExactSeconds(seconds, remaining(), windowRepairReserved)
			}
			// A separate opt-in experiment: reserve a small endgame window
			// for completion of an audited residual schedule with fixed pairs.
			// Modes 2 and 3 share the same room-derived repair scope; mode 3
			// permits a wider, still input-bounded residual deficit.
			fixedNearFull = !partialSearch && shortTrial && segmentFixed && segmentLinkedFixed &&
				os.Getenv("CLINIC_CP_PREVIEW_FIXED_NEAR_FULL") == "1" &&
				(nearFullMode == "2" || nearFullMode == "3")
			if fixedNearFull {
				seconds = max(1, min(seconds, int((remaining()-5*time.Second)/time.Second)))
			}
			exactOpts = map[string]string{"CLINIC_CP_SEARCH_SEGMENT_DATE_TIME": "1", "CLINIC_CP_WORKERS": "4"}
			// Child environment deliberately strips inherited solver options;
			// only the options selected for this invocation are forwarded.
			if seed := os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_SEED"); seed != "" {
				exactOpts["CLINIC_CP_SEARCH_SEGMENT_SEED"] = seed
			}
			// Independent worker-count experiment; keep the default and the
			// existing hybrid-specific override unchanged.
			if workers := os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_WORKERS"); workers == "2" || workers == "3" {
				exactOpts["CLINIC_CP_WORKERS"] = workers
			}
			if segmentFixed {
				exactOpts["CLINIC_CP_SEARCH_SEGMENT_FIXED"] = "1"
				if segmentLinkedFixed {
					exactOpts["CLINIC_CP_SEARCH_SEGMENT_LINKED_FIXED"] = "1"
				}
			}
			if os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_ACTIVATE") == "1" {
				exactOpts["CLINIC_CP_SEARCH_SEGMENT_ACTIVATE"] = "1"
			}
			if os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_COMPULSORY") == "1" {
				exactOpts["CLINIC_CP_SEARCH_SEGMENT_COMPULSORY"] = "1"
			}
			if reuse := os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_REUSE"); reuse == "1" || reuse == "2" {
				exactOpts["CLINIC_CP_SEARCH_SEGMENT_REUSE"] = reuse
			}
			if memory := os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_MEMORY"); memory == "1" || memory == "2" {
				exactOpts["CLINIC_CP_SEARCH_SEGMENT_MEMORY"] = memory
			}
			if os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_PROFILE") == "1" {
				exactOpts["CLINIC_CP_SEARCH_SEGMENT_PROFILE"] = "1"
			}
			if shortTrial && exactOpts["CLINIC_CP_WORKERS"] == "4" &&
				exactOpts["CLINIC_CP_SEARCH_SEGMENT_MEMORY"] == "2" &&
				os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_MERGE_AMO") == "1" &&
				os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_ADAPTIVE_WORKERS") != "1" &&
				os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_RELEASE_ROUND") != "1" &&
				os.Getenv("CLINIC_CP_PREVIEW_HYBRID_EXACT") != "1" && os.Getenv("CLINIC_CP_PREVIEW_HYBRID_EXACT") != "2" {
				exactOpts["CLINIC_CP_SEARCH_SEGMENT_MERGE_AMO"] = "1"
			}
			if shortTrial && exactOpts["CLINIC_CP_WORKERS"] == "4" &&
				exactOpts["CLINIC_CP_SEARCH_SEGMENT_MEMORY"] == "2" &&
				os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_COMPACT_LINKS") == "1" &&
				os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_MERGE_AMO") != "1" &&
				os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_ADAPTIVE_WORKERS") != "1" &&
				os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_RELEASE_ROUND") != "1" &&
				os.Getenv("CLINIC_CP_PREVIEW_HYBRID_EXACT") != "1" && os.Getenv("CLINIC_CP_PREVIEW_HYBRID_EXACT") != "2" {
				exactOpts["CLINIC_CP_SEARCH_SEGMENT_COMPACT_LINKS"] = "1"
			}
			if shortTrial && exactOpts["CLINIC_CP_WORKERS"] == "4" &&
				exactOpts["CLINIC_CP_SEARCH_SEGMENT_MEMORY"] == "2" &&
				os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_COMPACT_FREQUENCY") == "1" &&
				os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_COMPACT_LINKS") != "1" &&
				os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_MERGE_AMO") != "1" &&
				os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_ADAPTIVE_WORKERS") != "1" &&
				os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_RELEASE_ROUND") != "1" &&
				os.Getenv("CLINIC_CP_PREVIEW_HYBRID_EXACT") != "1" && os.Getenv("CLINIC_CP_PREVIEW_HYBRID_EXACT") != "2" {
				exactOpts["CLINIC_CP_SEARCH_SEGMENT_COMPACT_FREQUENCY"] = "1"
			}
			if mode := os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_PORTFOLIO"); shortTrial && (mode == "control" || mode == "release" || mode == "quick" || mode == "lp-lite" || mode == "release-quick" || mode == "release-lp" || mode == "quick-lp" || mode == "combined") &&
				exactOpts["CLINIC_CP_WORKERS"] == "4" && exactOpts["CLINIC_CP_SEARCH_SEGMENT_MEMORY"] == "2" &&
				os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_COMPACT_LINKS") != "1" &&
				os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_COMPACT_FREQUENCY") != "1" &&
				os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_MERGE_AMO") != "1" &&
				os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_ADAPTIVE_WORKERS") != "1" &&
				(((mode == "combined" || mode == "release" || mode == "release-quick" || mode == "release-lp") && os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_RELEASE_ROUND") == "1" && exactOpts["CLINIC_CP_SEARCH_SEGMENT_REUSE"] == "2") ||
					((mode == "control" || mode == "quick" || mode == "lp-lite" || mode == "quick-lp") && os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_RELEASE_ROUND") != "1")) &&
				os.Getenv("CLINIC_CP_PREVIEW_HYBRID_EXACT") != "1" && os.Getenv("CLINIC_CP_PREVIEW_HYBRID_EXACT") != "2" {
				exactOpts["CLINIC_CP_SEARCH_SEGMENT_PORTFOLIO"] = mode
			}
			if shortTrial && exactOpts["CLINIC_CP_WORKERS"] == "4" &&
				exactOpts["CLINIC_CP_SEARCH_SEGMENT_MEMORY"] == "2" &&
				exactOpts["CLINIC_CP_SEARCH_SEGMENT_REUSE"] == "2" &&
				os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_RELEASE_ROUND") == "1" &&
				os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_ADAPTIVE_WORKERS") != "1" &&
				os.Getenv("CLINIC_CP_PREVIEW_HYBRID_EXACT") != "1" && os.Getenv("CLINIC_CP_PREVIEW_HYBRID_EXACT") != "2" {
				exactOpts["CLINIC_CP_SEARCH_SEGMENT_RELEASE_ROUND"] = "1"
			}
			if shortTrial && exactOpts["CLINIC_CP_WORKERS"] == "4" &&
				exactOpts["CLINIC_CP_SEARCH_SEGMENT_MEMORY"] == "2" &&
				os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_ADAPTIVE_WORKERS") == "1" &&
				os.Getenv("CLINIC_CP_PREVIEW_HYBRID_EXACT") != "1" && os.Getenv("CLINIC_CP_PREVIEW_HYBRID_EXACT") != "2" {
				exactOpts["CLINIC_CP_SEARCH_SEGMENT_ADAPTIVE_WORKERS"] = "1"
			}
			if os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_PARTIAL") == "1" {
				exactOpts["CLINIC_CP_SEARCH_SEGMENT_PARTIAL"] = "1"
				if os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_CHECKPOINT") == "1" {
					exactOpts["CLINIC_CP_SEARCH_SEGMENT_CHECKPOINT"] = "1"
				}
			}
			if hybrid := os.Getenv("CLINIC_CP_PREVIEW_HYBRID_EXACT"); hybrid == "1" || hybrid == "2" {
				exactOpts["CLINIC_CP_SEARCH_HYBRID_EXACT"] = hybrid
				if workers := os.Getenv("CLINIC_CP_PREVIEW_HYBRID_WORKERS"); workers == "2" || workers == "3" {
					exactOpts["CLINIC_CP_WORKERS"] = workers
				}
			}
		} else if budget > adaptivePreviewBudget && (os.Getenv("CLINIC_CP_PREVIEW_EXACT_COVER") == "1" || os.Getenv("CLINIC_CP_PREVIEW_EXACT_GRID") == "1") {
			// In isolated longer-budget diagnostics give the extra time to
			// the same full-feasibility search, not to production requests.
			limit := 20 + int((budget-30*time.Second)/time.Second)
			seconds = min(limit, int((remaining()-3*time.Second)/time.Second))
			seconds = max(3, seconds)
			exactOpts = map[string]string{"CLINIC_CP_SEARCH_EXACT_COVER": "1", "CLINIC_CP_WORKERS": "4"}
			if os.Getenv("CLINIC_CP_PREVIEW_EXACT_GRID") == "1" {
				exactOpts["CLINIC_CP_SEARCH_EXACT_GRID"] = "1"
			}
		}
		phase := "exact"
		if partialSearch {
			phase = "partial-exact"
			exactOpts["CLINIC_CP_SEARCH_SEGMENT_MAX_PARTIAL"] = "1"
			if os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_PARTIAL_TARGET") == "1" {
				exactOpts["CLINIC_CP_SEARCH_SEGMENT_PARTIAL_TARGET"] = "1"
			}
			if os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_PARTIAL_COUNT_TARGET") == "1" {
				exactOpts["CLINIC_CP_SEARCH_SEGMENT_PARTIAL_COUNT_TARGET"] = "1"
				if shortTrial && os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_COUNT_PROBE") == "1" {
					exactOpts["CLINIC_CP_SEARCH_SEGMENT_COUNT_PROBE"] = "1"
					if os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_TRACE") == "1" {
						exactOpts["CLINIC_CP_SEARCH_SEGMENT_TRACE"] = "1"
					}
					if os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_FAIR_TIEBREAK") == "1" {
						exactOpts["CLINIC_CP_SEARCH_SEGMENT_FAIR_TIEBREAK"] = "1"
					}
				}
			}
		}
		if refinementReserved {
			seconds = previewAdaptiveRefinementExactSeconds(seconds, remaining(), true)
		}
		c, e := run(phase, seconds, 1, true, nil, "cpsat_compact.py", exactOpts)
		accept(c, e)
		// If the ordinary full solve returns without an audited schedule
		// while sufficient time remains, try the optional-count model. This
		// is not an inference that full demand was proven impossible.
		if !partialSearch && partialEligible && e != nil && best.ScheduledCount < upper &&
			exactOpts["CLINIC_CP_SEARCH_SEGMENT_DATE_TIME"] == "1" && remaining() > 5*time.Second {
			exactOpts["CLINIC_CP_SEARCH_SEGMENT_MAX_PARTIAL"] = "1"
			if os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_PARTIAL_TARGET") == "1" {
				exactOpts["CLINIC_CP_SEARCH_SEGMENT_PARTIAL_TARGET"] = "1"
			}
			if os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_PARTIAL_COUNT_TARGET") == "1" {
				exactOpts["CLINIC_CP_SEARCH_SEGMENT_PARTIAL_COUNT_TARGET"] = "1"
				if shortTrial && os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_COUNT_PROBE") == "1" {
					exactOpts["CLINIC_CP_SEARCH_SEGMENT_COUNT_PROBE"] = "1"
					if os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_TRACE") == "1" {
						exactOpts["CLINIC_CP_SEARCH_SEGMENT_TRACE"] = "1"
					}
					if os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_FAIR_TIEBREAK") == "1" {
						exactOpts["CLINIC_CP_SEARCH_SEGMENT_FAIR_TIEBREAK"] = "1"
					}
				}
			}
			c, e = run("partial-exact", min(exactCap, int((remaining()-2*time.Second)/time.Second)), 1, true, nil, "cpsat_compact.py", exactOpts)
			accept(c, e)
		}
	}
	// Input-driven whole-patient/window repair is an isolated experiment,
	// not a production/default path. No course-size threshold or case-specific
	// patient numbers: the Python child derives its scope from the incumbent.
	// Historical unrestricted window repair regressed, so keep this opt-in.
	localRepair := aligned && have &&
		previewWindowRepairEnabled(shortTrial, best.ScheduledCount, upper) &&
		previewWindowRepairNearBound(best.ScheduledCount, upper) &&
		previewWindowRepairScopeSupported(day, plans, catalog, cfg, occupied, fixed, segmentFixed)
	nearFull := experimentalBudget && aligned && (!fixed || fixedNearFull) && have && upper == total &&
		best.ScheduledCount < upper && upper-best.ScheduledCount <= previewNearFullLimit(total, nearFullMode) &&
		(nearFullMode == "1" || nearFullMode == "2" || nearFullMode == "3" || nearFullMode == "4") &&
		(!refinementReserved || remaining() > 5*time.Second)
	if nearFull && remaining() > 2700*time.Millisecond {
		phases := []string{"near-full-patient", "near-full-linked"}
		if nearFullMode == "2" || nearFullMode == "3" || nearFullMode == "4" {
			phases = []string{"near-full-room"}
		}
		for _, phase := range phases {
			if best.ScheduledCount == upper || remaining() <= 2700*time.Millisecond {
				break
			}
			seconds := min(2, int((remaining()-1200*time.Millisecond)/time.Second))
			if phase == "near-full-room" {
				seconds = min(5, int((remaining()-1500*time.Millisecond)/time.Second))
				if nearFullMode == "3" && upper-best.ScheduledCount > 3 {
					seconds = min(6, int((remaining()-2200*time.Millisecond)/time.Second))
					if seconds < 1 {
						break
					}
				}
			}
			var repairOpts map[string]string
			if strictEndgame || fixedNearFull {
				seconds = min(seconds, 4)
				repairOpts = map[string]string{"CLINIC_CP_SEARCH_NEAR_FULL_COVER": "1"}
			}
			c, e := run(phase, seconds, 2, true, nil, "cpsat_compact.py", repairOpts)
			accept(c, e)
		}
	} else if localRepair && remaining() > 2700*time.Millisecond {
		// remaining() already subtracts 500ms in short trial; the child has
		// its own additional 900ms deadline reserve for Go validation.
		seconds := int((remaining() - 800*time.Millisecond) / time.Second)
		c, e := run("hinted", min(3, seconds), 2, true, nil, "cpsat_preview_repair.py", nil)
		accept(c, e)
	} else if aligned && (!have || best.ScheduledCount < upper) && remaining() > 3*time.Second &&
		(!refinementReserved || remaining() > 5*time.Second) {
		seconds := 3
		if total >= 1000 {
			seconds = 5
		}
		if refinementReserved {
			seconds = previewAdaptiveRefinementExactSeconds(seconds, remaining(), true)
		}
		c, e := run("hinted", seconds, 2, true, nil, "cpsat_compact.py", nil)
		accept(c, e)
	}
	// If Python is unavailable or no candidate passed its independent audit,
	// retain the existing Go improvement path within the same request budget.
	if have && best.ScheduledCount < upper && stats.SolverResponses == 0 && stats.GoImproveSeconds == 0 && remaining() > 3*time.Second {
		fallbackCtx, finish := context.WithTimeout(ctx, 2*time.Second)
		c, e := createCourseScheduleGlobal(fallbackCtx, day, plans, catalog, cfg, occupied, absences, best)
		finish()
		if e == context.DeadlineExceeded {
			e = nil // accept only after auditing the returned incumbent
		}
		accept(c, e)
	}
	if !have {
		return best, stats, fmt.Errorf("experimental preview could not obtain a validated schedule")
	}
	stats.FirstPlaced = best.ScheduledCount
	stats.FirstSeconds = time.Since(started).Seconds()
	if strictEndgame && nearFull && best.ScheduledCount < upper && remaining() >= 2*time.Second {
		// Prefer a strictly larger schedule over secondary quality if the
		// exact local completion failed. Keep the same deficit-derived scope.
		c, e := run("near-full-room", min(3, int((remaining()-900*time.Millisecond)/time.Second)), 3, true, nil, "cpsat_compact.py", map[string]string{"CLINIC_CP_SEARCH_NEAR_FULL_MAX": "1"})
		accept(c, e)
	}
	// Prefer count improvement; try a room neighborhood and then a separate
	// patient/date neighborhood. Stop at the same overall context deadline.
	extraCountRan := false
	for round := 0; aligned && best.ScheduledCount < upper && ctx.Err() == nil && round < 8; round++ {
		if refinementReserved && remaining() <= 5*time.Second {
			break
		}
		extraSeconds := 0
		if round >= 4 || remaining() <= 5*time.Second {
			extraSeconds = previewTrialExtraCountSeconds(experimentalBudget, remaining())
			if extraSeconds == 0 {
				break
			}
			extraCountRan = true
		}
		phase := "patient-dates"
		var targets []string
		if round%2 == 0 {
			targets = previewTargetRooms(plans, catalog, best, caps, round/2)
			if len(targets) > 0 {
				phase = "room-target"
			}
		}
		seconds := 3
		if cardinalityFocus && round == 0 && phase == "room-target" {
			seconds = 5
		}
		if extraSeconds > 0 {
			seconds = extraSeconds
		}
		var extraOpts map[string]string
		if extraSeconds > 0 && phase == "room-target" && os.Getenv("CLINIC_CP_PREVIEW_LINKED_SEARCH") == "1" {
			extraOpts = map[string]string{"CLINIC_CP_SEARCH_LINKED_SEARCH": "1"}
		}
		c, e := run(phase, seconds, 3+round, round%2 == 0, targets, "cpsat_compact.py", extraOpts)
		accept(c, e)
	}
	// The normal medium-course path can spend its last 2 solver seconds
	// on waiting-time quality despite a remaining mandatory shortage.
	// Test a third room instead, with the same independent acceptance
	// guards and overall preview deadline. Keep this strategy opt-in.
	mediumLastChanceRan := false
	if aligned && !fixed && previewMediumLastChance(total, best.ScheduledCount, upper) &&
		remaining() > 3*time.Second && (!refinementReserved || remaining() > 5*time.Second) && ctx.Err() == nil &&
		previewRoomBoundEligible(day, plans, catalog, cfg, occupied) {
		targets := previewTargetRooms(plans, catalog, best, caps, 2)
		if len(targets) > 0 {
			mediumLastChanceRan = true
			phaseCount := len(stats.Phases)
			c, e := run("room-target", 2, 17, true, targets, "cpsat_compact.py", nil)
			if len(stats.Phases) > phaseCount {
				stats.Phases[len(stats.Phases)-1].Name = "room-target-last"
			}
			accept(c, e)
		}
	}
	// Refine the best independently validated incumbent after global and
	// room/date searches. The child releases only deficit-derived patient
	// windows and freezes every other generated appointment. A failed or
	// invalid repair leaves best untouched. This runs in the explicitly
	// selected adaptive preview; short-trial benchmarks require opt-in.
	refinementSignals = previewRefinementComplexity(day, plans, catalog, cfg, absences, best)
	if previewAdaptiveRefinementEnabled(shortTrial) && have && best.ScheduledCount < upper &&
		len(best.Appointments) > 0 && refinementSignals.Eligible &&
		previewWindowRepairScopeSupported(day, plans, catalog, cfg, occupied, fixed, segmentFixed) {
		stats.RefinementScore = refinementSignals.Score
		stats.RefinementReason = refinementSignals.Reason
		if seconds := previewAdaptiveRefinementSeconds(remaining()); seconds > 0 {
			stats.RefinementAttempts++
			candidate, e := run("refinement", seconds, 2, true, nil, "cpsat_preview_repair.py", nil)
			if accept(candidate, e) {
				stats.RefinementImproved++
			}
		}
	}
	// Fairness is secondary to cardinality. At an attained upper bound
	// use the original CP fairness search. A separately enabled quick
	// greedy pass can use otherwise idle time after the largest
	// cardinality-focused searches, without changing appointment count.
	greedyFairness := cardinalityFocus && best.ScheduledCount < upper &&
		previewGreedyFairnessEnabled() &&
		remaining() > 2500*time.Millisecond
	fairnessAtUpper := best.ScheduledCount == upper && remaining() > 7*time.Second
	if aligned && !fixed &&
		best.ScheduledCount > 0 && best.ScheduledCount < total &&
		(fairnessAtUpper || greedyFairness) &&
		!(shortTrial && partialExperiment && os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_FAIR_TIEBREAK") == "1") &&
		previewFairnessEligible(day, plans, catalog, cfg, occupied, unit) {
		oldN, oldD := previewWorstRatio(plans, catalog, best)
		fairSeconds := 3
		fairOpts := map[string]string{
			"CLINIC_CP_FAIR_MODES": "slots", "CLINIC_CP_FAIR_SECONDS": "1",
			"CLINIC_CP_FAIR_WORKERS": "2", "CLINIC_CP_FAIR_STOP_AT_ARITHMETIC": "1",
		}
		if greedyFairness {
			fairSeconds = 1
			fairOpts["CLINIC_CP_FAIR_GREEDY_ONLY"] = "1"
			fairOpts["CLINIC_CP_FAIR_GREEDY_SECONDS"] = "0.75"
		}
		c, e := run("hinted", fairSeconds, 1, false, nil, "cpsat_fairness.py", fairOpts)
		if e == nil && c.ScheduledCount == best.ScheduledCount &&
			validateGeneratedCourse(day, plans, catalog, cfg, occupied, absences, c) == nil {
			n, d := previewWorstRatio(plans, catalog, c)
			if n*oldD > oldN*d {
				best = c
			}
		}
	}
	// CP-SAT may have reached only upper-1 when a later room-target/Go
	// phase completes the final appointment. Its internal fixed-count
	// fairness stage therefore never ran. Improve that final incumbent
	// without starting another solver or giving up any booked slot.
	if shortTrial && partialExperiment &&
		os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_FAIR_TIEBREAK") == "1" &&
		best.ScheduledCount == upper && best.ScheduledCount < total &&
		remaining() > 1400*time.Millisecond {
		began := time.Now()
		budget := min(900*time.Millisecond, remaining()-700*time.Millisecond)
		candidate, improved := previewGreedyFinalFairness(ctx, day, plans, catalog, cfg, occupied, absences, best, budget)
		status := "RETAINED"
		if improved && candidate.ScheduledCount == best.ScheduledCount &&
			candidate.UnscheduledCount == best.UnscheduledCount &&
			validateGeneratedCourse(day, plans, catalog, cfg, occupied, absences, candidate) == nil {
			best = candidate
			status = "IMPROVED"
		}
		stats.Phases = append(stats.Phases, previewPhaseStats{
			Name: "fairness-final-slots", Seconds: time.Since(began).Seconds(),
			Status: status, Placed: best.ScheduledCount})
	}
	// Fixed appointments are absent from the generated-only gap metric.
	// Avoid claiming a comfort improvement when they affect a patient's day.
	oldGap, _, gapErr := cpComfortCompare(best.Appointments, best.Appointments)
	fixedQuality := shortTrial && fixed && aligned && best.ScheduledCount == total &&
		os.Getenv("CLINIC_CP_PREVIEW_FIXED_DAY_QUALITY") == "1" &&
		os.Getenv("CLINIC_CP_PREVIEW_DAY_QUALITY") == "1" &&
		os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_LINKED_FIXED") == "1" &&
		previewSegmentFixedTrialEligible(day, plans, catalog, occupied, true)
	if fixedQuality {
		oldGap, _, gapErr = cpFixedComfortCompare(day, plans, catalog, occupied, best.Appointments, best.Appointments)
	}
	comfortSeconds := previewComfortSeconds(cardinalityFocus, best.ScheduledCount, upper, remaining())
	if finalComfort && best.ScheduledCount == total && upper == total && previewFinalQualityBudget(remaining()) > 0 {
		comfortSeconds = 1 // run derives the actual fractional budget.
	}
	if tightDeadline && best.ScheduledCount < upper {
		comfortSeconds = 0
	}
	if aligned && (!fixed || fixedQuality) && best.ScheduledCount > 0 && comfortSeconds > 0 && gapErr == nil && oldGap > 0 &&
		!((mediumLastChanceRan || extraCountRan) && best.ScheduledCount < upper) {
		oldN, oldD := previewWorstRatio(plans, catalog, best)
		var qualityOpts map[string]string
		if experimentalBudget && best.ScheduledCount == total && os.Getenv("CLINIC_CP_PREVIEW_DAY_QUALITY") == "1" {
			qualityOpts = map[string]string{"CLINIC_CP_SEARCH_DAY_QUALITY": "1", "CLINIC_CP_SEARCH_SPARSE_QUALITY": "1"}
			if fixedQuality {
				qualityOpts["CLINIC_CP_SEARCH_FIXED_DAY_QUALITY"] = "1"
			}
		}
		c, e := run("quality-times", comfortSeconds, 1, false, nil, "cpsat_compact.py", qualityOpts)
		if e == nil && c.ScheduledCount == best.ScheduledCount &&
			c.UnscheduledCount == best.UnscheduledCount &&
			validateGeneratedCourse(day, plans, catalog, cfg, occupied, absences, c) == nil {
			oldGap, newGap, e := cpComfortCompare(best.Appointments, c.Appointments)
			if fixedQuality {
				oldGap, newGap, e = cpFixedComfortCompare(day, plans, catalog, occupied, best.Appointments, c.Appointments)
			}
			n, d := previewWorstRatio(plans, catalog, c)
			if e == nil && newGap < oldGap && n*oldD >= oldN*d {
				best = c
				if qualityOpts != nil {
					stats.Phases[len(stats.Phases)-1].OldGapMinutes = oldGap
					stats.Phases[len(stats.Phases)-1].NewGapMinutes = newGap
				}
			}
		}
	}
	// Use only residual time after the count search; never reserve it by
	// shortening a mandatory search round. The sparse model fixes all dates.
	if !tightDeadline && aligned && !fixed && extraCountRan && best.ScheduledCount < upper &&
		os.Getenv("CLINIC_CP_PREVIEW_RESIDUAL_COMFORT") == "1" &&
		remaining() >= 2200*time.Millisecond && gapErr == nil && oldGap > 0 {
		seconds := min(2, int((remaining()-1200*time.Millisecond)/time.Second))
		oldN, oldD := previewWorstRatio(plans, catalog, best)
		c, e := run("quality-times", seconds, 1, false, nil, "cpsat_compact.py",
			map[string]string{"CLINIC_CP_SEARCH_SPARSE_QUALITY": "1"})
		if e == nil && c.ScheduledCount == best.ScheduledCount &&
			c.UnscheduledCount == best.UnscheduledCount &&
			validateGeneratedCourse(day, plans, catalog, cfg, occupied, absences, c) == nil {
			before, after, err := cpComfortCompare(best.Appointments, c.Appointments)
			n, d := previewWorstRatio(plans, catalog, c)
			if err == nil && after < before && n*oldD >= oldN*d {
				best = c
				stats.Phases[len(stats.Phases)-1].OldGapMinutes = before
				stats.Phases[len(stats.Phases)-1].NewGapMinutes = after
				oldGap = after
			}
		}
	}
	if !tightDeadline && aligned && !fixed && best.ScheduledCount < upper &&
		((cardinalityFocus && os.Getenv("CLINIC_CP_PREVIEW_COMFORT_AFTER_FAIRNESS") == "1") ||
			(extraCountRan && os.Getenv("CLINIC_CP_PREVIEW_RESIDUAL_COMFORT") == "1")) &&
		remaining() > 850*time.Millisecond && oldGap > 0 && gapErr == nil {
		began := time.Now()
		oldN, oldD := previewWorstRatio(plans, catalog, best)
		c, improved := previewGreedyComfort(ctx, day, plans, catalog, cfg, occupied, absences, best)
		status := "retained"
		newGap := oldGap
		if improved && c.ScheduledCount == best.ScheduledCount &&
			c.UnscheduledCount == best.UnscheduledCount &&
			validateGeneratedCourse(day, plans, catalog, cfg, occupied, absences, c) == nil {
			n, d := previewWorstRatio(plans, catalog, c)
			if beforeGap, candidateGap, err := cpComfortCompare(best.Appointments, c.Appointments); err == nil &&
				candidateGap < beforeGap && n*oldD >= oldN*d {
				best = c
				status = "improved"
				newGap = candidateGap
			}
		}
		stats.Phases = append(stats.Phases, previewPhaseStats{Name: "comfort-greedy", Seconds: time.Since(began).Seconds(), Status: status, Placed: best.ScheduledCount, OldGapMinutes: oldGap, NewGapMinutes: newGap})
	}
	if err := parent.Err(); err != nil {
		return best, stats, err
	}
	if err := validateGeneratedCourse(day, plans, catalog, cfg, occupied, absences, best); err != nil {
		return best, stats, err
	}
	best.SearchStatus = "complete"
	best.InfeasibilityProof = ""
	if best.UnscheduledCount > 0 {
		best.SearchStatus = "search_exhausted"
		// Preserve the existing Go proof contract. Do not promote a
		// grid-model optimum, cached room cap or restricted search status.
		best.InfeasibilityProof = proof
		if best.InfeasibilityProof != "" {
			best.SearchStatus = "infeasible"
		}
	}
	stats.Upper = upper
	return best, stats, nil
}
