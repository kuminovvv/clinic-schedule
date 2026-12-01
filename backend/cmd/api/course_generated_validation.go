package main

import (
	"fmt"
	"sort"
	"time"
)

// Validate a newly generated result independently of its search strategy.
// Existing occupancy is immutable; counts refer to the remaining assignments.
func validateGeneratedCourse(start time.Time, plans []patientPlan, procedures map[string]procedure, config settings, occupied []timeSlot, absences map[int]map[string]bool, result scheduleResponse) error {
	mandatory, optional, err := validateCourseAppointments(start, plans, procedures, config, occupied, absences, result.Appointments, nil, false)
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
	_, _, err := validateCourseAppointments(start, plans, procedures, config, withoutCourseAppointments(occupied, protected), absences, protected, protectedRoomSnapshots(protected), false)
	return err
}

func protectedRoomSnapshots(protected []appointment) map[string]string {
	rooms := make(map[string]string, len(protected))
	for _, a := range protected {
		rooms[a.ID] = a.Room
	}
	return rooms
}

// The final independent pass checks the complete resulting admission, including
// protected sessions and extras, against the original (not remaining) counts.
func validateFinalCourse(start time.Time, plans []patientPlan, procedures map[string]procedure, config settings, occupied []timeSlot, absences map[int]map[string]bool, protected []appointment, result scheduleResponse) error {
	all := append(append([]appointment(nil), protected...), result.Appointments...)
	mandatory, optional, err := validateCourseAppointments(start, plans, procedures, config, withoutCourseAppointments(occupied, protected), absences, all, protectedRoomSnapshots(protected), result.UnscheduledCount == 0)
	if err != nil {
		return err
	}
	if mandatory != result.ScheduledCount || optional != result.OptionalScheduledCount || mandatoryDemand(plans, procedures)-mandatory != result.UnscheduledCount {
		return fmt.Errorf("invalid final course totals")
	}
	return nil
}

func validateCourseAppointments(start time.Time, plans []patientPlan, procedures map[string]procedure, config settings, occupied []timeSlot, absences map[int]map[string]bool, appointments []appointment, bookedRooms map[string]string, checkGaps bool) (mandatory, optional int, err error) {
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
			rule := courseProcedureRule{name: pr.Name, minDays: pr.MinIntervalDays, weeklyLimit: pr.DefaultWeeklyCount, highSeverity: p.Severity == "high", relaxing: pr.IsRelaxing}
			if p.Severity == "high" {
				rule.prerequisite = p.ProcedurePrerequisites[id]
				rule.alternatives = p.ProcedurePrerequisiteAlternatives[id]
			}
			rules[p.PatientNumber][id] = rule
		}
		// A preparation may have no remaining sessions because all of its
		// appointments were protected. Still include it in the matching of
		// protected targets during validation of the remaining graph.
		for _, ids := range p.ProcedurePrerequisiteAlternatives {
			for _, id := range ids {
				if _, ok := rules[p.PatientNumber][id]; !ok {
					pr := procedures[id]
					rules[p.PatientNumber][id] = courseProcedureRule{name: pr.Name, minDays: pr.MinIntervalDays, weeklyLimit: pr.DefaultWeeklyCount, highSeverity: p.Severity == "high", relaxing: pr.IsRelaxing}
				}
			}
		}
	}
	for i, s := range occupied {
		if s.patient != nil && (s.sourcePlanDate == "" || s.sourcePlanDate == key) {
			n := *s.patient
			if _, ok := rules[n][s.procedureID]; ok {
				sessions[n] = append(sessions[n], courseSession{id: fmt.Sprintf("fixed-%d", i), procedureID: s.procedureID, start: s.start, end: s.end, optional: procedures[s.procedureID].IsOptional})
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
		gridAligned := courseGridAligned(config, s.start)
		if !gridAligned && !a.Optional {
			for _, prior := range slots {
				if prior.patient != nil && *prior.patient == n && (prior.sourcePlanDate == "" || prior.sourcePlanDate == key) && prior.procedureID != "" && !procedures[prior.procedureID].IsOptional && sameCalendarDate(prior.start, s.start) && prior.end.Equal(s.start) {
					gridAligned = true
					break
				}
			}
		}
		room := p.Room
		if booked, ok := bookedRooms[a.ID]; ok {
			// The actual booked resource is a snapshot, not a new booking.
			room = booked
		}
		if offset < plan.StartOffset || offset >= plan.StartOffset+plan.StayDays {
			return 0, 0, fmt.Errorf("patient %d, %s: appointment is outside patient treatment period", n, p.Name)
		}
		if absences[n][s.start.Format("2006-01-02")] {
			return 0, 0, fmt.Errorf("patient %d: patient is absent on this date", n)
		}
		if !config.allowsAppointment(s.start, s.end) {
			return 0, 0, fmt.Errorf("patient %d, %s: appointment is outside organization hours or overlaps a closure", n, p.Name)
		}
		if !gridAligned {
			return 0, 0, fmt.Errorf("patient %d, %s: course appointment start must match calendar time step", n, p.Name)
		}
		if s.end.Sub(s.start) != time.Duration(p.DurationMinutes+p.PreparationMinutes)*time.Minute {
			return 0, 0, fmt.Errorf("patient %d, %s: course appointment duration must match catalog: %d minutes including preparation", n, p.Name, p.DurationMinutes+p.PreparationMinutes)
		}
		if !sameRoomOrEmpty(a.Room, room) {
			return 0, 0, fmt.Errorf("patient %d, %s: course appointment room must match catalog", n, p.Name)
		}
		for _, other := range slots {
			samePatient := other.patient != nil && *other.patient == n && (other.sourcePlanDate == "" || other.sourcePlanDate == key)
			if s.start.Before(other.end) && s.end.After(other.start) {
				if other.patient == nil {
					return 0, 0, fmt.Errorf("patient %d, %s: appointment overlaps a calendar blocking event", n, p.Name)
				}
				if samePatient {
					return 0, 0, fmt.Errorf("patient %d, %s: patient time is already occupied", n, p.Name)
				}
				if sameRoom(s.room, other.room) {
					return 0, 0, fmt.Errorf("patient %d, %s: room %q is already occupied", n, p.Name, s.room)
				}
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
	}
	return mandatory, optional, nil
}

func sameRoomOrEmpty(a, b string) bool {
	return roomKey(a) == roomKey(b)
}
