package main

import (
	"fmt"
	"sort"
	"time"
)

// The catalog determines whether every session of an assigned procedure is optional.
// A linked target and its prerequisite remain mandatory until optional pairs
// have a dedicated placement policy. Never weaken an existing dependency.
func validateOptionalCounts(plan patientPlan) error {
	selected := map[string]bool{}
	linked := map[string]bool{}
	for _, id := range plan.ProcedureIDs {
		selected[id] = true
	}
	for target, prerequisite := range plan.ProcedurePrerequisites {
		linked[target], linked[prerequisite] = true, true
	}
	for target, alternatives := range plan.ProcedurePrerequisiteAlternatives {
		linked[target] = true
		for _, prerequisite := range alternatives {
			linked[prerequisite] = true
		}
	}
	for id, count := range plan.OptionalProcedureCounts {
		if !selected[id] || count < 0 || (count != 0 && count != plan.ProcedureCounts[id]) {
			return fmt.Errorf("patient %d: invalid optional session count", plan.PatientNumber)
		}
		if count > 0 && linked[id] {
			return fmt.Errorf("patient %d: linked procedure sessions must remain mandatory", plan.PatientNumber)
		}
	}
	return nil
}

func catalogOptionalPlans(plans []patientPlan, procedures map[string]procedure) []patientPlan {
	result := append([]patientPlan(nil), plans...)
	for i := range result {
		result[i].OptionalProcedureCounts = map[string]int{}
		for _, id := range result[i].ProcedureIDs {
			if procedures[id].IsOptional {
				result[i].OptionalProcedureCounts[id] = result[i].ProcedureCounts[id]
			}
		}
	}
	return result
}

func mandatoryCoursePlans(plans []patientPlan) ([]patientPlan, int, error) {
	required := make([]patientPlan, len(plans))
	optional := 0
	for i, plan := range plans {
		if err := validateOptionalCounts(plan); err != nil {
			return nil, 0, err
		}
		copyPlan := plan
		copyPlan.ProcedureIDs = nil
		copyPlan.ProcedureCounts = map[string]int{}
		copyPlan.OptionalProcedureCounts = nil
		for _, id := range plan.ProcedureIDs {
			count := plan.ProcedureCounts[id] - plan.OptionalProcedureCounts[id]
			optional += plan.OptionalProcedureCounts[id]
			if count > 0 {
				copyPlan.ProcedureIDs = append(copyPlan.ProcedureIDs, id)
				copyPlan.ProcedureCounts[id] = count
			}
		}
		required[i] = copyPlan
	}
	return required, optional, nil
}

func appointmentSlot(a appointment, courseKey string) (timeSlot, error) {
	start, err := time.ParseInLocation("2006-01-02T15:04", a.StartAt, time.Local)
	if err != nil {
		return timeSlot{}, err
	}
	end, err := time.ParseInLocation("2006-01-02T15:04", a.EndAt, time.Local)
	if err != nil {
		return timeSlot{}, err
	}
	return timeSlot{start: start, end: end, patient: a.PatientNumber, procedureID: a.ProcedureID, sourcePlanDate: courseKey, room: a.Room}, nil
}

// Optional sessions use only gaps bounded by mandatory appointments of this
// patient and admission. Required appointments are never moved by this pass.
func addOptionalCourseSessions(plans []patientPlan, procedures map[string]procedure, config settings, occupied []timeSlot, mandatory []appointment, protectedMandatory []timeSlot, protectedOptional map[int]map[string]int, absences map[int]map[string]bool) ([]appointment, error) {
	result := []appointment{}
	if len(plans) == 0 {
		return result, nil
	}
	step := config.TimeStepMinutes
	if step <= 0 {
		step = 10
	}
	anchors := append([]timeSlot(nil), protectedMandatory...)
	all := append([]timeSlot(nil), occupied...)
	for _, a := range mandatory {
		slot, err := appointmentSlot(a, plans[0].CourseKey)
		if err != nil {
			return nil, err
		}
		anchors = append(anchors, slot)
		all = append(all, slot)
	}
	for _, plan := range plans {
		patient := plan.PatientNumber
		samePatient := func(slot timeSlot) bool {
			return slot.patient != nil && *slot.patient == patient && (slot.sourcePlanDate == "" || slot.sourcePlanDate == plan.CourseKey)
		}
		byDay := map[string][]timeSlot{}
		for _, slot := range anchors {
			if !samePatient(slot) {
				continue
			}
			key := slot.start.Format("2006-01-02")
			if (plan.ArrivalDate != "" && key < plan.ArrivalDate) || (plan.DepartureDate != "" && key > plan.DepartureDate) || absences[patient][key] {
				continue
			}
			byDay[key] = append(byDay[key], slot)
		}
		days := make([]string, 0, len(byDay))
		for key, slots := range byDay {
			if len(slots) < 2 {
				continue
			}
			sort.Slice(slots, func(i, j int) bool { return slots[i].start.Before(slots[j].start) })
			days = append(days, key)
		}
		sort.Strings(days)
		ids := append([]string(nil), plan.ProcedureIDs...)
		if plan.Severity == "high" {
			sort.SliceStable(ids, func(i, j int) bool { return procedures[ids[i]].IsRelaxing && !procedures[ids[j]].IsRelaxing })
		}
		for _, id := range ids {
			remaining := plan.OptionalProcedureCounts[id] - protectedOptional[patient][id]
			if remaining <= 0 {
				continue
			}
			p, exists := procedures[id]
			if !exists {
				return nil, fmt.Errorf("unknown optional procedure %q", id)
			}
			for _, key := range days {
				if remaining == 0 {
					break
				}
				slots := byDay[key]
				day := slots[0].start
				previous := []time.Time{}
				allowed := true
				for _, slot := range all {
					if !samePatient(slot) || slot.procedureID != id {
						continue
					}
					previous = append(previous, slot.start)
					delta := calendarDayNumber(day) - calendarDayNumber(slot.start)
					if delta > -int64(p.MinIntervalDays) && delta < int64(p.MinIntervalDays) {
						allowed = false
					}
				}
				if !allowed || !courseWeeklyAllowed(day, previous, p.DefaultWeeklyCount) {
					continue
				}
				work := config.dayAt(day)
				if !work.Open {
					continue
				}
				opening, _ := minutesFromClock(work.Start)
				origin := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, day.Location()).Add(time.Duration(opening) * time.Minute)
				duration := time.Duration(p.DurationMinutes+p.PreparationMinutes) * time.Minute
				if duration <= 0 {
					return nil, errInvalidTask
				}
				placed := false
				for i := 1; i < len(slots) && !placed; i++ {
					for begin := roundUpToStep(slots[i-1].end, origin, step); !begin.Add(duration).After(slots[i].start); begin = begin.Add(time.Duration(step) * time.Minute) {
						end := begin.Add(duration)
						if !config.allowsAppointment(begin, end) {
							continue
						}
						conflict := false
						for _, slot := range all {
							if (slot.patient == nil || samePatient(slot) || sameRoom(p.Room, slot.room)) && begin.Before(slot.end) && end.After(slot.start) {
								conflict = true
								break
							}
							// Preserve the relaxing-first rule on high-severity days.
							if plan.Severity == "high" && samePatient(slot) && sameCalendarDate(day, slot.start) {
								other, known := procedures[slot.procedureID]
								if known && ((p.IsRelaxing && !other.IsRelaxing && end.After(slot.start)) || (!p.IsRelaxing && other.IsRelaxing && begin.Before(slot.end))) {
									conflict = true
									break
								}
							}
						}
						if conflict {
							continue
						}
						idValue, err := randomID()
						if err != nil {
							return nil, err
						}
						assigned := patient
						color := "blue"
						if p.IsRelaxing {
							color = "teal"
						}
						item := appointment{ID: idValue, Title: fmt.Sprintf("Пациент %d · %s (доп.)", patient, p.Name), StartAt: begin.Format("2006-01-02T15:04"), EndAt: end.Format("2006-01-02T15:04"), Description: fmt.Sprintf("Дополнительный сеанс · %d мин + %d мин подготовка", p.DurationMinutes, p.PreparationMinutes), Color: color, Status: "scheduled", GeneratedByPlanner: true, PatientNumber: &assigned, ProcedureID: id, SourcePlanDate: plan.CourseKey, Room: p.Room, Optional: true}
						result = append(result, item)
						all = append(all, timeSlot{start: begin, end: end, patient: &assigned, procedureID: id, sourcePlanDate: plan.CourseKey, room: p.Room})
						remaining--
						placed = true
						break
					}
				}
			}
		}
	}
	return result, nil
}
