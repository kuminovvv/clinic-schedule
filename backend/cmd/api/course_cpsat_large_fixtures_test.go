package main

import "time"

// Ten deterministic synthetic courses derived from existing clinical fixtures.
// No solver-generated schedules, real patient data or modified medical rules.
func largeCPBenchmarkFixture(name string, start time.Time) ([]patientPlan, map[string]procedure, []timeSlot, map[int]map[string]bool, bool) {
	type scenario struct {
		patients int
		stay     int
		stride   int // Arrival offset between patients.
		linked   bool
		busy     bool
		absent   bool
	}
	scenarios := map[string]scenario{
		"large-01": {7, 35, 0, false, false, false},
		"large-02": {7, 31, 2, true, true, true},
		"large-03": {8, 35, 2, false, true, false},
		"large-04": {8, 31, 0, true, false, true},
		"large-05": {9, 42, 0, false, false, false},
		"large-06": {9, 35, 3, true, true, true},
		"large-07": {10, 35, 0, false, false, true},
		"large-08": {10, 42, 2, true, true, false},
		"large-09": {11, 42, 0, false, true, true},
		"large-10": {12, 42, 3, true, true, true},
	}
	s, ok := scenarios[name]
	if !ok {
		return nil, nil, nil, nil, false
	}
	plans := make([]patientPlan, 0, s.patients)
	var procedures map[string]procedure
	absences := map[int]map[string]bool{}
	var occupied []timeSlot
	for i := 0; i < s.patients; i++ {
		// Recreate the fixture each time so repeated profiles do not share maps.
		var base []patientPlan
		if s.linked {
			base, procedures = linkedCourseFixture()
		} else {
			base, procedures = decemberCourseFixture()
		}
		p := base[i%len(base)]
		p.PatientNumber = i + 1
		p.CourseKey = start.Format("2006-01-02")
		p.StayDays = s.stay
		p.StartOffset = i * s.stride
		arrival := start.AddDate(0, 0, p.StartOffset)
		p.ArrivalDate = arrival.Format("2006-01-02")
		p.DepartureDate = arrival.AddDate(0, 0, s.stay-1).Format("2006-01-02")
		plans = append(plans, p)
		if s.absent {
			absences[p.PatientNumber] = map[string]bool{
				arrival.AddDate(0, 0, 3+i%5).Format("2006-01-02"):  true,
				arrival.AddDate(0, 0, 17+i%4).Format("2006-01-02"): true,
			}
		}
	}
	if s.busy {
		other := 999
		for d := 0; d < s.stay+(s.patients-1)*s.stride; d++ {
			day := start.AddDate(0, 0, d)
			if day.Weekday() == time.Wednesday {
				occupied = append(occupied, timeSlot{start: day.Add(9 * time.Hour), end: day.Add(12 * time.Hour), patient: &other, room: procedures["bath"].Room, sourcePlanDate: "2026-11-01"})
			}
			if day.Weekday() == time.Friday {
				occupied = append(occupied, timeSlot{start: day.Add(14 * time.Hour), end: day.Add(16 * time.Hour), patient: &other, room: procedures["afk"].Room, sourcePlanDate: "2026-11-01"})
			}
		}
	}
	return plans, procedures, occupied, absences, true
}
