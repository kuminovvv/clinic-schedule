package main

import (
	"context"
	"fmt"
	"sort"
	"time"
)

// The final fairness pass never invents an appointment, changes a procedure,
// start time, end time or room. It can only reassign an existing mandatory
// appointment to another eligible patient. The full Go clinical validator
// must approve each transfer; this neighborhood is not an optimality proof.
type previewFairRatio struct {
	placed, required int
}

type previewFairScore struct {
	covered int
	ratios  []previewFairRatio // sorted from worst to best, exact fractions
}

func previewFinalFairScore(ids []int, requirements, counts map[int]int) previewFairScore {
	score := previewFairScore{ratios: make([]previewFairRatio, 0, len(ids))}
	for _, n := range ids {
		required := requirements[n]
		if required <= 0 {
			continue
		}
		placed := counts[n]
		if placed > 0 {
			score.covered++
		}
		score.ratios = append(score.ratios, previewFairRatio{placed, required})
	}
	sort.Slice(score.ratios, func(i, j int) bool {
		a, b := score.ratios[i], score.ratios[j]
		return int64(a.placed)*int64(b.required) < int64(b.placed)*int64(a.required)
	})
	return score
}

func previewFinalFairBetter(candidate, incumbent previewFairScore) bool {
	if candidate.covered != incumbent.covered {
		return candidate.covered > incumbent.covered
	}
	for i, a := range candidate.ratios {
		b := incumbent.ratios[i]
		left, right := int64(a.placed)*int64(b.required), int64(b.placed)*int64(a.required)
		if left != right {
			return left > right
		}
	}
	return false
}

func previewGreedyFinalFairness(ctx context.Context, day time.Time, plans []patientPlan,
	catalog map[string]procedure, cfg settings, occupied []timeSlot,
	absences map[int]map[string]bool, incumbent scheduleResponse, budget time.Duration) (scheduleResponse, bool) {
	if budget <= 0 || len(plans) < 2 || len(plans) > 48 || len(incumbent.Appointments) > 1200 ||
		incumbent.ScheduledCount != len(incumbent.Appointments) || ctx.Err() != nil {
		return incumbent, false
	}
	stop := time.Now().Add(budget)
	if deadline, ok := ctx.Deadline(); ok && deadline.Add(-500*time.Millisecond).Before(stop) {
		stop = deadline.Add(-500 * time.Millisecond)
	}
	ids := make([]int, 0, len(plans))
	requirements, patientPlans := map[int]int{}, map[int]patientPlan{}
	firstDay, lastDay := map[int]string{}, map[int]string{}
	course := day.Format("2006-01-02")
	if len(plans) > 0 && plans[0].CourseKey != "" {
		course = plans[0].CourseKey
	}
	for _, p := range plans {
		if _, duplicate := patientPlans[p.PatientNumber]; duplicate {
			return incumbent, false
		}
		ids = append(ids, p.PatientNumber)
		patientPlans[p.PatientNumber] = p
		requirements[p.PatientNumber] = mandatoryDemand([]patientPlan{p}, catalog)
		firstDay[p.PatientNumber] = day.AddDate(0, 0, p.StartOffset).Format("2006-01-02")
		lastDay[p.PatientNumber] = day.AddDate(0, 0, p.StartOffset+p.StayDays-1).Format("2006-01-02")
	}
	// Count immutable mandatory bookings for the actual full-plan ratios.
	fixed := map[int]int{}
	for _, s := range occupied {
		if s.patient == nil || (s.sourcePlanDate != "" && s.sourcePlanDate != course) {
			continue
		}
		if _, ok := patientPlans[*s.patient]; !ok {
			continue
		}
		if proc, ok := catalog[s.procedureID]; ok && !proc.IsOptional {
			fixed[*s.patient]++
			requirements[*s.patient]++
		}
	}
	sort.Ints(ids)
	best := incumbent
	improved := false
	validated := 0
	for moves := 0; moves < 24 && validated < 150 && time.Now().Before(stop) && ctx.Err() == nil; moves++ {
		counts := make(map[int]int, len(ids))
		perProcedure := make(map[int]map[string]int, len(ids))
		for _, n := range ids {
			counts[n] = fixed[n]
			perProcedure[n] = map[string]int{}
		}
		for _, a := range best.Appointments {
			if a.PatientNumber == nil || a.Optional {
				return best, improved
			}
			counts[*a.PatientNumber]++
			perProcedure[*a.PatientNumber][a.ProcedureID]++
		}
		baseline := previewFinalFairScore(ids, requirements, counts)
		recipients := append([]int(nil), ids...)
		sort.Slice(recipients, func(i, j int) bool {
			a, b := recipients[i], recipients[j]
			cmp := int64(counts[a])*int64(requirements[b]) - int64(counts[b])*int64(requirements[a])
			if cmp != 0 {
				return cmp < 0
			}
			return a < b
		})
		donors := append([]int(nil), recipients...)
		for i, j := 0, len(donors)-1; i < j; i, j = i+1, j-1 {
			donors[i], donors[j] = donors[j], donors[i]
		}
		found := false
		for _, recipient := range recipients {
			if counts[recipient] >= requirements[recipient] || time.Now().After(stop) {
				continue
			}
			for _, donor := range donors {
				if donor == recipient || counts[donor] == 0 || time.Now().After(stop) {
					continue
				}
				counts[recipient]++
				counts[donor]--
				better := previewFinalFairBetter(previewFinalFairScore(ids, requirements, counts), baseline)
				counts[recipient]--
				counts[donor]++
				if !better {
					continue
				}
				for i, a := range best.Appointments {
					if time.Now().After(stop) || ctx.Err() != nil || validated >= 150 {
						break
					}
					if a.PatientNumber == nil || *a.PatientNumber != donor ||
						patientPlans[recipient].ProcedureCounts[a.ProcedureID] <= perProcedure[recipient][a.ProcedureID] ||
						len(a.StartAt) < 10 {
						continue
					}
					date := a.StartAt[:10]
					if date < firstDay[recipient] || date > lastDay[recipient] || absences[recipient][date] {
						continue
					}
					trial := best
					trial.Appointments = append([]appointment(nil), best.Appointments...)
					n := recipient
					trial.Appointments[i].PatientNumber = &n
					// A generated appointment's display title embeds its patient
					// number; never show the previous patient's name/number after
					// a clinically valid reassignment.
					trial.Appointments[i].Title = fmt.Sprintf("Пациент %d · %s", n, catalog[a.ProcedureID].Name)
					validated++
					if validateGeneratedCourse(day, plans, catalog, cfg, occupied, absences, trial) != nil {
						continue
					}
					best = trial
					improved = true
					found = true
					break
				}
				if found || validated >= 150 || time.Now().After(stop) {
					break
				}
			}
			if found || validated >= 150 || time.Now().After(stop) {
				break
			}
		}
		if !found {
			break
		}
	}
	if improved {
		placed := map[int]map[string]int{}
		for _, a := range best.Appointments {
			n := *a.PatientNumber
			if placed[n] == nil {
				placed[n] = map[string]int{}
			}
			placed[n][a.ProcedureID]++
		}
		best.UnscheduledPatients = []int{}
		for _, p := range plans {
			for _, pid := range p.ProcedureIDs {
				if !catalog[pid].IsOptional && placed[p.PatientNumber][pid] < p.ProcedureCounts[pid] {
					best.UnscheduledPatients = append(best.UnscheduledPatients, p.PatientNumber)
					break
				}
			}
		}
	}
	return best, improved
}
