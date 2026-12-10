package main

import "sort"

func globalDateAllowed(day int, p procedure, previous []int) bool {
	for _, old := range previous {
		if absInt(day-old) < p.MinIntervalDays {
			return false
		}
	}
	return fastWeeklyAllowed(day, previous, globalWeeklyLimit(p))
}

func globalAddPlacement(d *globalDay, n int, p globalPlacement) {
	d.generated[n] = append(d.generated[n], p)
	d.patients[n] = append(d.patients[n], p.slot)
	if key := roomKey(p.proc.Room); key != "" {
		d.rooms[key] = append(d.rooms[key], p.slot)
	}
}

func removeGlobalRange(ranges []minuteRange, target minuteRange) []minuteRange {
	for i, r := range ranges {
		if r == target {
			return append(ranges[:i], ranges[i+1:]...)
		}
	}
	return ranges
}

func globalRemovePatientDay(d *globalDay, n int) {
	for _, p := range d.generated[n] {
		d.patients[n] = removeGlobalRange(d.patients[n], p.slot)
		if key := roomKey(p.proc.Room); key != "" {
			d.rooms[key] = removeGlobalRange(d.rooms[key], p.slot)
		}
	}
	delete(d.generated, n)
}

func globalReplacePatientDay(d *globalDay, n int, packed []globalPlacement) {
	globalRemovePatientDay(d, n)
	for _, p := range packed {
		globalAddPlacement(d, n, p)
	}
}

// Repack this patient's already generated sessions together with both members
// of the new pair. All other patients and protected appointments remain fixed.
// Try alternative orders within the relaxing and non-relaxing groups; placing
// all relaxing sessions first preserves every one-to-one prerequisite.
func globalPackPair(d *globalDay, n int, prep, target procedure, step, attempt int) ([]globalPlacement, bool) {
	old := append([]globalPlacement(nil), d.generated[n]...)
	globalRemovePatientDay(d, n)
	defer func() { globalReplacePatientDay(d, n, old) }()
	procs := []procedure{prep, target}
	for _, p := range old {
		procs = append(procs, p.proc)
	}
	sort.SliceStable(procs, func(i, j int) bool { return procs[i].IsRelaxing && !procs[j].IsRelaxing })
	// For a fixed order the earliest available start is dominant: later
	// sessions only lose available time if a preceding session is delayed.
	var search func([]procedure, int, []globalPlacement) ([]globalPlacement, bool)
	budget := 256
	search = func(remaining []procedure, cursor int, packed []globalPlacement) ([]globalPlacement, bool) {
		if len(remaining) == 0 {
			return append([]globalPlacement(nil), packed...), true
		}
		if budget <= 0 {
			return nil, false
		}
		budget--
		for j := range remaining {
			i := j
			if attempt%2 == 1 {
				i = len(remaining) - 1 - j
			}
			p := remaining[i]
			if p.IsRelaxing != remaining[0].IsRelaxing {
				continue
			}
			from, to := cursor, d.end
			for _, r := range d.patients[n] {
				if p.IsRelaxing && !r.relaxing {
					to = min(to, r.start)
				}
				if !p.IsRelaxing && r.relaxing {
					from = max(from, r.end)
				}
			}
			from = d.start + ((from-d.start+step-1)/step)*step
			duration := p.DurationMinutes + p.PreparationMinutes
			roomSlots := d.rooms[roomKey(p.Room)]
			for a := from; a+duration <= to; a += step {
				valid := true
				for _, list := range [][]minuteRange{d.blocks, d.patients[n], roomSlots} {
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
				if !valid {
					continue
				}
				next := append(append([]procedure(nil), remaining[:i]...), remaining[i+1:]...)
				r := globalPlacement{proc: p, slot: minuteRange{start: a, end: a + duration, relaxing: p.IsRelaxing}}
				if out, ok := search(next, a+duration, append(packed, r)); ok {
					return out, true
				}
				break
			}
		}
		return nil, false
	}
	return search(procs, d.start, nil)
}
