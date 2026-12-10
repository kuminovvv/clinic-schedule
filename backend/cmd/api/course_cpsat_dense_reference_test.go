package main

import (
	"fmt"
	"math/rand"
	"sort"
	"time"
)

// Construct a feasible witness before defining the requested counts.
// This is deliberately not the production Go search or CP-SAT.
func denseReference(name string) (referenceInput, scheduleResponse, error) {
	type scenario struct {
		patients, stay, stride int
		blocked, linked        bool
		seed                   int64
	}
	cases := map[string]scenario{
		"reference-05": {7, 35, 0, false, false, 518},
		"reference-06": {10, 42, 1, true, true, 619},
		"reference-07": {13, 42, 1, true, true, 720},
	}
	s, ok := cases[name]
	if !ok {
		return referenceInput{}, scheduleResponse{}, fmt.Errorf("unknown dense reference")
	}
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)
	_, procs := decemberCourseFixture()
	in := referenceInput{start: start, procedures: procs, cfg: settings{TimeStepMinutes: 10, WorkWeek: defaultWorkWeek()}, absences: map[int]map[string]bool{}}
	ids := []string{"bath", "pool", "afk", "massage", "montessori", "defectologist", "paraffin", "electro", "bak", "magnet"}
	rng := rand.New(rand.NewSource(s.seed))
	for i := 0; i < s.patients; i++ {
		n := i + 1
		p := patientPlan{PatientNumber: n, Severity: "medium", StartOffset: i * s.stride, StayDays: s.stay, CourseKey: start.Format("2006-01-02"), ProcedureCounts: map[string]int{}}
		if i%3 != 1 {
			p.Severity = "high"
		}
		if s.linked && p.Severity == "high" {
			p.ProcedurePrerequisites = map[string]string{"massage": "bath"}
			p.ProcedurePrerequisiteAlternatives = map[string][]string{"afk": {"pool"}}
		}
		arrival := start.AddDate(0, 0, p.StartOffset)
		p.ArrivalDate = arrival.Format("2006-01-02")
		p.DepartureDate = arrival.AddDate(0, 0, p.StayDays-1).Format("2006-01-02")
		in.plans = append(in.plans, p)
		if s.blocked {
			in.absences[n] = map[string]bool{arrival.AddDate(0, 0, 5+i%4).Format("2006-01-02"): true, arrival.AddDate(0, 0, 21+i%5).Format("2006-01-02"): true}
		}
	}
	horizon := s.stay + (s.patients-1)*s.stride
	history := map[int]map[string][]int{}
	result := scheduleResponse{}
	bathCapacity, bathPlaced := 0, 0
	for d := 0; d < horizon; d++ {
		day := start.AddDate(0, 0, d)
		windows := courseWorkWindows(in.cfg.dayAt(day))
		if len(windows) == 0 {
			continue
		}
		type interval struct{ a, z int }
		rooms := map[string][]interval{}
		patients := map[int][]interval{}
		daily := map[int]map[string]bool{}
		lastRelax := map[int]int{}
		if s.blocked {
			ext := 999
			for _, b := range []struct {
				weekday time.Weekday
				id      string
				a, z    int
			}{{time.Wednesday, "bath", 540, 630}, {time.Friday, "afk", 840, 960}, {time.Thursday, "pool", 660, 720}} {
				if day.Weekday() == b.weekday {
					room := procs[b.id].Room
					rooms[room] = append(rooms[room], interval{b.a, b.z})
					in.occupied = append(in.occupied, timeSlot{start: day.Add(time.Duration(b.a) * time.Minute), end: day.Add(time.Duration(b.z) * time.Minute), patient: &ext, room: room, sourcePlanDate: "2026-11-01"})
				}
			}
		}
		eligible := []int{}
		for i, p := range in.plans {
			if d >= p.StartOffset && d < p.StartOffset+p.StayDays && !in.absences[p.PatientNumber][day.Format("2006-01-02")] {
				eligible = append(eligible, i)
				if history[p.PatientNumber] == nil {
					history[p.PatientNumber] = map[string][]int{}
				}
				daily[p.PatientNumber] = map[string]bool{}
			}
		}
		intersects := func(a, z int, ss []interval) bool {
			for _, x := range ss {
				if a < x.z && x.a < z {
					return true
				}
			}
			return false
		}
		canUse := func(i int, id string) bool {
			p := in.plans[i]
			n := p.PatientNumber
			proc := procs[id]
			if daily[n][id] || len(daily[n]) >= 6 {
				return false
			}
			past := history[n][id]
			weekly := 0
			for _, old := range past {
				if d-old < 7 {
					weekly++
				}
				if d-old < proc.MinIntervalDays {
					return false
				}
			}
			if weekly >= proc.DefaultWeeklyCount {
				return false
			}
			if p.Severity == "high" {
				if prep := p.ProcedurePrerequisites[id]; prep != "" && !daily[n][prep] {
					return false
				}
				if options := p.ProcedurePrerequisiteAlternatives[id]; len(options) > 0 {
					found := false
					for _, prep := range options {
						found = found || daily[n][prep]
					}
					if !found {
						return false
					}
				}
			}
			return true
		}
		place := func(i int, id string, at int) bool {
			p := &in.plans[i]
			n := p.PatientNumber
			proc := procs[id]
			z := at + proc.DurationMinutes + proc.PreparationMinutes
			if !canUse(i, id) || intersects(at, z, rooms[proc.Room]) || intersects(at, z, patients[n]) {
				return false
			}
			if p.Severity == "high" && !proc.IsRelaxing && at < lastRelax[n] {
				return false
			}
			rooms[proc.Room] = append(rooms[proc.Room], interval{at, z})
			patients[n] = append(patients[n], interval{at, z})
			if proc.IsRelaxing && z > lastRelax[n] {
				lastRelax[n] = z
			}
			daily[n][id] = true
			history[n][id] = append(history[n][id], d)
			p.ProcedureCounts[id]++
			result.Appointments = append(result.Appointments, appointment{ID: fmt.Sprintf("dense-%s-%05d", name, len(result.Appointments)+1), PatientNumber: &n, ProcedureID: id, Room: proc.Room, StartAt: day.Add(time.Duration(at) * time.Minute).Format("2006-01-02T15:04"), EndAt: day.Add(time.Duration(z) * time.Minute).Format("2006-01-02T15:04"), GeneratedByPlanner: true, Status: "scheduled"})
			return true
		}
		// Fill the three nominal 90-minute bath slots, favoring the
		// least-served patient. Work-window and external blocks are fixed.
		for _, at := range []int{540, 630, 840} {
			valid := false
			for _, w := range windows {
				valid = valid || (at >= w.start && at+90 <= w.end)
			}
			if !valid || intersects(at, at+90, rooms[procs["bath"].Room]) {
				continue
			}
			bathCapacity++
			order := append([]int(nil), eligible...)
			rng.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
			sort.SliceStable(order, func(i, j int) bool {
				return len(history[in.plans[order[i]].PatientNumber]["bath"]) < len(history[in.plans[order[j]].PatientNumber]["bath"])
			})
			for _, i := range order {
				if place(i, "bath", at) {
					bathPlaced++
					break
				}
			}
		}
		// All relaxing assignments are constructed before normal procedures.
		for _, id := range ids[1:] {
			order := append([]int(nil), eligible...)
			rng.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
			sort.SliceStable(order, func(i, j int) bool {
				return len(history[in.plans[order[i]].PatientNumber][id]) < len(history[in.plans[order[j]].PatientNumber][id])
			})
			proc := procs[id]
			for _, i := range order {
				if !canUse(i, id) {
					continue
				}
				done := false
				for _, w := range windows {
					for at := w.start; at+proc.DurationMinutes+proc.PreparationMinutes <= w.end; at += 10 {
						if place(i, id, at) {
							done = true
							break
						}
					}
					if done {
						break
					}
				}
			}
		}
	}
	for i := range in.plans {
		p := &in.plans[i]
		for _, id := range ids {
			if p.ProcedureCounts[id] > 0 {
				p.ProcedureIDs = append(p.ProcedureIDs, id)
			}
		}
		for target, prep := range p.ProcedurePrerequisites {
			if p.ProcedureCounts[target] == 0 {
				delete(p.ProcedurePrerequisites, target)
			} else if p.ProcedureCounts[prep] == 0 {
				return in, result, fmt.Errorf("missing prep")
			}
		}
		for target := range p.ProcedurePrerequisiteAlternatives {
			if p.ProcedureCounts[target] == 0 {
				delete(p.ProcedurePrerequisiteAlternatives, target)
			}
		}
	}
	result.ScheduledCount = len(result.Appointments)
	if bathCapacity == 0 || bathPlaced*100 < bathCapacity*90 {
		return in, result, fmt.Errorf("bath saturation too low: %d/%d", bathPlaced, bathCapacity)
	}
	return in, result, nil
}
