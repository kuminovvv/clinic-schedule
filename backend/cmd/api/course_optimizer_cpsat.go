package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type optimizerBusySlot struct {
	StartAt        string `json:"startAt"`
	EndAt          string `json:"endAt"`
	PatientNumber  *int   `json:"patientNumber"`
	ProcedureID    string `json:"procedureId"`
	SourcePlanDate string `json:"sourcePlanDate"`
	Room           string `json:"room"`
}

type optimizerPayload struct {
	StartDate  string                  `json:"startDate"`
	CourseKey  string                  `json:"courseKey"`
	Plans      []patientPlan           `json:"plans"`
	Procedures map[string]procedure    `json:"procedures"`
	Settings   settings                `json:"settings"`
	Occupied   []optimizerBusySlot     `json:"occupied"`
	Absences   map[int]map[string]bool `json:"absences"`
	SearchHint []optimizedSlot         `json:"searchHint,omitempty"`
}

type optimizedSlot struct {
	PatientNumber int    `json:"patientNumber"`
	ProcedureID   string `json:"procedureId"`
	StartAt       string `json:"startAt"`
	EndAt         string `json:"endAt"`
}

type optimizerResult struct {
	Appointments       []optimizedSlot          `json:"appointments"`
	ScheduledCount     *int                     `json:"scheduledCount"`
	UnscheduledCount   *int                     `json:"unscheduledCount"`
	OptimizerStatus    string                   `json:"optimizerStatus"`
	FullStatus         string                   `json:"fullStatus"`
	SearchPhase        string                   `json:"searchPhase"`
	BestObjectiveBound float64                  `json:"bestObjectiveBound"`
	ModelSeconds       float64                  `json:"modelSeconds"`
	SolveSeconds       float64                  `json:"solveSeconds"`
	HintPlaced         int                      `json:"hintPlaced"`
	RoomUpperCount     int                      `json:"roomUpperCount"`
	RoomProvenShortage int                      `json:"roomProvenShortage"`
	FrozenDates        int                      `json:"frozenDates"`
	FrozenStarts       int                      `json:"frozenStarts"`
	DateRounds         int                      `json:"dateRounds"`
	DateCuts           int                      `json:"dateCuts"`
	SegmentMemory      []segmentMemorySample    `json:"segmentMemory,omitempty"`
	SegmentTrace       []segmentTraceSample     `json:"segmentTrace,omitempty"`
	SegmentMerge       *segmentMergeStats       `json:"segmentMerge,omitempty"`
	SegmentLinks       *segmentLinkStats        `json:"segmentLinks,omitempty"`
	SegmentFrequency   *segmentFrequencyStats   `json:"segmentFrequency,omitempty"`
	SegmentPortfolio   []segmentPortfolioSample `json:"segmentPortfolio,omitempty"`
}

type segmentPortfolioSample struct {
	Workers            int      `json:"workers"`
	Full               []string `json:"full"`
	First              []string `json:"first"`
	ConfiguredCutLevel *int     `json:"configuredCutLevel,omitempty"`
}

type frequencyReduction struct {
	Original       int `json:"original"`
	Retained       int `json:"retained"`
	Trivial        int `json:"trivial"`
	Dominated      int `json:"dominated"`
	SpacingImplied int `json:"spacingImplied"`
}

type segmentFrequencyStats struct {
	FixedWeekly frequencyReduction `json:"fixedWeekly"`
	Weekly      frequencyReduction `json:"weekly"`
	Spacing     frequencyReduction `json:"spacing"`
}

type segmentLinkReduction struct {
	Witnesses      int `json:"witnesses"`
	Equalities     int `json:"equalities"`
	SingleCapacity int `json:"singleCapacity"`
}

type segmentLinkStats struct {
	Initial   segmentLinkReduction `json:"initial"`
	Activated segmentLinkReduction `json:"activated"`
}

type segmentMergeStats struct {
	Pairwise      int `json:"pairwise"`
	Compulsory    int `json:"compulsory"`
	Merged        int `json:"merged"`
	OriginalTerms int `json:"originalTerms"`
	MergedTerms   int `json:"mergedTerms"`
}

// Only numeric counters and a fixed stage label may leave the private
// subprocess diagnostics buffer. Never forward clinical stderr.
type segmentMemorySample struct {
	Stage        string `json:"stage"`
	Round        int    `json:"round"`
	Variables    int    `json:"variables"`
	Constraints  int    `json:"constraints"`
	CurrentBytes int64  `json:"currentBytes"`
	PeakBytes    int64  `json:"peakBytes"`
}

func segmentMemorySamples(stderr []byte) []segmentMemorySample {
	var samples []segmentMemorySample
	for _, line := range bytes.Split(stderr, []byte{'\n'}) {
		if !bytes.HasPrefix(line, []byte("SEGMENT_MEMORY ")) || len(line) > 160 {
			continue
		}
		var s segmentMemorySample
		var trailing string
		n, _ := fmt.Sscanf(string(line), "SEGMENT_MEMORY %s %d %d %d %d %d %s", &s.Stage, &s.Round, &s.Variables, &s.Constraints, &s.CurrentBytes, &s.PeakBytes, &trailing)
		if n != 6 || s.Round < 0 || s.Variables < 0 || s.Constraints < 0 || s.CurrentBytes < 0 || s.PeakBytes < 0 {
			continue
		}
		switch s.Stage {
		case "before-master", "after-master", "after-days", "before-trim", "after-release", "workers-3", "workers-4":
			samples = append(samples, s)
		}
		if len(samples) >= 128 {
			break
		}
	}
	return samples
}

// Private subprocess stderr is never surfaced. Explicitly enabled benchmark
// traces expose ONLY a small allowlist of aggregate search counters, decoded
// into typed fields; unknown JSON keys (including patient data) are rejected.
type segmentTraceSample struct {
	Event          string  `json:"event"`
	Round          int     `json:"round,omitempty"`
	Stage          string  `json:"stage,omitempty"`
	Status         string  `json:"status,omitempty"`
	BudgetSeconds  float64 `json:"budgetSeconds,omitempty"`
	ElapsedSeconds float64 `json:"elapsedSeconds,omitempty"`
	Selected       int     `json:"selected,omitempty"`
	Upper          int     `json:"upper,omitempty"`
	Verified       int     `json:"verified,omitempty"`
	Failed         int     `json:"failed,omitempty"`
	Cuts           int     `json:"cuts,omitempty"`
	Days           int     `json:"days,omitempty"`
	Options        int     `json:"options,omitempty"`
}

func segmentTraceSamples(stderr []byte) []segmentTraceSample {
	const prefix = "SEGMENT_TRACE "
	maxSeconds := float64(120)
	var samples []segmentTraceSample
	for _, line := range bytes.Split(stderr, []byte{'\n'}) {
		if !bytes.HasPrefix(line, []byte(prefix)) || len(line) > 400 {
			continue
		}
		decoder := json.NewDecoder(bytes.NewReader(line[len(prefix):]))
		decoder.DisallowUnknownFields()
		var s segmentTraceSample
		if decoder.Decode(&s) != nil {
			continue
		}
		var trailing any
		if decoder.Decode(&trailing) != io.EOF {
			continue
		}
		if s.Round < 0 || s.Round > 1000 || s.Selected < 0 || s.Selected > 100000 ||
			s.Upper < 0 || s.Upper > 100000 || s.Verified < 0 || s.Verified > 100000 ||
			s.Failed < 0 || s.Failed > 10000 || s.Cuts < 0 || s.Cuts > 1000000 ||
			s.Days < 0 || s.Days > 10000 || s.Options < 0 || s.Options > 1000000 ||
			s.ElapsedSeconds < 0 || s.ElapsedSeconds > maxSeconds ||
			s.BudgetSeconds < 0 || s.BudgetSeconds > maxSeconds {
			continue
		}
		switch s.Event {
		case "model":
			if s.Days == 0 || s.Options == 0 {
				continue
			}
		case "master":
			if s.Round == 0 || s.BudgetSeconds <= 0 ||
				(s.Stage != "count" && s.Stage != "optimize" && s.Stage != "covered" && s.Stage != "fairness") ||
				(s.Status != "OPTIMAL" && s.Status != "FEASIBLE" && s.Status != "UNKNOWN" &&
					s.Status != "INFEASIBLE" && s.Status != "MODEL_INVALID") {
				continue
			}
		case "selection", "validation":
			if s.Round == 0 {
				continue
			}
		case "fallback":
			if s.Stage != "optimize" {
				continue
			}
		case "fairness":
			if s.Stage != "fairness" {
				continue
			}
		default:
			continue
		}
		samples = append(samples, s)
		if len(samples) >= 64 {
			break
		}
	}
	return samples
}

// Local opt-in only. The normal scheduler remains unchanged, including on VPS.
// Missing Python/OR-Tools or solver errors fail explicitly, never silently
// changing the schedule or falling back to a different optimizer.
func createCourseScheduleCP(ctx context.Context, day time.Time, plans []patientPlan, procedures map[string]procedure, configuration settings, occupied []timeSlot, absences map[int]map[string]bool) (scheduleResponse, error) {
	return createCourseScheduleCPTrial(ctx, day, plans, procedures, configuration, occupied, absences, nil, 12*time.Second, nil)
}

// Experimental caller can supply a validated incumbent as a search hint,
// not a fixed booking or a mandatory lower bound. Normal API behavior is unchanged.
func createCourseScheduleCPTrial(ctx context.Context, day time.Time, plans []patientPlan, procedures map[string]procedure, configuration settings, occupied []timeSlot, absences map[int]map[string]bool, hint []appointment, timeout time.Duration, telemetry *optimizerResult) (scheduleResponse, error) {
	return createCourseScheduleCPTrialWithOptions(ctx, day, plans, procedures, configuration, occupied, absences, hint, timeout, telemetry, nil)
}

// Explicit options affect only the launched process, not other HTTP requests.
// A nil invocation retains compatibility for direct internal callers.
type optimizerInvocation struct {
	script         string
	env            map[string]string
	canonicalRooms bool
}

func optimizerChildEnv(base []string, options map[string]string) []string {
	env := make([]string, 0, len(base)+len(options))
	for _, entry := range base {
		key, _, _ := strings.Cut(entry, "=")
		upper := strings.ToUpper(key)
		if strings.HasPrefix(upper, "CLINIC_CP_") || strings.HasPrefix(upper, "CLINIC_TEST_") ||
			strings.HasPrefix(upper, "CLINIC_BOUNDED50_") || upper == "DATABASE_URL" {
			continue
		}
		env = append(env, entry)
	}
	for key, value := range options {
		upper := strings.ToUpper(key)
		if strings.HasPrefix(upper, "CLINIC_TEST_") || strings.HasPrefix(upper, "CLINIC_BOUNDED50_") ||
			strings.HasPrefix(upper, "CLINIC_CP_BENCH_") {
			continue
		}
		env = append(env, key+"="+value)
	}
	return env
}

func createCourseScheduleCPTrialWithOptions(ctx context.Context, day time.Time, plans []patientPlan, procedures map[string]procedure, configuration settings, occupied []timeSlot, absences map[int]map[string]bool, hint []appointment, timeout time.Duration, telemetry *optimizerResult, invocation *optimizerInvocation) (scheduleResponse, error) {
	for _, plan := range plans {
		if err := validateCoursePrerequisites(plan, procedures); err != nil {
			return scheduleResponse{}, err
		}
	}
	input := courseOptimizerPayload(day, plans, procedures, configuration, occupied, absences, hint)
	var response optimizerResult
	if err := runCourseOptimizer(ctx, input, timeout, invocation, &response); err != nil {
		if telemetry != nil && invocation != nil && invocation.env["CLINIC_CP_SEARCH_SEGMENT_PROFILE"] == "1" {
			telemetry.SegmentMemory = response.SegmentMemory
		}
		return scheduleResponse{}, err
	}
	if invocation != nil {
		total := mandatoryDemand(plans, procedures)
		if response.Appointments == nil || response.ScheduledCount == nil || response.UnscheduledCount == nil ||
			*response.ScheduledCount != len(response.Appointments) || *response.UnscheduledCount < 0 ||
			*response.ScheduledCount+*response.UnscheduledCount != total {
			return scheduleResponse{}, fmt.Errorf("invalid experimental solver counts")
		}
		switch response.OptimizerStatus {
		case "OPTIMAL", "FEASIBLE", "IMPROVED", "RETAINED":
		default:
			return scheduleResponse{}, fmt.Errorf("experimental solver returned no accepted incumbent")
		}
	}
	if telemetry != nil {
		*telemetry = response
	}
	result, err := validateOptimizedSchedule(day, plans, procedures, configuration, occupied, absences, response.Appointments)
	if err != nil {
		return result, err
	}
	if err := validateGeneratedCourse(day, plans, procedures, configuration, occupied, absences, result); err != nil {
		return result, fmt.Errorf("CP-SAT schedule validation: %w", err)
	}
	result.SearchStatus = "complete"
	if result.UnscheduledCount > 0 {
		result.SearchStatus = "search_exhausted"
		// The experimental model restricts starts to the grid. A CP-SAT
		// optimum for that narrower model alone is not proof of infeasibility.
		if invocation == nil {
			result.InfeasibilityProof = courseCapacityProof(day, plans, procedures, configuration, absences)
			if result.InfeasibilityProof != "" {
				result.SearchStatus = "infeasible"
			}
		}
	}
	return result, nil
}

func courseOptimizerPayload(day time.Time, plans []patientPlan, procedures map[string]procedure, configuration settings, occupied []timeSlot, absences map[int]map[string]bool, hint []appointment) optimizerPayload {
	courseKey := day.Format("2006-01-02")
	if len(plans) > 0 && plans[0].CourseKey != "" {
		courseKey = plans[0].CourseKey
	}
	input := optimizerPayload{StartDate: day.Format("2006-01-02"), CourseKey: courseKey, Plans: plans, Procedures: procedures, Settings: configuration, Absences: absences}
	for _, a := range hint {
		if a.PatientNumber != nil && !a.Optional {
			input.SearchHint = append(input.SearchHint, optimizedSlot{PatientNumber: *a.PatientNumber, ProcedureID: a.ProcedureID, StartAt: a.StartAt, EndAt: a.EndAt})
		}
	}
	for _, slot := range occupied {
		input.Occupied = append(input.Occupied, optimizerBusySlot{
			StartAt: slot.start.Format("2006-01-02T15:04"), EndAt: slot.end.Format("2006-01-02T15:04"),
			PatientNumber: slot.patient, ProcedureID: slot.procedureID, SourcePlanDate: slot.sourcePlanDate, Room: slot.room,
		})
	}
	return input
}

func runCourseOptimizer(ctx context.Context, input optimizerPayload, timeout time.Duration, invocation *optimizerInvocation, response any) error {
	if invocation != nil && invocation.canonicalRooms {
		input = previewOptimizerPayload(input)
	}
	payload, err := json.Marshal(input)
	if err != nil {
		return fmt.Errorf("cannot encode optimizer input: %w", err)
	}
	python := os.Getenv("CLINIC_OPTIMIZER_PYTHON")
	if python == "" {
		python = "python3"
		if runtime.GOOS == "windows" {
			python = "python"
			if _, err := os.Stat(filepath.Join(".venv-cpsat", "Scripts", "python.exe")); err == nil {
				python = filepath.Join(".venv-cpsat", "Scripts", "python.exe")
			}
		} else if _, err := os.Stat(filepath.Join(".venv-cpsat", "bin", "python")); err == nil {
			python = filepath.Join(".venv-cpsat", "bin", "python")
		}
	}
	script := os.Getenv("CLINIC_OPTIMIZER_SCRIPT")
	if script == "" {
		script = filepath.Join("optimizer", "cpsat_compact.py")
	}
	if invocation != nil {
		script = filepath.Join(filepath.Dir(script), invocation.script)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	command := exec.CommandContext(ctx, python, script)
	if invocation != nil {
		command.Env = optimizerChildEnv(os.Environ(), invocation.env)
	}
	command.Stdin = bytes.NewReader(payload)
	var output, stderr bytes.Buffer
	command.Stdout, command.Stderr = &output, &stderr
	if invocation != nil && invocation.env["CLINIC_CP_SEARCH_SEGMENT_PROFILE"] == "1" {
		if result, ok := response.(*optimizerResult); ok {
			defer func() { result.SegmentMemory = segmentMemorySamples(stderr.Bytes()) }()
		}
	}
	if invocation != nil && invocation.env["CLINIC_CP_SEARCH_SEGMENT_TRACE"] == "1" {
		if result, ok := response.(*optimizerResult); ok {
			defer func() { result.SegmentTrace = segmentTraceSamples(stderr.Bytes()) }()
		}
	}
	runErr := command.Run()
	if invocation != nil && invocation.env["CLINIC_CP_SEARCH_SEGMENT_CHECKPOINT"] == "1" {
		if result, ok := response.(*optimizerResult); ok {
			final, saved := segmentCheckpointOutput(output.Bytes())
			if runErr == nil && len(final) > 0 && json.Unmarshal(final, result) == nil {
				return nil
			}
			if saved != nil {
				*result = *saved
				return nil // Counts and all medical constraints are audited by the caller.
			}
		}
	}
	if err := runErr; err != nil {
		if invocation != nil {
			// Solver diagnostics may include clinical input. Keep preview
			// responses and server logs free of subprocess stderr.
			return fmt.Errorf("experimental solver failed: %w", err)
		}
		return fmt.Errorf("local CP-SAT solver failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	if err := json.Unmarshal(output.Bytes(), response); err != nil {
		return fmt.Errorf("invalid CP-SAT response: %w", err)
	}
	return nil
}

// Only complete newline-terminated records may survive a killed subprocess.
// A checkpoint is never evidence of full feasibility or clinical validity.
// No raw subprocess output is added to preview responses or logs.
func segmentCheckpointOutput(output []byte) (final []byte, best *optimizerResult) {
	lines := bytes.Split(output, []byte{'\n'})
	for _, line := range lines[:len(lines)-1] {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		const prefix = "SEGMENT_CHECKPOINT "
		if !bytes.HasPrefix(line, []byte(prefix)) {
			final = line
			continue
		}
		var r optimizerResult
		if json.Unmarshal(line[len(prefix):], &r) != nil || r.SearchPhase != "segment-checkpoint" ||
			r.OptimizerStatus != "FEASIBLE" || r.FullStatus != "UNKNOWN" || r.ScheduledCount == nil ||
			r.UnscheduledCount == nil || *r.UnscheduledCount <= 0 || *r.ScheduledCount <= 0 ||
			*r.ScheduledCount != len(r.Appointments) {
			continue
		}
		if best == nil || *r.ScheduledCount > *best.ScheduledCount {
			best = &r
		}
	}
	return final, best
}

// The solver is an independent process. Validate its entire result before
// saving anything, so a malformed response can never bypass clinic rules.
func validateOptimizedSchedule(day time.Time, plans []patientPlan, procedures map[string]procedure, configuration settings, occupied []timeSlot, absences map[int]map[string]bool, slots []optimizedSlot) (scheduleResponse, error) {
	result := scheduleResponse{Appointments: []appointment{}, UnscheduledPatients: []int{}}
	courseKey := day.Format("2006-01-02")
	if len(plans) > 0 && plans[0].CourseKey != "" {
		courseKey = plans[0].CourseKey
	}
	byPatient := map[int]patientPlan{}
	remaining := map[int]map[string]int{}
	for _, plan := range plans {
		byPatient[plan.PatientNumber] = plan
		remaining[plan.PatientNumber] = map[string]int{}
		for _, id := range plan.ProcedureIDs {
			remaining[plan.PatientNumber][id] = plan.ProcedureCounts[id]
		}
	}
	allocated := map[int]map[string][]time.Time{}
	for _, item := range slots {
		plan, ok := byPatient[item.PatientNumber]
		p, exists := procedures[item.ProcedureID]
		if !ok || !exists || remaining[item.PatientNumber][item.ProcedureID] < 1 {
			return scheduleResponse{}, fmt.Errorf("optimizer returned an unrequested session")
		}
		start, err1 := time.ParseInLocation("2006-01-02T15:04", item.StartAt, time.Local)
		end, err2 := time.ParseInLocation("2006-01-02T15:04", item.EndAt, time.Local)
		workDay := configuration.dayAt(start)
		workStartMinutes, _ := minutesFromClock(workDay.Start)
		step := configuration.TimeStepMinutes
		if step <= 0 {
			step = 10
		}
		arrival, validArrival := parseISODate(plan.ArrivalDate)
		departure, validDeparture := parseISODate(plan.DepartureDate)
		if !validArrival {
			arrival = day.AddDate(0, 0, plan.StartOffset)
		}
		if !validDeparture {
			departure = arrival.AddDate(0, 0, plan.StayDays-1)
		}
		if err1 != nil || err2 != nil || end.Sub(start) != time.Duration(p.DurationMinutes+p.PreparationMinutes)*time.Minute ||
			calendarDayNumber(start) < calendarDayNumber(arrival) || calendarDayNumber(start) > calendarDayNumber(departure) ||
			!configuration.allowsAppointment(start, end) || (start.Hour()*60+start.Minute()-workStartMinutes)%step != 0 ||
			absences[item.PatientNumber][start.Format("2006-01-02")] {
			return scheduleResponse{}, fmt.Errorf("optimizer returned a session outside working hours or stay")
		}
		for _, previous := range occupied {
			if (previous.patient == nil || (*previous.patient == item.PatientNumber && (previous.sourcePlanDate == "" || previous.sourcePlanDate == courseKey)) || sameRoom(previous.room, p.Room)) && start.Before(previous.end) && end.After(previous.start) {
				return scheduleResponse{}, fmt.Errorf("optimizer overlaps an existing appointment")
			}
			if previous.patient != nil && *previous.patient == item.PatientNumber && previous.procedureID == item.ProcedureID &&
				(previous.sourcePlanDate == "" || previous.sourcePlanDate == courseKey) &&
				abs64(calendarDayNumber(previous.start)-calendarDayNumber(start)) < int64(p.MinIntervalDays) {
				return scheduleResponse{}, fmt.Errorf("optimizer violates spacing with an existing session")
			}
		}
		for _, prior := range result.Appointments {
			if (prior.PatientNumber != nil && *prior.PatientNumber == item.PatientNumber || sameRoom(prior.Room, p.Room)) && prior.StartAt < item.EndAt && item.StartAt < prior.EndAt {
				return scheduleResponse{}, fmt.Errorf("optimizer overlaps patient sessions")
			}
		}
		if allocated[item.PatientNumber] == nil {
			allocated[item.PatientNumber] = map[string][]time.Time{}
		}
		for _, prev := range allocated[item.PatientNumber][item.ProcedureID] {
			if abs64(calendarDayNumber(start)-calendarDayNumber(prev)) < int64(p.MinIntervalDays) {
				return scheduleResponse{}, fmt.Errorf("optimizer violates interval between sessions")
			}
		}
		allocated[item.PatientNumber][item.ProcedureID] = append(allocated[item.PatientNumber][item.ProcedureID], start)
		remaining[item.PatientNumber][item.ProcedureID]--
		id, err := randomID()
		if err != nil {
			return scheduleResponse{}, err
		}
		color := "blue"
		if p.IsRelaxing {
			color = "teal"
		}
		patient := item.PatientNumber
		result.Appointments = append(result.Appointments, appointment{
			ID: id, Title: fmt.Sprintf("Пациент %d · %s", patient, p.Name),
			StartAt: item.StartAt, EndAt: item.EndAt, Description: fmt.Sprintf("%d мин + %d мин подготовка", p.DurationMinutes, p.PreparationMinutes),
			Color: color, Status: "scheduled", GeneratedByPlanner: true, PatientNumber: &patient, ProcedureID: p.ID, Room: p.Room,
		})
	}
	result.ScheduledCount = len(result.Appointments)
	// Recheck weekly catalog limits and the high-severity ordering constraints.
	// A fixed manually edited session counts toward weekly capacity, but even
	// previously exceeded limits should not prevent an unrelated partial course.
	for _, plan := range plans {
		if plan.Severity == "high" {
			usedPrerequisites := map[int]bool{}
			for targetID, prerequisiteID := range plan.ProcedurePrerequisites {
				for _, target := range result.Appointments {
					if target.PatientNumber == nil || *target.PatientNumber != plan.PatientNumber || target.ProcedureID != targetID {
						continue
					}
					found := false
					for index, prerequisite := range result.Appointments {
						if !usedPrerequisites[index] && prerequisite.PatientNumber != nil && *prerequisite.PatientNumber == plan.PatientNumber && prerequisite.ProcedureID == prerequisiteID &&
							prerequisite.StartAt[:10] == target.StartAt[:10] && prerequisite.EndAt <= target.StartAt {
							found = true
							usedPrerequisites[index] = true
							break
						}
					}
					if !found {
						return scheduleResponse{}, fmt.Errorf("optimizer omitted a required relaxing session before %q", procedures[targetID].Name)
					}
				}
			}
		}
		for _, id := range plan.ProcedureIDs {
			limit := procedures[id].DefaultWeeklyCount
			if limit <= 0 {
				limit = 7
			}
			for offset := 0; offset < plan.StayDays; offset++ {
				windowOffset := plan.StartOffset + offset
				fixed, generated := 0, 0
				for _, old := range occupied {
					if old.patient == nil || *old.patient != plan.PatientNumber || old.procedureID != id ||
						(old.sourcePlanDate != "" && old.sourcePlanDate != courseKey) {
						continue
					}
					delta := calendarDayNumber(old.start) - calendarDayNumber(day)
					if int64(windowOffset) <= delta && delta < int64(windowOffset+7) {
						fixed++
					}
				}
				for _, scheduled := range allocated[plan.PatientNumber][id] {
					delta := calendarDayNumber(scheduled) - calendarDayNumber(day)
					if int64(windowOffset) <= delta && delta < int64(windowOffset+7) {
						generated++
					}
				}
				capacity := limit - fixed
				if capacity < 0 {
					capacity = 0
				}
				if generated > capacity {
					return scheduleResponse{}, fmt.Errorf("optimizer exceeds the weekly procedure limit")
				}
			}
		}
		if plan.Severity == "high" {
			for _, relax := range result.Appointments {
				if relax.PatientNumber == nil || *relax.PatientNumber != plan.PatientNumber || !procedures[relax.ProcedureID].IsRelaxing {
					continue
				}
				for _, other := range result.Appointments {
					if other.PatientNumber != nil && *other.PatientNumber == plan.PatientNumber &&
						other.StartAt[:10] == relax.StartAt[:10] && !procedures[other.ProcedureID].IsRelaxing &&
						relax.EndAt > other.StartAt {
						return scheduleResponse{}, fmt.Errorf("optimizer violates the relaxing-procedure priority")
					}
				}
			}
		}
	}
	for _, plan := range plans {
		for _, id := range plan.ProcedureIDs {
			if missing := remaining[plan.PatientNumber][id]; missing > 0 {
				result.UnscheduledCount += missing
				result.UnscheduledPatients = append(result.UnscheduledPatients, plan.PatientNumber)
			}
		}
	}
	result.UnscheduledPatients = uniqueInts(result.UnscheduledPatients)
	return result, nil
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
