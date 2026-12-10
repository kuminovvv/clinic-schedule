package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"sort"
	"testing"
	"time"
)

// Windows are whole calendar days. Rank overlapping windows by the number
// of missing sessions whose patients are present during them.
func cp30RepairWindows(in referenceInput, best scheduleResponse, width int) []int {
	type series struct {
		patient int
		proc    string
	}
	delivered := map[series]int{}
	for _, a := range best.Appointments {
		if a.PatientNumber != nil {
			delivered[series{*a.PatientNumber, a.ProcedureID}]++
		}
	}
	horizon := 0
	missing := map[int]int{}
	for _, p := range in.plans {
		horizon = max(horizon, p.StartOffset+p.StayDays)
		for _, id := range p.ProcedureIDs {
			missing[p.PatientNumber] += max(0, p.ProcedureCounts[id]-delivered[series{p.PatientNumber, id}])
		}
	}
	starts := []int{}
	for d := 0; d < horizon; d += max(1, width/2) {
		at := min(d, max(0, horizon-width))
		if len(starts) == 0 || starts[len(starts)-1] != at {
			starts = append(starts, at)
		}
		if at+width >= horizon {
			break
		}
	}
	score := func(at int) int {
		n := 0
		for _, p := range in.plans {
			for d := max(at, p.StartOffset); d < min(at+width, p.StartOffset+p.StayDays); d++ {
				day := in.start.AddDate(0, 0, d)
				if !in.absences[p.PatientNumber][day.Format("2006-01-02")] && len(courseWorkWindows(in.cfg.dayAt(day))) > 0 {
					n += missing[p.PatientNumber]
				}
			}
		}
		return n
	}
	sort.SliceStable(starts, func(i, j int) bool { return score(starts[i]) > score(starts[j]) })
	return starts
}

func cp30WindowRepair(ctx context.Context, t *testing.T, in referenceInput, best scheduleResponse, upper, width, seconds, maxWindows int) (scheduleResponse, error) {
	t.Helper()
	oldScript := os.Getenv("CLINIC_OPTIMIZER_SCRIPT")
	t.Setenv("CLINIC_OPTIMIZER_SCRIPT", "optimizer/cpsat_window_repair.py")
	defer t.Setenv("CLINIC_OPTIMIZER_SCRIPT", oldScript)
	t.Setenv("CLINIC_CP_SECONDS", fmt.Sprint(seconds))
	t.Setenv("CLINIC_CP_SEARCH_REPAIR_DAYS", fmt.Sprint(width))
	t.Setenv("CLINIC_CP_SEARCH_REPAIR_MASK", "")
	for i, at := range cp30RepairWindows(in, best, width) {
		if i >= maxWindows || best.ScheduledCount >= upper || ctx.Err() != nil {
			break
		}
		t.Setenv("CLINIC_CP_SEARCH_REPAIR_START", fmt.Sprint(at))
		started := time.Now()
		var info optimizerResult
		candidate, err := createCourseScheduleCPTrial(ctx, in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences, best.Appointments, time.Duration(seconds+5)*time.Second, &info)
		if err != nil {
			fmt.Printf("WINDOW offset=%d days=%d rejected=%v retained=%d elapsed=%s\n", at, width, err, best.ScheduledCount, time.Since(started))
			continue
		}
		if err = referenceValidate(in, candidate); err != nil {
			fmt.Printf("WINDOW offset=%d days=%d audit_rejected=%v retained=%d\n", at, width, err, best.ScheduledCount)
			continue
		}
		if candidate.ScheduledCount > upper {
			return best, fmt.Errorf("window candidate contradicts independent room bound")
		}
		before := best.ScheduledCount
		if candidate.ScheduledCount > before {
			best = candidate
		}
		fmt.Printf("WINDOW offset=%d days=%d candidate=%d retained=%d gain=%d frozen=%d status=%s elapsed=%s\n", at, width, candidate.ScheduledCount, best.ScheduledCount, best.ScheduledCount-before, info.FrozenStarts, info.OptimizerStatus, time.Since(started))
	}
	return best, nil
}

type cp30RepairMask struct {
	Days     []int `json:"days"`
	Patients []int `json:"patients"`
}

// Different neighborhoods complement contiguous windows: several distant
// weeks, or a few entire patient stays plus one week shared with all patients.
// Both release whole patient-days, preserving distinct preparation witnesses.
func cp30MaskRepair(ctx context.Context, t *testing.T, in referenceInput, best scheduleResponse, bounds []cpRoomBound, upper, seconds, attempts int, weighted bool) (scheduleResponse, error) {
	t.Helper()
	oldScript := os.Getenv("CLINIC_OPTIMIZER_SCRIPT")
	t.Setenv("CLINIC_OPTIMIZER_SCRIPT", "optimizer/cpsat_window_repair.py")
	defer t.Setenv("CLINIC_OPTIMIZER_SCRIPT", oldScript)
	defer t.Setenv("CLINIC_CP_SEARCH_REPAIR_MASK", "")
	t.Setenv("CLINIC_CP_SECONDS", fmt.Sprint(seconds))
	var seed int64
	fmt.Sscan(os.Getenv("CLINIC_CP_SEARCH_SEED"), &seed)
	rng := rand.New(rand.NewSource(seed))
	horizon := 0
	for _, p := range in.plans {
		horizon = max(horizon, p.StartOffset+p.StayDays)
	}
	weeks := (horizon + 6) / 7
	roomDemand := map[string]int{}
	roomLimits := map[string]int{}
	for _, p := range in.plans {
		for _, id := range p.ProcedureIDs {
			r := roomKey(in.procedures[id].Room)
			roomDemand[r] += p.ProcedureCounts[id]
			roomLimits[r] += p.ProcedureCounts[id]
		}
	}
	for _, b := range bounds {
		if b.Status == "OPTIMAL" && b.Maximum != nil {
			roomLimits[roomKey(b.Room)] = *b.Maximum
		}
	}
	current := best
	for i := 0; i < attempts && best.ScheduledCount < upper && ctx.Err() == nil; i++ {
		mask := cp30RepairMask{Days: []int{}, Patients: []int{}}
		addWeek := func(w int) {
			for d := w * 7; d < min(horizon, (w+1)*7); d++ {
				mask.Days = append(mask.Days, d)
			}
		}
		if i%2 == 0 {
			// Random permutation without replacement permits separated weeks.
			order := rng.Perm(weeks)
			for _, w := range order[:min(3, weeks)] {
				addWeek(w)
			}
		} else {
			// Prefer incomplete patients but keep a randomized mix of patients
			// that can exchange contested room capacity with them.
			placed := map[int]int{}
			type seriesKey struct {
				n  int
				id string
			}
			seriesPlaced := map[seriesKey]int{}
			roomPlaced := map[string]int{}
			for _, a := range current.Appointments {
				if a.PatientNumber != nil {
					placed[*a.PatientNumber]++
					seriesPlaced[seriesKey{*a.PatientNumber, a.ProcedureID}]++
					roomPlaced[roomKey(a.Room)]++
				}
			}
			type deficit struct {
				n     int
				score float64
			}
			ranks := []deficit{}
			for _, p := range in.plans {
				demand := mandatoryDemand([]patientPlan{p}, in.procedures)
				missing := max(0, demand-placed[p.PatientNumber])
				score := float64(missing)
				if weighted {
					score = .05 * score // keep saturated-room patients eligible for swaps
					for _, id := range p.ProcedureIDs {
						r := roomKey(in.procedures[id].Room)
						gap := max(0, roomLimits[r]-roomPlaced[r])
						rawGap := max(1, roomDemand[r]-roomPlaced[r])
						score += float64(max(0, p.ProcedureCounts[id]-seriesPlaced[seriesKey{p.PatientNumber, id}])) * float64(gap) / float64(rawGap)
					}
				}
				ranks = append(ranks, deficit{p.PatientNumber, score * (.5 + rng.Float64())})
			}
			sort.SliceStable(ranks, func(a, b int) bool { return ranks[a].score > ranks[b].score })
			for _, p := range ranks[:min(len(ranks), max(2, len(ranks)/3))] {
				mask.Patients = append(mask.Patients, p.n)
			}
			addWeek(rng.Intn(weeks))
		}
		raw, err := json.Marshal(mask)
		if err != nil {
			return best, err
		}
		t.Setenv("CLINIC_CP_SEARCH_REPAIR_MASK", string(raw))
		started := time.Now()
		var info optimizerResult
		candidate, err := createCourseScheduleCPTrial(ctx, in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences, current.Appointments, time.Duration(seconds+6)*time.Second, &info)
		if err == nil {
			err = referenceValidate(in, candidate)
		}
		if err != nil {
			fmt.Printf("MASK attempt=%d scope=%s rejected=%v retained=%d elapsed=%s\n", i, string(raw), err, best.ScheduledCount, time.Since(started))
			continue
		}
		if candidate.ScheduledCount > upper {
			return best, fmt.Errorf("masked candidate exceeds independent room bound")
		}
		before := best.ScheduledCount
		// Equal-count moves may escape a plateau. The best incumbent remains
		// separate, and the same count is kept only when gaps improve.
		if candidate.ScheduledCount >= current.ScheduledCount {
			current = candidate
		}
		if candidate.ScheduledCount > best.ScheduledCount {
			best = candidate
		} else if candidate.ScheduledCount == best.ScheduledCount {
			a, e1 := cpSnapshotQuality(best.Appointments, in.cfg)
			b, e2 := cpSnapshotQuality(candidate.Appointments, in.cfg)
			if e1 == nil && e2 == nil && b.GapTotal < a.GapTotal {
				best = candidate
			}
		}
		fmt.Printf("MASK attempt=%d scope=%s candidate=%d current=%d retained=%d gain=%d frozen=%d status=%s elapsed=%s\n", i, string(raw), candidate.ScheduledCount, current.ScheduledCount, best.ScheduledCount, best.ScheduledCount-before, info.FrozenStarts, info.OptimizerStatus, time.Since(started))
	}
	return best, nil
}

// Rank rooms by their independent remaining capacity, not raw prescription
// shortage. A saturated room is not a useful cardinality target on its own.
func cp30TargetRoomRepair(ctx context.Context, t *testing.T, in referenceInput, best scheduleResponse, bounds []cpRoomBound, upper, seconds, attempts int) (scheduleResponse, error) {
	t.Helper()
	t.Setenv("CLINIC_CP_SEARCH_FULL_ONLY", "0")
	t.Setenv("CLINIC_CP_SEARCH_MAX_ONLY", "1")
	// Caller already computed the exact per-room caps. Reuse them instead
	// of launching a new sequence of room-only solvers for every repair.
	caps := map[string]int{}
	for _, b := range bounds {
		if b.Status == "OPTIMAL" && b.Maximum != nil {
			caps[b.Room] = *b.Maximum
		}
	}
	capJSON, err := json.Marshal(caps)
	if err != nil {
		return best, err
	}
	t.Setenv("CLINIC_CP_SEARCH_ROOM_BOUNDS", "0")
	t.Setenv("CLINIC_CP_SEARCH_CACHED_ROOM_CAPS", string(capJSON))
	defer t.Setenv("CLINIC_CP_SEARCH_CACHED_ROOM_CAPS", "")
	t.Setenv("CLINIC_CP_SEARCH_NEIGHBORHOOD", "room-target")
	defer t.Setenv("CLINIC_CP_SEARCH_NEIGHBORHOOD", "")
	defer t.Setenv("CLINIC_CP_SEARCH_TARGET_ROOMS", "")
	t.Setenv("CLINIC_CP_SECONDS", fmt.Sprint(seconds))
	limits := map[string]int{}
	labels := map[string]string{}
	for _, p := range in.plans {
		for _, id := range p.ProcedureIDs {
			r := in.procedures[id].Room
			key := roomKey(r)
			limits[key] += p.ProcedureCounts[id]
			labels[key] = r
		}
	}
	for _, b := range bounds {
		if b.Status == "OPTIMAL" && b.Maximum != nil {
			limits[roomKey(b.Room)] = *b.Maximum
		}
	}
	attempted := map[string]int{}
	current := best
	for i := 0; i < attempts && best.ScheduledCount < upper && ctx.Err() == nil; i++ {
		counts := map[string]int{}
		for _, a := range current.Appointments {
			counts[roomKey(a.Room)]++
		}
		type roomGap struct {
			key           string
			gap, attempts int
		}
		ranks := []roomGap{}
		for r, cap := range limits {
			if gap := cap - counts[r]; gap > 0 {
				ranks = append(ranks, roomGap{r, gap, attempted[r]})
			}
		}
		sort.Slice(ranks, func(a, b int) bool {
			if ranks[a].attempts != ranks[b].attempts {
				return ranks[a].attempts < ranks[b].attempts
			}
			if ranks[a].gap != ranks[b].gap {
				return ranks[a].gap > ranks[b].gap
			}
			return ranks[a].key < ranks[b].key
		})
		if len(ranks) == 0 {
			break
		}
		target := []string{}
		n := 1
		if i%3 == 2 {
			n = min(2, len(ranks))
		}
		for _, r := range ranks[:n] {
			target = append(target, labels[r.key])
			attempted[r.key]++
		}
		raw, err := json.Marshal(target)
		if err != nil {
			return best, err
		}
		t.Setenv("CLINIC_CP_SEARCH_TARGET_ROOMS", string(raw))
		began := time.Now()
		var info optimizerResult
		candidate, err := createCourseScheduleCPTrial(ctx, in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences, current.Appointments, time.Duration(seconds+8)*time.Second, &info)
		if err == nil {
			err = referenceValidate(in, candidate)
		}
		if err != nil {
			fmt.Printf("TARGET_ROOM attempt=%d rooms=%s rejected=%v retained=%d elapsed=%s\n", i, string(raw), err, best.ScheduledCount, time.Since(began))
			continue
		}
		if candidate.ScheduledCount > upper {
			return best, fmt.Errorf("target-room candidate exceeds independent room bound")
		}
		before := best.ScheduledCount
		if candidate.ScheduledCount >= current.ScheduledCount {
			current = candidate
		}
		if candidate.ScheduledCount > best.ScheduledCount {
			best = candidate
		} else if candidate.ScheduledCount == best.ScheduledCount {
			a, e1 := cpSnapshotQuality(best.Appointments, in.cfg)
			b, e2 := cpSnapshotQuality(candidate.Appointments, in.cfg)
			if e1 == nil && e2 == nil && b.GapTotal < a.GapTotal {
				best = candidate
			}
		}
		fmt.Printf("TARGET_ROOM attempt=%d rooms=%s candidate=%d retained=%d gain=%d status=%s elapsed=%s\n", i, string(raw), candidate.ScheduledCount, best.ScheduledCount, best.ScheduledCount-before, info.OptimizerStatus, time.Since(began))
	}
	return best, nil
}
