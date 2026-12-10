package main

import (
	"fmt"
	"os"
	"sort"
	"testing"
	"time"
)

func benchmarkPlantedCase(index int) (planted15Case, error) {
	if os.Getenv("CLINIC_PLANTED15_LINKED_PROTECTED") == "1" {
		return makeLinkedProtectedCase(index)
	}
	if os.Getenv("CLINIC_PLANTED15_INDEPENDENT") == "1" {
		return makeIndependent15Case(index)
	}
	if os.Getenv("CLINIC_PLANTED15_HARD") == "1" {
		return makeHardPlantedCase(index)
	}
	return makePlanted15Case(index)
}

func benchmarkPlantedName(index int) string {
	if os.Getenv("CLINIC_PLANTED15_LINKED_PROTECTED") == "1" {
		return fmt.Sprintf("linked-protected-%02d", index)
	}
	if os.Getenv("CLINIC_PLANTED15_INDEPENDENT") == "1" {
		return fmt.Sprintf("independent-%02d", index)
	}
	if os.Getenv("CLINIC_PLANTED15_HARD") == "1" {
		return fmt.Sprintf("hard-%02d", index)
	}
	return fmt.Sprintf("planted-%02d", index)
}

// Hard references use the validated planted schedule as a concrete proof,
// then reserve *only previously empty room intervals* for other courses.
// The incumbent is not passed to v16. All transformations are independent
// of procedure labels and preserve every session of the planted witness.
func makeHardPlantedCase(index int) (planted15Case, error) {
	var empty planted15Case
	if index < 1 || index > 15 {
		return empty, fmt.Errorf("invalid hard scenario %d", index)
	}
	base := 11 + (index-1)%5
	variant := (index - 1) / 5 // 0: one room; 1: two rooms; 2: every room
	c, err := makePlanted15Case(base)
	if err != nil {
		return c, err
	}
	return addReferencePressure(c, index, base+variant, variant+1)
}

func addReferencePressure(c planted15Case, index, rotation, roomCount int) (planted15Case, error) {
	// The finite horizon covers all admission intervals; rooms with no
	// witness appointments are left as in the source case.
	planned := append([]appointment(nil), c.witness.Appointments...)
	planned = append(planned, c.protected...)
	roomList := map[string]bool{}
	for _, a := range planned {
		if a.Room != "" {
			roomList[roomKey(a.Room)] = true
		}
	}
	rooms := make([]string, 0, len(roomList))
	for key := range roomList {
		rooms = append(rooms, key)
	}
	sort.Strings(rooms)
	if len(rooms) == 0 {
		return c, fmt.Errorf("missing rooms")
	}
	first := rotation % len(rooms)
	selected := map[string]bool{}
	for j := 0; j < roomCount && j < len(rooms); j++ {
		selected[rooms[(first+j)%len(rooms)]] = true
	}
	horizon := 0
	for _, p := range c.fullPlans {
		horizon = max(horizon, p.StartOffset+p.StayDays)
	}
	blocked := 0
	for d := 0; d < horizon; d++ {
		date := c.input.start.AddDate(0, 0, d)
		work := c.input.cfg.dayAt(date)
		if !work.Open {
			continue
		}
		openMin, _ := minutesFromClock(work.Start)
		closeMin, _ := minutesFromClock(work.End)
		for _, key := range rooms {
			if !selected[key] {
				continue
			}
			for minute := openMin; minute < closeMin; {
				endMinute := minute + 10
				if endMinute > closeMin {
					break
				}
				a := date.Add(time.Duration(minute) * time.Minute)
				b := date.Add(time.Duration(endMinute) * time.Minute)
				// Never occupy a clinic break, the plant, or an existing booking.
				if !c.input.cfg.allowsAppointment(a, b) {
					minute = endMinute
					continue
				}
				available := true
				for _, w := range planned {
					if roomKey(w.Room) != key {
						continue
					}
					ws, parseErr := time.ParseInLocation("2006-01-02T15:04", w.StartAt, time.Local)
					if parseErr != nil {
						return c, parseErr
					}
					we, parseErr := time.ParseInLocation("2006-01-02T15:04", w.EndAt, time.Local)
					if parseErr != nil {
						return c, parseErr
					}
					if a.Before(we) && b.After(ws) {
						available = false
						break
					}
				}
				if available {
					for _, old := range c.input.occupied {
						if sameRoom(old.room, key) && a.Before(old.end) && b.After(old.start) {
							available = false
							break
						}
					}
				}
				if !available {
					minute = endMinute
					continue
				}
				// Merge adjoining unoccupied ten-minute units into one booking.
				until := endMinute
				for until < closeMin {
					next := date.Add(time.Duration(until) * time.Minute)
					following := next.Add(10 * time.Minute)
					if !c.input.cfg.allowsAppointment(next, following) {
						break
					}
					overlaps := false
					for _, w := range planned {
						if roomKey(w.Room) != key {
							continue
						}
						ws, _ := time.ParseInLocation("2006-01-02T15:04", w.StartAt, time.Local)
						we, _ := time.ParseInLocation("2006-01-02T15:04", w.EndAt, time.Local)
						if next.Before(we) && following.After(ws) {
							overlaps = true
							break
						}
					}
					if !overlaps {
						for _, old := range c.input.occupied {
							if sameRoom(old.room, key) && next.Before(old.end) && following.After(old.start) {
								overlaps = true
								break
							}
						}
					}
					if overlaps {
						break
					}
					until += 10
				}
				// Only new external bookings are added; a different admission key
				// ensures they do not count toward patient-specific frequency rules.
				outsider := 9000 + index
				c.input.occupied = append(c.input.occupied, timeSlot{room: key,
					start: a, end: date.Add(time.Duration(until) * time.Minute),
					patient: &outsider, sourcePlanDate: "2026-01-01"})
				blocked++
				minute = until
			}
		}
	}
	c.name = fmt.Sprintf("Трудный эталон %02d: %s, занято %d кабинетов", index, c.name, len(selected))
	c.steps = append(c.steps, fmt.Sprintf("Добавить %d внешних бронирований в %d кабинетах, сохранив эталонные сеансы", blocked, len(selected)))
	c.busy += blocked
	if err := referenceValidate(c.input, c.witness); err != nil {
		return c, fmt.Errorf("hard reference %02d no longer feasible: %w", index, err)
	}
	if len(c.protected) > 0 {
		result := c.witness
		result.ScheduledCount += len(c.protected)
		if err := validateFinalCourse(c.input.start, c.fullPlans, c.input.procedures, c.input.cfg, c.input.occupied, c.input.absences, c.protected, result); err != nil {
			return c, fmt.Errorf("hard protected witness %02d: %w", index, err)
		}
	}
	return c, nil
}

func TestHard15WitnessValidity(t *testing.T) {
	for i := 1; i <= 15; i++ {
		c, err := makeHardPlantedCase(i)
		if err != nil {
			t.Fatalf("hard-%02d: %v", i, err)
		}
		if c.witness.UnscheduledCount != 0 || c.witness.ScheduledCount+len(c.protected) != c.fullDemand {
			t.Fatalf("hard-%02d has no full witness", i)
		}
		fmt.Printf("HARD15_WITNESS case=%02d patients=%d days=%d demand=%d external=%d\n",
			i, c.patients, c.days, c.fullDemand, c.busy)
	}
}
