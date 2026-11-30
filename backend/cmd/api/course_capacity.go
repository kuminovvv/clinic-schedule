package main

import (
	"fmt"
	"sort"
	"time"
)

// These bounds deliberately ignore other competing appointments, which can
// only reduce capacity. A bound violation is therefore a proof, not a guess.
func courseCapacityProof(start time.Time, plans []patientPlan, procedures map[string]procedure, config settings, absences map[int]map[string]bool) string {
	type demand struct {
		name                     string
		minutes, count, shortest int
		days                     map[int]bool
	}
	rooms := map[string]*demand{}
	for _, plan := range plans {
		total, available := 0, 0
		for i := plan.StartOffset; i < plan.StartOffset+plan.StayDays; i++ {
			day := start.AddDate(0, 0, i)
			if absences[plan.PatientNumber][day.Format("2006-01-02")] {
				continue
			}
			for _, w := range courseWorkWindows(config.dayAt(day)) {
				available += w.end - w.start
			}
		}
		for _, id := range plan.ProcedureIDs {
			p := procedures[id]
			duration := p.DurationMinutes + p.PreparationMinutes
			count := plan.ProcedureCounts[id]
			if duration <= 0 || p.MinIntervalDays <= 0 || count <= 0 {
				continue
			}
			total += count * duration
			// Partition the stay into disjoint seven-day blocks. Each block
			// has at most the weekly limit, and at most its available days.
			capacity, block := 0, 0
			for i := 0; i < plan.StayDays; i++ {
				day := start.AddDate(0, 0, plan.StartOffset+i)
				if !absences[plan.PatientNumber][day.Format("2006-01-02")] {
					for _, w := range courseWorkWindows(config.dayAt(day)) {
						if w.end-w.start >= duration {
							block++
							break
						}
					}
				}
				if i%7 == 6 || i == plan.StayDays-1 {
					capacity += min(block, globalWeeklyLimit(p))
					block = 0
				}
			}
			capacity = min(capacity, 1+(plan.StayDays-1)/p.MinIntervalDays)
			if count > capacity {
				return fmt.Sprintf("Пациент %d, «%s»: требуется %d сеансов, максимум %d за срок пребывания с учётом рабочих дней, частоты и интервалов.", plan.PatientNumber, p.Name, count, capacity)
			}
			key := roomKey(p.Room)
			if key == "" {
				continue
			}
			r := rooms[key]
			if r == nil {
				r = &demand{name: p.Room, shortest: duration, days: map[int]bool{}}
				rooms[key] = r
			}
			r.minutes += count * duration
			r.count += count
			r.shortest = min(r.shortest, duration)
			for i := plan.StartOffset; i < plan.StartOffset+plan.StayDays; i++ {
				day := start.AddDate(0, 0, i)
				if !absences[plan.PatientNumber][day.Format("2006-01-02")] {
					r.days[i] = true
				}
			}
		}
		if total > available {
			return fmt.Sprintf("Пациент %d: требуется %d минут, доступно не более %d минут за срок пребывания.", plan.PatientNumber, total, available)
		}
	}
	keys := make([]string, 0, len(rooms))
	for key := range rooms {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		r := rooms[key]
		minutes, slots := 0, 0
		for i := range r.days {
			for _, w := range courseWorkWindows(config.dayAt(start.AddDate(0, 0, i))) {
				length := w.end - w.start
				minutes += length
				slots += length / r.shortest
			}
		}
		if r.minutes > minutes {
			return fmt.Sprintf("Кабинет «%s»: требуется %d минут, доступно не более %d.", r.name, r.minutes, minutes)
		}
		if r.count > slots {
			return fmt.Sprintf("Кабинет «%s»: требуется %d сеансов, в рабочих окнах помещается не более %d сеансов длительностью от %d мин.", r.name, r.count, slots, r.shortest)
		}
	}
	return forcedRoomDayCapacityProof(start, plans, procedures, config, absences)
}

// Earliest eligible dates maximize a single series' count: moving any
// occurrence earlier never makes a later minimum-gap or rolling-seven-day
// constraint more restrictive. No resource competition is assumed here.
func seriesDayCapacity(days []int, skip, interval, weekly int) int {
	used := make([]int, 0, len(days))
	for _, day := range days {
		if day == skip || (len(used) > 0 && day-used[len(used)-1] < interval) {
			continue
		}
		if len(used) >= weekly && day-used[len(used)-weekly] < 7 {
			continue
		}
		used = append(used, day)
	}
	return len(used)
}

// If omitting a date makes a prescription impossible even in isolation,
// that date is compulsory. Reserve only those provably compulsory room slots,
// then bound the other series by the dates that can still admit them.
func forcedRoomDayCapacityProof(start time.Time, plans []patientPlan, procedures map[string]procedure, config settings, absences map[int]map[string]bool) string {
	type series struct {
		patient, count, interval, weekly, duration int
		name                                       string
		days                                       []int
		forced                                     map[int]bool
	}
	type room struct {
		name     string
		shortest int
		series   []series
	}
	rooms := map[string]*room{}
	for _, plan := range plans {
		for _, id := range plan.ProcedureIDs {
			p := procedures[id]
			duration, count := p.DurationMinutes+p.PreparationMinutes, plan.ProcedureCounts[id]
			key := roomKey(p.Room)
			if key == "" || duration <= 0 || count <= 0 || p.MinIntervalDays < 1 {
				continue
			}
			s := series{patient: plan.PatientNumber, count: count, interval: p.MinIntervalDays, weekly: globalWeeklyLimit(p), duration: duration, name: p.Name, forced: map[int]bool{}}
			for day := plan.StartOffset; day < plan.StartOffset+plan.StayDays; day++ {
				date := start.AddDate(0, 0, day)
				if absences[plan.PatientNumber][date.Format("2006-01-02")] {
					continue
				}
				for _, w := range courseWorkWindows(config.dayAt(date)) {
					if w.end-w.start >= duration {
						s.days = append(s.days, day)
						break
					}
				}
			}
			capacity := seriesDayCapacity(s.days, -1, s.interval, s.weekly)
			if count > capacity {
				return fmt.Sprintf("Пациент %d, «%s»: требуется %d сеансов, по рабочим дням и частоте помещается не более %d.", s.patient, s.name, count, capacity)
			}
			if capacity == count {
				for _, day := range s.days {
					if seriesDayCapacity(s.days, day, s.interval, s.weekly) < count {
						s.forced[day] = true
					}
				}
			}
			r := rooms[key]
			if r == nil {
				r = &room{name: p.Room, shortest: duration}
				rooms[key] = r
			}
			r.shortest = min(r.shortest, duration)
			r.series = append(r.series, s)
		}
	}
	keys := make([]string, 0, len(rooms))
	for key := range rooms {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		r := rooms[key]
		forced := map[int]int{}
		for _, s := range r.series {
			for day := range s.forced {
				forced[day]++
			}
		}
		slots := func(day int) int {
			n := 0
			for _, w := range courseWorkWindows(config.dayAt(start.AddDate(0, 0, day))) {
				n += (w.end - w.start) / r.shortest
			}
			return n
		}
		for _, s := range r.series {
			var available []int
			for _, day := range s.days {
				other := forced[day]
				if s.forced[day] {
					other--
				}
				if other < slots(day) {
					available = append(available, day)
				}
			}
			capacity := seriesDayCapacity(available, -1, s.interval, s.weekly)
			if capacity < s.count {
				return fmt.Sprintf("Кабинет «%s», пациент %d, «%s»: требуется %d сеансов, доступно не более %d. Остальные даты заняты обязательными сеансами других пациентов, которые нельзя перенести из-за частоты и сроков курса.", r.name, s.patient, s.name, s.count, capacity)
			}
		}
	}
	return ""
}

func courseWorkWindows(work workingDay) []minuteRange {
	if !work.Open {
		return nil
	}
	start, _ := minutesFromClock(work.Start)
	end, _ := minutesFromClock(work.End)
	breaks := append([]weeklyBreak(nil), work.Breaks...)
	sort.Slice(breaks, func(i, j int) bool { return breaks[i].Start < breaks[j].Start })
	var windows []minuteRange
	for _, b := range breaks {
		a, _ := minutesFromClock(b.Start)
		z, _ := minutesFromClock(b.End)
		if a > start {
			windows = append(windows, minuteRange{start: start, end: a})
		}
		start = max(start, z)
	}
	if end > start {
		windows = append(windows, minuteRange{start: start, end: end})
	}
	return windows
}
