package main

import (
	"context"
	"math/rand"
	"sort"
)

type jointPairCandidate struct {
	day    int
	prep   string
	packed []globalPlacement
	score  float64
}

// Select target, preparation and actual daily packing together. The flow
// check is only a residual quantity feasibility test; its allocation is not
// imposed on the calendar. Unused preparations remain ordinary prescriptions.
func globalJointPairs(ctx context.Context, days []globalDay, plan patientPlan, procedures map[string]procedure, dates map[string][]int, absences map[string]bool, step, attempt int, rng *rand.Rand) (map[string]int, error) {
	choices := prerequisiteChoices(plan)
	remaining := plan
	remaining.ProcedureCounts = map[string]int{}
	for id, count := range plan.ProcedureCounts {
		remaining.ProcedureCounts[id] = count
	}
	var targets, preps []string
	seen := map[string]bool{}
	for id, options := range choices {
		if remaining.ProcedureCounts[id] <= 0 {
			continue
		}
		targets = append(targets, id)
		for _, prep := range options {
			if !seen[prep] {
				seen[prep] = true
				preps = append(preps, prep)
			}
		}
	}
	sort.Strings(targets)
	sort.Strings(preps)
	placed := map[string]int{}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var selected string
		var candidates []jointPairCandidate
		bestRatio := 1e100
		for _, target := range targets {
			count := remaining.ProcedureCounts[target]
			if count <= 0 {
				continue
			}
			p := procedures[target]
			var available []jointPairCandidate
			availableDays := map[int]bool{}
			for _, prep := range choices[target] {
				if remaining.ProcedureCounts[prep] <= 0 {
					continue
				}
				// A choice is admissible only if the other targets can
				// still be covered by the remaining shared supply.
				remaining.ProcedureCounts[target]--
				remaining.ProcedureCounts[prep]--
				_, err := allocatePrerequisiteCounts(remaining)
				remaining.ProcedureCounts[target]++
				remaining.ProcedureCounts[prep]++
				if err != nil {
					continue
				}
				q := procedures[prep]
				for day := plan.StartOffset; day < plan.StartOffset+plan.StayDays; day++ {
					if ctx.Err() != nil {
						return nil, ctx.Err()
					}
					d := &days[day]
					if absences[d.date.Format("2006-01-02")] || !globalDateAllowed(day, p, dates[target]) || !globalDateAllowed(day, q, dates[prep]) {
						continue
					}
					packed, ok := globalPackPair(d, plan.PatientNumber, q, p, step, attempt)
					if !ok {
						continue
					}
					availableDays[day] = true
					// Prefer balanced room/day utilization, but preserve the
					// scarce remaining dates for both types of treatment.
					score := float64(len(d.patients[plan.PatientNumber]))*2 + float64(len(d.rooms[roomKey(p.Room)])+len(d.rooms[roomKey(q.Room)]))*4
					score += jointDatePressure(days, plan, dates, target, day, count-1, p, absences)
					score += jointDatePressure(days, plan, dates, prep, day, remaining.ProcedureCounts[prep]-1, q, absences)
					score += rng.Float64() * float64(1+attempt%5)
					available = append(available, jointPairCandidate{day: day, prep: prep, packed: packed, score: score})
				}
			}
			if len(available) == 0 {
				// No further placement of this target in the current
				// attempt. Release its claim on shared supply for others.
				remaining.ProcedureCounts[target] = 0
				continue
			}
			ratio := float64(len(availableDays)) / float64(count)
			if ratio < bestRatio {
				bestRatio, selected, candidates = ratio, target, available
			}
		}
		if selected == "" {
			break
		}
		sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].score < candidates[j].score })
		c := candidates[0]
		globalReplacePatientDay(&days[c.day], plan.PatientNumber, c.packed)
		for _, id := range []string{selected, c.prep} {
			remaining.ProcedureCounts[id]--
			placed[id]++
			dates[id] = append(dates[id], c.day)
		}
	}
	return placed, nil
}

// Approximate remaining capacity with earliest feasible dates, ignoring
// resource competition. Penalize choices that strand a prescription.
// This is a ranking signal only, never an infeasibility proof.
func jointDatePressure(days []globalDay, plan patientPlan, dates map[string][]int, id string, chosen, need int, p procedure, absences map[string]bool) float64 {
	if need <= 0 {
		return 0
	}
	used := append(append([]int(nil), dates[id]...), chosen)
	capacity := 0
	for day := plan.StartOffset; day < plan.StartOffset+plan.StayDays; day++ {
		d := &days[day]
		if d.end-d.start < p.DurationMinutes+p.PreparationMinutes || absences[d.date.Format("2006-01-02")] || !globalDateAllowed(day, p, used) {
			continue
		}
		used = append(used, day)
		capacity++
	}
	if capacity < need {
		return float64(need-capacity) * 1000
	}
	return 5 * float64(need) / float64(max(1, capacity))
}
