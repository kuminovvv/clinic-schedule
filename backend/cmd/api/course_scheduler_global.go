package main

import (
	"context"
	"fmt"
	"math/rand"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Complete the search and independently verify the mandatory result before
// optional procedures are considered. Only rigorous bounds prove infeasibility.
func finishMandatoryCourseSearch(ctx context.Context, start time.Time, plans []patientPlan, procedures map[string]procedure, config settings, occupied []timeSlot, absences map[int]map[string]bool, result scheduleResponse) (scheduleResponse, error) {
	if err := validateGeneratedCourse(start, plans, procedures, config, occupied, absences, result); err != nil {
		return result, fmt.Errorf("initial schedule validation: %w", err)
	}
	if result.UnscheduledCount > 0 {
		var err error
		result, err = createCourseScheduleGlobal(ctx, start, plans, procedures, config, occupied, absences, result)
		if err != nil {
			return result, err
		}
	}
	result.SearchStatus = "complete"
	if result.UnscheduledCount > 0 {
		result.SearchStatus = "search_exhausted"
		result.InfeasibilityProof = courseCapacityProof(start, plans, procedures, config, absences)
		if result.InfeasibilityProof != "" {
			result.SearchStatus = "infeasible"
		}
	}
	return result, nil
}

// The fallback builds a new group schedule from the original occupancy on
// every attempt. No generated slot from an earlier attempt is fixed.
func createCourseScheduleGlobal(ctx context.Context, start time.Time, plans []patientPlan, procedures map[string]procedure, config settings, occupied []timeSlot, absences map[int]map[string]bool, best scheduleResponse) (scheduleResponse, error) {
	searchCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	rng := courseSearchRNG(start, plans, procedures, config, occupied, absences)
	for attempt := 0; attempt < 32 && best.UnscheduledCount > 0 && searchCtx.Err() == nil; attempt++ {
		candidate, err := globalCourseAttempt(searchCtx, start, plans, procedures, config, occupied, absences, rng, attempt)
		if searchCtx.Err() != nil {
			break
		}
		if err != nil {
			return best, err
		}
		if candidate.UnscheduledCount < best.UnscheduledCount {
			if err := validateGeneratedCourse(start, plans, procedures, config, occupied, absences, candidate); err != nil {
				return best, fmt.Errorf("global schedule validation: %w", err)
			}
			best = candidate
		}
	}
	if err := ctx.Err(); err != nil {
		return best, err
	}
	return best, nil
}

type globalSeries struct {
	plan         patientPlan
	proc         procedure
	prerequisite procedure
	prepCounts   map[string]int
	count        int
	priority     float64
	joint        bool
}

type globalDay struct {
	date       time.Time
	start, end int
	blocks     []minuteRange
	patients   map[int][]minuteRange
	rooms      map[string][]minuteRange
	generated  map[int][]globalPlacement
}

type globalPlacement struct {
	proc procedure
	slot minuteRange
}

type minuteRange struct {
	start, end int
	relaxing   bool
}

func roomKey(room string) string {
	return strings.Map(func(r rune) rune {
		lowest := r
		for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
			if next < lowest {
				lowest = next
			}
		}
		return lowest
	}, strings.TrimSpace(room))
}

func globalCourseAttempt(ctx context.Context, start time.Time, plans []patientPlan, procedures map[string]procedure, config settings, occupied []timeSlot, absences map[int]map[string]bool, rng *rand.Rand, attempt int) (scheduleResponse, error) {
	result := scheduleResponse{Appointments: []appointment{}, UnscheduledPatients: []int{}}
	maxDays, total := 0, 0
	roomDemand := map[string]int{}
	for _, plan := range plans {
		maxDays = max(maxDays, plan.StartOffset+plan.StayDays)
		for _, id := range plan.ProcedureIDs {
			p := procedures[id]
			total += plan.ProcedureCounts[id]
			roomDemand[roomKey(p.Room)] += plan.ProcedureCounts[id] * (p.DurationMinutes + p.PreparationMinutes)
		}
	}
	key := start.Format("2006-01-02")
	if len(plans) > 0 && plans[0].CourseKey != "" {
		key = plans[0].CourseKey
	}
	step := config.TimeStepMinutes
	if step <= 0 {
		step = 10
	}
	days := make([]globalDay, maxDays)
	fixed := map[int]map[string][]int{}
	for i := range days {
		date := start.AddDate(0, 0, i)
		// API course dates are UTC date-only values, appointments are local
		// wall-clock timestamps. Use the same clinic timezone as the packer.
		date = time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.Local)
		work := config.dayAt(date)
		d := globalDay{date: date, patients: map[int][]minuteRange{}, rooms: map[string][]minuteRange{}, generated: map[int][]globalPlacement{}}
		if work.Open {
			d.start, _ = minutesFromClock(work.Start)
			d.end, _ = minutesFromClock(work.End)
			for _, b := range work.Breaks {
				a, _ := minutesFromClock(b.Start)
				z, _ := minutesFromClock(b.End)
				d.blocks = append(d.blocks, minuteRange{start: a, end: z})
			}
		}
		days[i] = d
	}
	for _, slot := range occupied {
		sameCourse := slot.sourcePlanDate == "" || slot.sourcePlanDate == key
		offset := int(calendarDayNumber(slot.start) - calendarDayNumber(start))
		if sameCourse && slot.patient != nil && slot.procedureID != "" {
			n := *slot.patient
			if fixed[n] == nil {
				fixed[n] = map[string][]int{}
			}
			fixed[n][slot.procedureID] = append(fixed[n][slot.procedureID], offset)
		}
		for i := max(0, offset); i < len(days); i++ {
			d := &days[i]
			if !d.date.Before(slot.end) {
				break
			}
			midnight := d.date
			next := midnight.AddDate(0, 0, 1)
			if !slot.start.Before(next) || !slot.end.After(midnight) {
				continue
			}
			r := minuteRange{start: max(0, int(slot.start.Sub(midnight)/time.Minute)), end: min(1440, int((slot.end.Sub(midnight)+time.Minute-1)/time.Minute)), relaxing: procedures[slot.procedureID].IsRelaxing}
			if slot.patient == nil {
				d.blocks = append(d.blocks, r)
			} else if sameCourse {
				d.patients[*slot.patient] = append(d.patients[*slot.patient], r)
			}
			if room := roomKey(slot.room); room != "" {
				d.rooms[room] = append(d.rooms[room], r)
			}
		}
	}
	var series []globalSeries
	jointPlaced := map[int]map[string]int{}
	for _, plan := range plans {
		// Keep the existing quota-based strategy as a complementary search.
		// On alternating retries, explore shared choices without fixing quotas.
		if attempt%2 == 1 && plan.Severity == "high" && len(plan.ProcedurePrerequisiteAlternatives) > 0 {
			choices := prerequisiteChoices(plan)
			priority := 0.0
			for _, id := range plan.ProcedureIDs {
				p := procedures[id]
				if len(choices[id]) > 0 {
					priority += float64(plan.ProcedureCounts[id]) * 2
					continue
				}
				load := float64(roomDemand[roomKey(p.Room)])
				if roomKey(p.Room) == "" {
					load = 0
				}
				series = append(series, globalSeries{plan: plan, proc: p, count: plan.ProcedureCounts[id], priority: load/100 + float64(plan.ProcedureCounts[id]*p.MinIntervalDays)*2 + float64(p.DurationMinutes)/5 + rng.Float64()*float64(20+attempt*5)})
			}
			series = append(series, globalSeries{plan: plan, joint: true, priority: priority})
			continue
		}
		required := map[string]int{}
		allocations := map[string]map[string]int{}
		if plan.Severity == "high" {
			if len(plan.ProcedurePrerequisiteAlternatives) > 0 {
				// Vary allocation preference as well as day placement on retries.
				plan.ProcedurePrerequisiteAlternatives = cloneAlternativePrerequisites(plan.ProcedurePrerequisiteAlternatives)
				if attempt > 0 {
					for _, id := range plan.ProcedureIDs {
						options := plan.ProcedurePrerequisiteAlternatives[id]
						rng.Shuffle(len(options), func(i, j int) { options[i], options[j] = options[j], options[i] })
					}
				}
				var err error
				allocations, err = allocatePrerequisiteCounts(plan)
				if err != nil {
					return result, err
				}
				for _, counts := range allocations {
					for prep, count := range counts {
						required[prep] += count
					}
				}
			} else {
				for target, prep := range plan.ProcedurePrerequisites {
					required[prep] += plan.ProcedureCounts[target]
				}
			}
		}
		for _, id := range plan.ProcedureIDs {
			p := procedures[id]
			count := plan.ProcedureCounts[id] - required[id]
			if count <= 0 {
				continue
			}
			var prep procedure
			var prepCounts map[string]int
			if plan.Severity == "high" {
				prep = procedures[plan.ProcedurePrerequisites[id]]
				if len(plan.ProcedurePrerequisiteAlternatives[id]) > 0 {
					prepCounts = allocations[id]
					// A quota assigned to just one preparation still needs the
					// ordinary pair lookahead, including its rolling weekly cap.
					if len(prepCounts) == 1 {
						for prepID := range prepCounts {
							prep = procedures[prepID]
						}
						prepCounts = nil
					}
				}
			}
			// Prioritize scarce shared rooms and tight repetition patterns.
			load := float64(roomDemand[roomKey(p.Room)])
			if roomKey(p.Room) == "" {
				load = 0
			}
			priority := load/100 + float64(count*p.MinIntervalDays)*2 + float64(p.DurationMinutes)/5
			if attempt > 0 {
				priority += rng.Float64() * float64(20+attempt*5)
			}
			series = append(series, globalSeries{plan: plan, proc: p, prerequisite: prep, prepCounts: prepCounts, count: count, priority: priority})
		}
	}
	sort.SliceStable(series, func(i, j int) bool {
		a, b := series[i], series[j]
		ap, bp := a.joint || a.prerequisite.ID != "" || len(a.prepCounts) > 0, b.joint || b.prerequisite.ID != "" || len(b.prepCounts) > 0
		if ap != bp {
			return ap
		}
		// Place high-severity relaxing treatments before their other treatments.
		ar, br := a.plan.Severity == "high" && a.proc.IsRelaxing, b.plan.Severity == "high" && b.proc.IsRelaxing
		if ar != br {
			return ar
		}
		return a.priority > b.priority
	})
	for _, s := range series {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		n, p := s.plan.PatientNumber, s.proc
		if fixed[n] == nil {
			fixed[n] = map[string][]int{}
		}
		if s.joint {
			placed, err := globalJointPairs(ctx, days, s.plan, procedures, fixed[n], absences[n], step, attempt, rng)
			if err != nil {
				return result, err
			}
			jointPlaced[n] = placed
			for target := range prerequisiteChoices(s.plan) {
				if placed[target] < s.plan.ProcedureCounts[target] {
					result.UnscheduledPatients = append(result.UnscheduledPatients, n)
				}
			}
			continue
		}
		// All actual preparations used by the joint pass are already booked.
		// Place only the remaining standalone prescriptions.
		s.count -= jointPlaced[n][p.ID]
		if s.count <= 0 {
			continue
		}
		previous := append([]int(nil), fixed[n][p.ID]...)
		prep := s.prerequisite
		prepPrevious := append([]int(nil), fixed[n][prep.ID]...)
		remainingPreps := map[string]int{}
		prepIDs := []string{}
		for id, count := range s.prepCounts {
			remainingPreps[id] = count
			prepIDs = append(prepIDs, id)
		}
		sort.Strings(prepIDs)
		lastPrep := ""
		placed := 0
		last := -10000
		for repeat := 0; repeat < s.count; repeat++ {
			if ctx.Err() != nil {
				return result, ctx.Err()
			}
			type choice struct {
				day, minute int
				score       float64
				future      bool
				packed      []globalPlacement
				prepID      string
			}
			var choices []choice
			var freeDays []int
			prepFreeDays := map[string][]int{}
			for i := s.plan.StartOffset; i < s.plan.StartOffset+s.plan.StayDays; i++ {
				d := &days[i]
				if i < last+p.MinIntervalDays || absences[n][d.date.Format("2006-01-02")] {
					continue
				}
				valid := true
				for _, old := range previous {
					if absInt(i-old) < p.MinIntervalDays {
						valid = false
						break
					}
				}
				if !valid || !fastWeeklyAllowed(i, previous, max(1, globalWeeklyLimit(p))) {
					continue
				}
				var packed []globalPlacement
				minute, ok := 0, false
				if len(prepIDs) > 0 {
					// Each candidate is a real pair with one preparation. Respect
					// its own interval and count, and prefer alternating when feasible.
					for _, id := range prepIDs {
						if remainingPreps[id] <= 0 || !globalDateAllowed(i, procedures[id], fixed[n][id]) {
							continue
						}
						pair, fits := globalPackPair(d, n, procedures[id], p, step, attempt)
						if !fits {
							continue
						}
						target := float64(s.plan.StartOffset) + float64(repeat+1)*float64(s.plan.StayDays)/float64(s.count+1)
						delta := float64(i) - target
						if delta < 0 {
							delta = -delta
						}
						score := float64(len(d.patients[n]))*3 + float64(len(d.rooms[roomKey(p.Room)]))*4 + delta
						if id == lastPrep {
							score += 2
						}
						score -= float64(remainingPreps[id]) / float64(max(1, s.count-repeat))
						if attempt > 0 {
							score += rng.Float64() * float64(2+attempt%8)
						}
						choices = append(choices, choice{day: i, score: score, packed: pair, prepID: id})
						prepFreeDays[id] = append(prepFreeDays[id], i)
						ok = true
					}
					if ok {
						freeDays = append(freeDays, i)
					}
					continue
				} else if prep.ID != "" {
					if !globalDateAllowed(i, prep, prepPrevious) {
						continue
					}
					packed, ok = globalPackPair(d, n, prep, p, step, attempt)
				} else {
					minute, ok = globalFindMinute(d, n, p, s.plan.Severity, step, attempt, rng)
				}
				if !ok {
					continue
				}
				freeDays = append(freeDays, i)
				target := float64(s.plan.StartOffset) + float64(repeat+1)*float64(s.plan.StayDays)/float64(s.count+1)
				score := float64(len(d.patients[n]))*3 + float64(len(d.rooms[roomKey(p.Room)]))*4
				delta := float64(i) - target
				if delta < 0 {
					delta = -delta
				}
				score += delta
				if attempt > 0 {
					score += rng.Float64() * float64(2+attempt%8)
				}
				choices = append(choices, choice{day: i, minute: minute, score: score, packed: packed})
			}
			if len(choices) == 0 {
				break
			}
			for i := range choices {
				choices[i].future = fastCanFitRemaining(choices[i].day, s.count-repeat-1, freeDays, previous, nil, p.MinIntervalDays, globalWeeklyLimit(p))
				if prep.ID != "" {
					choices[i].future = choices[i].future && fastCanFitRemaining(choices[i].day, s.count-repeat-1, freeDays, prepPrevious, nil, prep.MinIntervalDays, globalWeeklyLimit(prep))
				}
				if choices[i].prepID != "" {
					c := choices[i]
					for _, id := range prepIDs {
						need := remainingPreps[id]
						used := append([]int(nil), fixed[n][id]...)
						if id == c.prepID {
							need--
							used = append(used, c.day)
						}
						if !globalPrepQuotaFits(c.day, need, prepFreeDays[id], used, procedures[id]) {
							choices[i].future = false
							break
						}
					}
				}
			}
			sort.SliceStable(choices, func(i, j int) bool {
				if choices[i].future != choices[j].future {
					return choices[i].future
				}
				if !choices[i].future {
					return choices[i].day < choices[j].day
				}
				return choices[i].score < choices[j].score
			})
			c := choices[0]
			d := &days[c.day]
			if c.prepID != "" {
				globalReplacePatientDay(d, n, c.packed)
				remainingPreps[c.prepID]--
				fixed[n][c.prepID] = append(fixed[n][c.prepID], c.day)
				lastPrep = c.prepID
			} else if prep.ID != "" {
				globalReplacePatientDay(d, n, c.packed)
				prepPrevious = append(prepPrevious, c.day)
				fixed[n][prep.ID] = append(fixed[n][prep.ID], c.day)
			} else {
				r := minuteRange{start: c.minute, end: c.minute + p.DurationMinutes + p.PreparationMinutes, relaxing: p.IsRelaxing}
				globalAddPlacement(d, n, globalPlacement{proc: p, slot: r})
			}
			previous = append(previous, c.day)
			fixed[n][p.ID] = append(fixed[n][p.ID], c.day)
			last = c.day
			placed++
		}
		if placed < s.count {
			result.UnscheduledPatients = append(result.UnscheduledPatients, n)
		}
	}
	for i := range days {
		d := &days[i]
		for _, plan := range plans {
			n := plan.PatientNumber
			for _, placement := range d.generated[n] {
				p, r := placement.proc, placement.slot
				id, err := randomID()
				if err != nil {
					return result, err
				}
				color := "blue"
				if p.IsRelaxing {
					color = "teal"
				}
				patient := n
				result.Appointments = append(result.Appointments, appointment{ID: id, Title: fmt.Sprintf("Пациент %d · %s", n, p.Name), StartAt: d.date.Add(time.Duration(r.start) * time.Minute).Format("2006-01-02T15:04"), EndAt: d.date.Add(time.Duration(r.end) * time.Minute).Format("2006-01-02T15:04"), Description: fmt.Sprintf("%d мин + %d мин подготовка", p.DurationMinutes, p.PreparationMinutes), Color: color, Status: "scheduled", GeneratedByPlanner: true, PatientNumber: &patient, ProcedureID: p.ID, Room: p.Room})
				result.ScheduledCount++
			}
		}
	}
	result.UnscheduledCount = total - result.ScheduledCount
	result.UnscheduledPatients = uniqueInts(result.UnscheduledPatients)
	sort.SliceStable(result.Appointments, func(i, j int) bool { return result.Appointments[i].StartAt < result.Appointments[j].StartAt })
	return result, nil
}

func globalWeeklyLimit(p procedure) int {
	if p.DefaultWeeklyCount <= 0 {
		return 7
	}
	return p.DefaultWeeklyCount
}

// Check the remaining preparation quota independently for each real procedure.
// This is a lookahead heuristic, not a proof that the entire course fits.
func globalPrepQuotaFits(after, need int, freeDays, used []int, p procedure) bool {
	for _, day := range freeDays {
		if need <= 0 {
			return true
		}
		if day > after && globalDateAllowed(day, p, used) {
			used = append(used, day)
			need--
		}
	}
	return need <= 0
}

func globalFindMinute(d *globalDay, patient int, p procedure, severity string, step, attempt int, rng *rand.Rand) (int, bool) {
	duration := p.DurationMinutes + p.PreparationMinutes
	from, to := d.start, d.end
	if severity == "high" {
		for _, r := range d.patients[patient] {
			if p.IsRelaxing && !r.relaxing {
				to = min(to, r.start)
			}
			if !p.IsRelaxing && r.relaxing {
				from = max(from, r.end)
			}
		}
	}
	from = d.start + ((from-d.start+step-1)/step)*step
	var candidates []int
	roomSlots := d.rooms[roomKey(p.Room)]
	for a := from; a+duration <= to; a += step {
		valid := true
		for _, list := range [][]minuteRange{d.blocks, d.patients[patient], roomSlots} {
			for _, r := range list {
				if a < r.end && a+duration > r.start {
					valid = false
					break
				}
			}
			if !valid {
				break
			}
		}
		if valid {
			candidates = append(candidates, a)
		}
	}
	if len(candidates) == 0 {
		return 0, false
	}
	if attempt%4 == 1 {
		return candidates[len(candidates)-1], true
	}
	if attempt%4 == 3 {
		return candidates[rng.Intn(len(candidates))], true
	}
	return candidates[0], true
}
