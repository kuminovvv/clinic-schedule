package main

import (
	"os"
	"time"
)

// previewRefinementSignals are derived only from the current request and its
// validated incumbent. They are search heuristics, never feasibility proofs.
type previewRefinementSignals struct {
	Eligible            bool
	Score               int
	Missing             int
	DeficitPatients     int
	DeficitSeries       int
	ContendedRooms      int
	SharedDeficitRooms  int
	TightWindowSeries   int
	MultiSeriesPatients int
	Reason              string
}

// Adaptive preview is itself an explicit server-side opt-in and read-only.
// Keep synthetic short-trial comparisons opt-in so historic baselines remain
// reproducible; ordinary preview enables refinement unless explicitly off.
func previewAdaptiveRefinementEnabled(shortTrial bool) bool {
	mode := os.Getenv("CLINIC_CP_PREVIEW_REFINEMENT")
	if shortTrial {
		return mode == "1"
	}
	return mode != "0"
}

func previewRefinementComplexity(day time.Time, plans []patientPlan, catalog map[string]procedure,
	cfg settings, absences map[int]map[string]bool, incumbent scheduleResponse) previewRefinementSignals {
	type patientSeries struct {
		patient int
		proc    string
	}
	placedSeries := make(map[patientSeries]int)
	placedByRoom := make(map[string]map[int]int)
	for _, row := range incumbent.Appointments {
		if row.PatientNumber == nil || catalog[row.ProcedureID].IsOptional {
			continue
		}
		key := patientSeries{patient: *row.PatientNumber, proc: row.ProcedureID}
		placedSeries[key]++
		room := roomKey(catalog[row.ProcedureID].Room)
		if room == "" {
			room = roomKey(row.Room)
		}
		if room != "" {
			if placedByRoom[room] == nil {
				placedByRoom[room] = make(map[int]int)
			}
			placedByRoom[room][*row.PatientNumber]++
		}
	}

	deficitsByRoom := make(map[string]map[int]int)
	deficitPatients := make(map[int]bool)
	seriesByPatient := make(map[int]int)
	signals := previewRefinementSignals{}
	for _, plan := range plans {
		for _, id := range plan.ProcedureIDs {
			proc, ok := catalog[id]
			if !ok || proc.IsOptional {
				continue
			}
			missing := max(0, plan.ProcedureCounts[id]-placedSeries[patientSeries{patient: plan.PatientNumber, proc: id}])
			if missing == 0 {
				continue
			}
			signals.Missing += missing
			signals.DeficitSeries++
			deficitPatients[plan.PatientNumber] = true
			seriesByPatient[plan.PatientNumber]++
			room := roomKey(proc.Room)
			if room != "" {
				if deficitsByRoom[room] == nil {
					deficitsByRoom[room] = make(map[int]int)
				}
				deficitsByRoom[room][plan.PatientNumber] += missing
			}

			// A short effective stay with many remaining sessions is a signal
			// that moving a small neighborhood may help. This is a conservative
			// estimate from workdays and absences, not a capacity proof.
			availableDays := 0
			for offset := plan.StartOffset; offset < plan.StartOffset+plan.StayDays; offset++ {
				date := day.AddDate(0, 0, offset)
				if absences[plan.PatientNumber][date.Format("2006-01-02")] {
					continue
				}
				if cfg.dayAt(date).Open {
					availableDays++
				}
			}
			if availableDays > 0 && missing*2 >= availableDays {
				signals.TightWindowSeries++
			}
		}
	}
	signals.DeficitPatients = len(deficitPatients)
	for _, count := range seriesByPatient {
		if count > 1 {
			signals.MultiSeriesPatients++
		}
	}
	for room, deficits := range deficitsByRoom {
		if len(deficits) > 1 {
			signals.SharedDeficitRooms++
		}
		owners := placedByRoom[room]
		contended := false
		for needy := range deficits {
			for owner, count := range owners {
				if count > 0 && owner != needy {
					contended = true
					break
				}
			}
			if contended {
				break
			}
		}
		if contended {
			signals.ContendedRooms++
		}
	}

	signals.Score = 3*signals.ContendedRooms + 2*signals.SharedDeficitRooms +
		min(3, signals.TightWindowSeries) + min(2, signals.MultiSeriesPatients)
	switch {
	case signals.Missing == 0:
		signals.Reason = "complete"
	case signals.ContendedRooms > 0:
		signals.Reason = "shared-room-contention"
	case signals.SharedDeficitRooms > 0:
		signals.Reason = "shared-room-deficits"
	case signals.TightWindowSeries > 0:
		signals.Reason = "tight-patient-windows"
	case signals.MultiSeriesPatients > 0:
		signals.Reason = "multiple-series-deficits"
	default:
		signals.Reason = "simple-residual"
	}
	signals.Eligible = signals.Missing > 0 &&
		(signals.ContendedRooms > 0 || signals.SharedDeficitRooms > 0 ||
			signals.TightWindowSeries >= 2 || signals.MultiSeriesPatients > 0)
	return signals
}

// The global exact pass keeps most of its time. When the input-derived
// signals indicate a useful repair, cap that pass so the same request retains
// a small endgame for the neighborhood model and the independent Go audit.
func previewAdaptiveRefinementExactSeconds(seconds int, remaining time.Duration, reserve bool) int {
	if !reserve || remaining <= 5*time.Second {
		return seconds
	}
	maxSolverSeconds := int((remaining - 5*time.Second) / time.Second)
	return min(seconds, max(1, maxSolverSeconds))
}

func previewAdaptiveRefinementSeconds(remaining time.Duration) int {
	// run() reserves two seconds for process startup/serialization; leave one
	// more second for the Go-side full-course audit and response assembly.
	if remaining < 4*time.Second {
		return 0
	}
	return min(4, int((remaining-3*time.Second)/time.Second))
}
