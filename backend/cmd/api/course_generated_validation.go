package main

import (
	"fmt"
	"sort"
	"time"
)

// Validate a newly generated result independently of its search strategy.
// Existing occupancy is immutable; counts refer to the remaining assignments.
func validateGeneratedCourse(start time.Time, plans []patientPlan, procedures map[string]procedure, config settings, occupied []timeSlot, absences map[int]map[string]bool, result scheduleResponse) error {
	mandatory, optional, err := validateCourseAppointments(start, plans, procedures, config, occupied, absences, result.Appointments, false)
	if err != nil {
		return err
	}
	if optional != 0 || result.ScheduledCount != mandatory || result.UnscheduledCount != mandatoryDemand(plans, procedures)-mandatory {
		return fmt.Errorf("invalid mandatory totals")
	}
	return nil
}

func mandatoryDemand(plans []patientPlan, procedures map[string]procedure) int {
	total := 0
	for _, plan := range plans {
		for _, id := range plan.ProcedureIDs {
			if !procedures[id].IsOptional {
				total += plan.ProcedureCounts[id]
			}
		}
	}
	return total
}

func withoutCourseAppointments(occupied []timeSlot, appointments []appointment) []timeSlot {
	ids := map[string]bool{}
	for _, a := range appointments {
		ids[a.ID] = true
	}
	remaining := make([]timeSlot, 0, len(occupied))
	for _, s := range occupied {
		if !ids[s.id] {
			remaining = append(remaining, s)
		}
	}
	return remaining
}

func validateProtectedCourseAppointments(start time.Time, plans []patientPlan, procedures map[string]procedure, config settings, occupied []timeSlot, absences map[int]map[string]bool, protected []appointment) error {
	_, _, err := validateCourseAppointments(start, plans, procedures, config, withoutCourseAppointments(occupied, protected), absences, protected, false)
	return err
}

// The final independent pass checks the complete resulting admission, including
// protected sessions and extras, against the original (not remaining) counts.
func validateFinalCourse(start time.Time, plans []patientPlan, procedures map[string]procedure, config settings, occupied []timeSlot, absences map[int]map[string]bool, protected []appointment, result scheduleResponse) error {
	all := append(append([]appointment(nil), protected...), result.Appointments...)
	mandatory, optional, err := validateCourseAppointments(start, plans, procedures, config, withoutCourseAppointments(occupied, protected), absences, all, result.UnscheduledCount == 0)
	if err != nil {
		return err
	}
	if mandatory != result.ScheduledCount || optional != result.OptionalScheduledCount || mandatoryDemand(plans, procedures)-mandatory != result.UnscheduledCount {
		return fmt.Errorf("invalid final course totals")
	}
	return nil
}

func validateCourseAppointments(start time.Time, plans []patientPlan, procedures map[string]procedure, config settings, occupied []timeSlot, absences map[int]map[string]bool, appointments []appointment, checkGaps bool) (mandatory, optional int, err error) {
	key := start.Format("2006-01-02")
	if len(plans) > 0 && plans[0].CourseKey != "" {
		key = plans[0].CourseKey
	}
	byPatient := map[int]patientPlan{}
	counts := map[int]map[string]int{}
	sessions := map[int][]courseSession{}
	rules := map[int]map[string]courseProcedureRule{}
	for _, p := range plans {
		byPatient[p.PatientNumber] = p
		counts[p.PatientNumber] = map[string]int{}
		rules[p.PatientNumber] = map[string]courseProcedureRule{}
		for _, id := range p.ProcedureIDs {
			pr := procedures[id]
			rule := courseProcedureRule{name: pr.Name, minDays: pr.MinIntervalDays, weeklyLimit: pr.DefaultWeeklyCount}
			if p.Severity == "high" {
				rule.prerequisite = p.ProcedurePrerequisites[id]
			}
			rules[p.PatientNumber][id] = rule
		}
	}
	for i, s := range occupied {
		if s.patient != nil && (s.sourcePlanDate == "" || s.sourcePlanDate == key) {
			n := *s.patient
			if _, ok := rules[n][s.procedureID]; ok {
				sessions[n] = append(sessions[n], courseSession{id: fmt.Sprintf("fixed-%d", i), procedureID: s.procedureID, start: s.start, end: s.end})
			}
		}
	}
	slots := append([]timeSlot(nil), occupied...)
	// The existing daily packer deliberately keeps consecutive procedures
	// contiguous, even when a duration is not a multiple of the grid step.
	// Validate starts in chronological order so such a continuation is legal.
	appointments = append([]appointment(nil), appointments...)
	sort.SliceStable(appointments, func(i, j int) bool { return appointments[i].StartAt < appointments[j].StartAt })
	for _, a := range appointments {
		if a.PatientNumber == nil {
			return 0, 0, fmt.Errorf("appointment %s has no patient", a.ID)
		}
		n := *a.PatientNumber
		plan, ok := byPatient[n]
		p, known := procedures[a.ProcedureID]
		if !ok || !known || plan.ProcedureCounts[a.ProcedureID] <= 0 || a.Optional != p.IsOptional {
			return 0, 0, fmt.Errorf("unassigned or reclassified appointment: %s", a.ProcedureID)
		}
		s, err := appointmentSlot(a, key)
		if err != nil {
			return 0, 0, err
		}
		offset := int(calendarDayNumber(s.start) - calendarDayNumber(start))
		step := config.TimeStepMinutes
		if step <= 0 {
			step = 10
		}
		workStart, _ := minutesFromClock(config.dayAt(s.start).Start)
		gridAligned := (s.start.Hour()*60+s.start.Minute()-workStart)%step == 0
		if !gridAligned && !a.Optional {
			for _, prior := range slots {
				if prior.patient != nil && *prior.patient == n && (prior.sourcePlanDate == "" || prior.sourcePlanDate == key) && prior.procedureID != "" && !procedures[prior.procedureID].IsOptional && sameCalendarDate(prior.start, s.start) && prior.end.Equal(s.start) {
					gridAligned = true
					break
				}
			}
		}
		if offset < plan.StartOffset || offset >= plan.StartOffset+plan.StayDays || absences[n][s.start.Format("2006-01-02")] || !config.allowsAppointment(s.start, s.end) || !gridAligned || s.end.Sub(s.start) != time.Duration(p.DurationMinutes+p.PreparationMinutes)*time.Minute || !sameRoomOrEmpty(a.Room, p.Room) {
			return 0, 0, fmt.Errorf("patient %d, %s at %s: invalid stay, work window, duration, room or time step", n, p.Name, a.StartAt)
		}
		for _, other := range slots {
			samePatient := other.patient != nil && *other.patient == n && (other.sourcePlanDate == "" || other.sourcePlanDate == key)
			if s.start.Before(other.end) && s.end.After(other.start) && (other.patient == nil || samePatient || sameRoom(s.room, other.room)) {
				return 0, 0, fmt.Errorf("patient %d, %s at %s overlaps %s at %s", n, p.Name, a.StartAt, other.procedureID, other.start)
			}
		}
		slots = append(slots, s)
		counts[n][a.ProcedureID]++
		if counts[n][a.ProcedureID] > plan.ProcedureCounts[a.ProcedureID] {
			return 0, 0, fmt.Errorf("patient %d: excess %s", n, p.Name)
		}
		if a.Optional {
			optional++
		} else {
			mandatory++
		}
		sessions[n] = append(sessions[n], courseSession{id: a.ID, procedureID: a.ProcedureID, start: s.start, end: s.end, optional: a.Optional})
	}
	for n, list := range sessions {
		if err := validateCourseSessions(n, rules[n], list); err != nil {
			return 0, 0, err
		}
		if checkGaps {
			if err := validateOptionalGaps(n, list); err != nil {
				return 0, 0, err
			}
		}
		if byPatient[n].Severity == "high" {
			for _, a := range list {
				if !procedures[a.procedureID].IsRelaxing {
					continue
				}
				for _, b := range list {
					if !procedures[b.procedureID].IsRelaxing && sameCalendarDate(a.start, b.start) && b.start.Before(a.end) {
						return 0, 0, fmt.Errorf("patient %d: relaxing %s must precede %s on %s", n, a.procedureID, b.procedureID, a.start.Format("2006-01-02"))
					}
				}
			}
		}
	}
	return mandatory, optional, nil
}

func sameRoomOrEmpty(a, b string) bool {
	return roomKey(a) == roomKey(b)
}
