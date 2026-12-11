package main

import (
	"context"
	"fmt"
	"sort"
	"time"
)

type cpComfortKey struct {
	patient         int
	procedure, date string
	minutes         int
}
type cpComfortDay struct {
	patient int
	date    string
}
type cpComfortSpan struct {
	first, last, duration int
}

// Measure the entire mandatory patient-day, not just generated sessions.
// The same immutable occupied rows are included on both sides. A full-course
// protected audit remains the caller's responsibility.
func cpFixedComfortCompare(day time.Time, plans []patientPlan, catalog map[string]procedure, occupied []timeSlot, before, after []appointment) (int, int, error) {
	course := day.Format("2006-01-02")
	if len(plans) > 0 && plans[0].CourseKey != "" {
		course = plans[0].CourseKey
	}
	patients := map[int]bool{}
	for _, p := range plans {
		patients[p.PatientNumber] = true
	}
	fixed := []appointment{}
	for _, s := range occupied {
		if s.patient == nil || !patients[*s.patient] || (s.sourcePlanDate != "" && s.sourcePlanDate != course) {
			continue
		}
		p, ok := catalog[s.procedureID]
		if !ok || p.IsOptional || !s.end.After(s.start) || !sameCalendarDate(s.start, s.end) ||
			s.start.Second() != 0 || s.end.Second() != 0 || s.start.Nanosecond() != 0 || s.end.Nanosecond() != 0 {
			return 0, 0, fmt.Errorf("unsupported protected comfort interval")
		}
		fixed = append(fixed, appointment{PatientNumber: s.patient, ProcedureID: s.procedureID, StartAt: s.start.Format("2006-01-02T15:04"), EndAt: s.end.Format("2006-01-02T15:04")})
	}
	return cpComfortCompare(append(append([]appointment(nil), fixed...), before...), append(append([]appointment(nil), fixed...), after...))
}

// Verify independently that the candidate preserves every daily assignment,
// including each patient's procedure mix, and improves at least one daily gap
// without making any other visit longer.
func cpComfortCompare(before, after []appointment) (oldGap, newGap int, err error) {
	measure := func(rows []appointment) (map[cpComfortKey]int, map[cpComfortDay]cpComfortSpan, error) {
		counts := map[cpComfortKey]int{}
		days := map[cpComfortDay]cpComfortSpan{}
		for _, a := range rows {
			if a.Optional || a.PatientNumber == nil {
				return nil, nil, fmt.Errorf("unexpected nonmandatory appointment")
			}
			s, e1 := time.Parse("2006-01-02T15:04", a.StartAt)
			e, e2 := time.Parse("2006-01-02T15:04", a.EndAt)
			if e1 != nil || e2 != nil || !e.After(s) || s.Format("2006-01-02") != e.Format("2006-01-02") {
				return nil, nil, fmt.Errorf("invalid appointment interval")
			}
			date := s.Format("2006-01-02")
			duration := int(e.Sub(s).Minutes())
			counts[cpComfortKey{*a.PatientNumber, a.ProcedureID, date, duration}]++
			key := cpComfortDay{*a.PatientNumber, date}
			aMin, zMin := s.Hour()*60+s.Minute(), e.Hour()*60+e.Minute()
			v, ok := days[key]
			if !ok || aMin < v.first {
				v.first = aMin
			}
			if !ok || zMin > v.last {
				v.last = zMin
			}
			v.duration += duration
			days[key] = v
		}
		return counts, days, nil
	}
	a, x, err := measure(before)
	if err != nil {
		return 0, 0, err
	}
	b, y, err := measure(after)
	if err != nil {
		return 0, 0, err
	}
	if len(a) != len(b) || len(before) != len(after) || len(x) != len(y) {
		return 0, 0, fmt.Errorf("daily assignments changed")
	}
	for k, n := range a {
		if b[k] != n {
			return 0, 0, fmt.Errorf("daily assignments changed")
		}
	}
	for k, v := range x {
		w, ok := y[k]
		og, ng := v.last-v.first-v.duration, w.last-w.first-w.duration
		if !ok || og < 0 || ng < 0 || ng > og {
			return 0, 0, fmt.Errorf("daily waiting worsened or invalid")
		}
		oldGap += og
		newGap += ng
	}
	return oldGap, newGap, nil
}

// Try a handful of starts on either side of a patient-day gap: move the
// preceding appointment later or the next one earlier. The independent Go
// validator, rather than this heuristic, checks all clinical constraints.
func previewGreedyComfort(ctx context.Context, day time.Time, plans []patientPlan, catalog map[string]procedure, cfg settings, occupied []timeSlot, absences map[int]map[string]bool, incumbent scheduleResponse) (scheduleResponse, bool) {
	type move struct {
		previous, next int
		gap            time.Duration
	}
	groups := map[cpComfortDay][]int{}
	starts := make([]time.Time, len(incumbent.Appointments))
	ends := make([]time.Time, len(incumbent.Appointments))
	for i, a := range incumbent.Appointments {
		if a.PatientNumber == nil || a.Optional {
			return incumbent, false
		}
		var err error
		starts[i], err = time.ParseInLocation("2006-01-02T15:04", a.StartAt, time.Local)
		if err != nil {
			return incumbent, false
		}
		ends[i], err = time.ParseInLocation("2006-01-02T15:04", a.EndAt, time.Local)
		if err != nil || !ends[i].After(starts[i]) {
			return incumbent, false
		}
		groups[cpComfortDay{*a.PatientNumber, starts[i].Format("2006-01-02")}] = append(
			groups[cpComfortDay{*a.PatientNumber, starts[i].Format("2006-01-02")}], i)
	}
	moves := []move{}
	for _, ids := range groups {
		sort.Slice(ids, func(i, j int) bool { return starts[ids[i]].Before(starts[ids[j]]) })
		for k := 1; k < len(ids); k++ {
			prev, current := ids[k-1], ids[k]
			if ends[prev].Before(starts[current]) {
				moves = append(moves, move{prev, current, starts[current].Sub(ends[prev])})
			}
		}
	}
	sort.Slice(moves, func(i, j int) bool {
		if moves[i].gap != moves[j].gap {
			return moves[i].gap > moves[j].gap
		}
		if !starts[moves[i].next].Equal(starts[moves[j].next]) {
			return starts[moves[i].next].Before(starts[moves[j].next])
		}
		return moves[i].next < moves[j].next
	})
	step := cfg.TimeStepMinutes
	if step <= 0 {
		step = 10
	}
	stop := time.Now().Add(500 * time.Millisecond)
	if deadline, ok := ctx.Deadline(); ok && deadline.Add(-500*time.Millisecond).Before(stop) {
		stop = deadline.Add(-500 * time.Millisecond)
	}
	best := incumbent
	improved := false
	attempts := 0
	tryShift := func(index int, at time.Time) bool {
		if ctx.Err() != nil || time.Now().After(stop) || attempts >= 40 || !courseGridAligned(cfg, at) {
			return false
		}
		original := best.Appointments[index]
		start, e1 := time.ParseInLocation("2006-01-02T15:04", original.StartAt, time.Local)
		end, e2 := time.ParseInLocation("2006-01-02T15:04", original.EndAt, time.Local)
		if e1 != nil || e2 != nil || !end.After(start) {
			return false
		}
		attempts++
		trial := best
		trial.Appointments = append([]appointment(nil), best.Appointments...)
		trial.Appointments[index].StartAt = at.Format("2006-01-02T15:04")
		trial.Appointments[index].EndAt = at.Add(end.Sub(start)).Format("2006-01-02T15:04")
		oldGap, newGap, err := cpComfortCompare(best.Appointments, trial.Appointments)
		if err != nil || newGap >= oldGap ||
			validateGeneratedCourse(day, plans, catalog, cfg, occupied, absences, trial) != nil {
			return false
		}
		best = trial
		improved = true
		return true
	}
	for _, m := range moves {
		if ctx.Err() != nil || time.Now().After(stop) || attempts >= 40 {
			break
		}
		previous := best.Appointments[m.previous]
		next := best.Appointments[m.next]
		prevStart, e1 := time.ParseInLocation("2006-01-02T15:04", previous.StartAt, time.Local)
		prevEnd, e2 := time.ParseInLocation("2006-01-02T15:04", previous.EndAt, time.Local)
		nextStart, e3 := time.ParseInLocation("2006-01-02T15:04", next.StartAt, time.Local)
		if e1 != nil || e2 != nil || e3 != nil || !prevEnd.Before(nextStart) {
			continue
		}
		// Keep the earlier-only pass's established search order. Prefer
		// moving the next session earlier before trying an alternative.
		moved := false
		for at := prevEnd; at.Before(nextStart) && attempts < 40; at = at.Add(time.Duration(step) * time.Minute) {
			if ctx.Err() != nil || time.Now().After(stop) {
				break
			}
			if tryShift(m.next, at) {
				moved = true
				break
			}
		}
		if moved {
			continue
		}
		// If the next session cannot move, shift the preceding session
		// later. Full Go validation rejects conflicts and invalid ordering.
		for at := nextStart.Add(-prevEnd.Sub(prevStart)); at.After(prevStart) && attempts < 40; at = at.Add(-time.Duration(step) * time.Minute) {
			if ctx.Err() != nil || time.Now().After(stop) {
				break
			}
			if tryShift(m.previous, at) {
				break
			}
		}
	}
	// When neither appointment can move into a busy room, try exchanging
	// equal-duration slots already occupying that room on the same day.
	// The room inventory is unchanged. Independently reject swaps that
	// violate either patient's rules or increase any patient-day waiting.
	swaps := 0
	for _, m := range moves {
		if ctx.Err() != nil || time.Now().After(stop) || swaps >= 12 {
			break
		}
		previous := best.Appointments[m.previous]
		next := best.Appointments[m.next]
		prevEnd, e1 := time.ParseInLocation("2006-01-02T15:04", previous.EndAt, time.Local)
		nextStart, e2 := time.ParseInLocation("2006-01-02T15:04", next.StartAt, time.Local)
		nextEnd, e3 := time.ParseInLocation("2006-01-02T15:04", next.EndAt, time.Local)
		if e1 != nil || e2 != nil || e3 != nil || !prevEnd.Before(nextStart) || roomKey(next.Room) == "" {
			continue
		}
		for index, other := range best.Appointments {
			if ctx.Err() != nil || time.Now().After(stop) || swaps >= 12 {
				break
			}
			if index == m.next || other.PatientNumber == nil || next.PatientNumber == nil ||
				*other.PatientNumber == *next.PatientNumber || !sameRoom(other.Room, next.Room) {
				continue
			}
			at, e1 := time.ParseInLocation("2006-01-02T15:04", other.StartAt, time.Local)
			end, e2 := time.ParseInLocation("2006-01-02T15:04", other.EndAt, time.Local)
			if e1 != nil || e2 != nil || at.Before(prevEnd) || !at.Before(nextStart) ||
				end.After(nextStart) || end.Sub(at) != nextEnd.Sub(nextStart) ||
				at.Format("2006-01-02") != nextStart.Format("2006-01-02") {
				continue
			}
			swaps++
			trial := best
			trial.Appointments = append([]appointment(nil), best.Appointments...)
			trial.Appointments[m.next].StartAt, trial.Appointments[index].StartAt = other.StartAt, next.StartAt
			trial.Appointments[m.next].EndAt, trial.Appointments[index].EndAt = other.EndAt, next.EndAt
			oldGap, newGap, err := cpComfortCompare(best.Appointments, trial.Appointments)
			if err != nil || newGap >= oldGap ||
				validateGeneratedCourse(day, plans, catalog, cfg, occupied, absences, trial) != nil {
				continue
			}
			best = trial
			improved = true
			break
		}
	}
	return best, improved
}
