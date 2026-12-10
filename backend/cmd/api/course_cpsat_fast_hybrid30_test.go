package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

type cp30HybridPatientMetrics struct {
	Covered  int
	Incomplete int
	WorstNum int
	WorstDen int
	WorstPct float64
}

func cp30HybridMetrics(plans []patientPlan, catalog map[string]procedure, result scheduleResponse) cp30HybridPatientMetrics {
	placed := map[int]int{}
	for _, appointment := range result.Appointments {
		if appointment.PatientNumber != nil {
			placed[*appointment.PatientNumber]++
		}
	}
	metrics := cp30HybridPatientMetrics{WorstDen: 1}
	haveWorst := false
	for _, plan := range plans {
		demand := mandatoryDemand([]patientPlan{plan}, catalog)
		if demand <= 0 {
			continue
		}
		count := placed[plan.PatientNumber]
		if count > 0 {
			metrics.Covered++
		}
		if count < demand {
			metrics.Incomplete++
		}
		if !haveWorst || count*metrics.WorstDen < metrics.WorstNum*demand {
			metrics.WorstNum, metrics.WorstDen = count, demand
			haveWorst = true
		}
	}
	if haveWorst {
		metrics.WorstPct = 100 * float64(metrics.WorstNum) / float64(metrics.WorstDen)
	}
	return metrics
}

// Preserve the production priority: mandatory count, patient coverage,
// exact-rational worst-patient completion, then within-day comfort.
func cp30HybridBetter(plans []patientPlan, catalog map[string]procedure, cfg settings, candidate, incumbent scheduleResponse) bool {
	if candidate.ScheduledCount != incumbent.ScheduledCount {
		return candidate.ScheduledCount > incumbent.ScheduledCount
	}
	a := cp30HybridMetrics(plans, catalog, candidate)
	b := cp30HybridMetrics(plans, catalog, incumbent)
	if a.Covered != b.Covered {
		return a.Covered > b.Covered
	}
	left, right := a.WorstNum*b.WorstDen, b.WorstNum*a.WorstDen
	if left != right {
		return left > right
	}
	qa, errA := cpSnapshotQuality(candidate.Appointments, cfg)
	qb, errB := cpSnapshotQuality(incumbent.Appointments, cfg)
	return errA == nil && errB == nil && qa.GapTotal < qb.GapTotal
}

func cp30HybridErrorClass(err error) string {
	if err == nil {
		return ""
	}
	message := strings.ToLower(err.Error())
	if errors.Is(err, context.DeadlineExceeded) || strings.Contains(message, "deadline exceeded") || strings.Contains(message, "timed out") {
		return "timeout"
	}
	if strings.Contains(message, "killed") || strings.Contains(message, "signal:") || strings.Contains(message, "exit status") {
		return "process_error"
	}
	return "solver_or_validation_error"
}

// TestCP30FastCPHybrid compares the actual fast production path with a
// 60-second-capable CP-SAT search seeded by the fast schedule as a soft hint.
// Each candidate is independently audited; the hint never fixes appointments.
func TestCP30FastCPHybrid(t *testing.T) {
	rawCase := os.Getenv("CLINIC_CP_30_CASE")
	if rawCase == "" {
		t.Skip("explicit one-of-thirty synthetic course required")
	}
	index, err := strconv.Atoi(rawCase)
	if err != nil {
		t.Fatal(err)
	}
	seconds := 60
	if raw := os.Getenv("CLINIC_CP_30_CPSAT_SECONDS"); raw != "" {
		seconds, err = strconv.Atoi(raw)
		if err != nil || seconds < 1 || seconds > 60 {
			t.Fatal("CP-SAT benchmark budget must be from 1 to 60 seconds")
		}
	}
	in, meta, err := cp30Case(index)
	if err != nil {
		t.Fatal(err)
	}
	total := meta.Demand
	started := time.Now()

	fastStarted := time.Now()
	fast, err := createCourseScheduleFastAttempt(context.Background(), in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences, nil)
	if err != nil {
		t.Fatalf("fast scheduler failed: %v", err)
	}
	fast, err = finishMandatoryCourseSearch(context.Background(), in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences, fast)
	if err != nil {
		t.Fatalf("fast production completion failed: %v", err)
	}
	fastSeconds := time.Since(fastStarted).Seconds()
	if err := referenceValidate(in, fast); err != nil {
		t.Fatalf("fast independent clinical audit failed: %v", err)
	}
	if fast.ScheduledCount+fast.UnscheduledCount != total {
		t.Fatal("fast returned inconsistent mandatory counts")
	}
	fastQuality, err := cpSnapshotQuality(fast.Appointments, in.cfg)
	if err != nil {
		t.Fatalf("fast quality metrics failed: %v", err)
	}
	fastPatients := cp30HybridMetrics(in.plans, in.procedures, fast)

	// Compute only independently proven room caps. A timeout is unknown, not a
	// shortage proof; a later valid schedule always overrides a contradicted cap.
	boundStarted := time.Now()
	boundCtx, stopBounds := context.WithTimeout(context.Background(), 6*time.Second)
	bounds, boundErr := cpBenchmarkRoomBounds(boundCtx, in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences)
	stopBounds()
	boundSeconds := time.Since(boundStarted).Seconds()
	upper, boundStatus := total, "unavailable"
	caps := map[string]int{}
	if boundErr == nil {
		if value, boundCalcErr := cpBenchmarkUpperCount(total, bounds); boundCalcErr == nil {
			upper, boundStatus = value, "proven_room_relaxation"
			for _, bound := range bounds {
				if bound.Status == "OPTIMAL" && bound.Maximum != nil && *bound.Maximum >= 0 {
					caps[bound.Room] = *bound.Maximum
				}
			}
		} else {
			boundStatus = "invalid_diagnostic"
		}
	}
	if fast.ScheduledCount > upper {
		upper, caps, boundStatus = total, map[string]int{}, "contradicted_by_fast_candidate"
	}
	capJSON, err := json.Marshal(caps)
	if err != nil {
		t.Fatal(err)
	}

	// Keep every CP-SAT setting local to this isolated test process. The Go
	// candidate is passed as a search hint only; the solver may move every slot.
	t.Setenv("CLINIC_CP_SECONDS", strconv.Itoa(seconds))
	t.Setenv("CLINIC_CP_WORKERS", "4")
	t.Setenv("CLINIC_CP_SEARCH_FULL_ONLY", "0")
	t.Setenv("CLINIC_CP_SEARCH_MAX_ONLY", "1")
	t.Setenv("CLINIC_CP_SEARCH_ROOM_BOUNDS", "0")
	t.Setenv("CLINIC_CP_SEARCH_CACHED_ROOM_CAPS", string(capJSON))
	t.Setenv("CLINIC_CP_SEARCH_DATE_TIME", "0")
	t.Setenv("CLINIC_CP_SEARCH_NEIGHBORHOOD", "")
	t.Setenv("CLINIC_CP_SEARCH_PACKING", "1")
	t.Setenv("CLINIC_CP_SEARCH_SEED", "1")
	var solverInfo optimizerResult
	cpStarted := time.Now()
	cpCtx, stopCP := context.WithTimeout(context.Background(), time.Duration(seconds+10)*time.Second)
	cpCandidate, cpErr := createCourseScheduleCPTrial(cpCtx, in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences, fast.Appointments, time.Duration(seconds+10)*time.Second, &solverInfo)
	stopCP()
	cpSeconds := time.Since(cpStarted).Seconds()
	cpAccepted, cpPlaced, cpErrorClass := false, -1, cp30HybridErrorClass(cpErr)
	cpQuality := cpQuality{}
	cpPatients := cp30HybridPatientMetrics{WorstDen: 1}
	if cpErr == nil {
		if auditErr := referenceValidate(in, cpCandidate); auditErr == nil {
			cpAccepted, cpPlaced = true, cpCandidate.ScheduledCount
			cpQuality, err = cpSnapshotQuality(cpCandidate.Appointments, in.cfg)
			if err != nil {
				t.Fatalf("CP-SAT quality metrics failed: %v", err)
			}
			cpPatients = cp30HybridMetrics(in.plans, in.procedures, cpCandidate)
			if cpCandidate.ScheduledCount > upper {
				upper, caps, boundStatus = total, map[string]int{}, "contradicted_by_cpsat_candidate"
			}
		} else {
			cpErrorClass = "independent_audit_failed"
		}
	}

	selected, selectedOptimizer := fast, "fast"
	if cpAccepted && cp30HybridBetter(in.plans, in.procedures, in.cfg, cpCandidate, fast) {
		selected, selectedOptimizer = cpCandidate, "fast+cp-sat"
	}
	if err := referenceValidate(in, selected); err != nil {
		t.Fatalf("selected schedule independent clinical audit failed: %v", err)
	}
	selectedQuality, err := cpSnapshotQuality(selected.Appointments, in.cfg)
	if err != nil {
		t.Fatalf("selected quality metrics failed: %v", err)
	}
	selectedPatients := cp30HybridMetrics(in.plans, in.procedures, selected)
	fingerprint, err := in.fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("CLINIC_CP_30_CERTIFICATE_DIR"); dir != "" {
		if err := cp30WriteCertificate(dir, in, meta.Case+".fast", fast); err != nil {
			t.Fatal(err)
		}
		if cpAccepted {
			if err := cp30WriteCertificate(dir, in, meta.Case+".cpsat", cpCandidate); err != nil {
				t.Fatal(err)
			}
		}
		if err := cp30WriteCertificate(dir, in, meta.Case, selected); err != nil {
			t.Fatal(err)
		}
	}
	output := struct {
		cp30Meta
		InputSHA256             string  `json:"inputSHA256"`
		FastPlaced              int     `json:"fastPlaced"`
		FastMissing             int     `json:"fastMissing"`
		FastSearchStatus        string  `json:"fastSearchStatus"`
		FastWallSeconds         float64 `json:"fastWallSeconds"`
		FastCoveredPatients     int     `json:"fastCoveredPatients"`
		FastIncompletePatients  int     `json:"fastIncompletePatients"`
		FastWorstPatientNum     int     `json:"fastWorstPatientNumerator"`
		FastWorstPatientDen     int     `json:"fastWorstPatientDenominator"`
		FastWorstPatientPct     float64 `json:"fastWorstPatientPercent"`
		FastMeanGap             float64 `json:"fastMeanGapMinutes"`
		FastP90Gap              int     `json:"fastP90GapMinutes"`
		FastTotalGap            int     `json:"fastTotalGapMinutes"`
		CPSATBudgetSeconds      int     `json:"cpSatBudgetSeconds"`
		CPSATAccepted            bool    `json:"cpSatAccepted"`
		CPSATPlaced              int     `json:"cpSatPlaced"`
		CPSATErrorClass          string  `json:"cpSatErrorClass,omitempty"`
		CPSATStatus              string  `json:"cpSatStatus,omitempty"`
		CPSATFullStatus          string  `json:"cpSatFullStatus,omitempty"`
		CPSATSearchPhase         string  `json:"cpSatSearchPhase,omitempty"`
		CPSATHintPlaced          int     `json:"cpSatHintPlaced"`
		CPSATBestObjectiveBound  float64 `json:"cpSatBestObjectiveBound"`
		CPSATWallSeconds         float64 `json:"cpSatWallSeconds"`
		CPSATModelSeconds        float64 `json:"cpSatModelSeconds"`
		CPSATSolveSeconds        float64 `json:"cpSatSolveSeconds"`
		CPSATCoveredPatients     int     `json:"cpSatCoveredPatients"`
		CPSATIncompletePatients  int     `json:"cpSatIncompletePatients"`
		CPSATWorstPatientNum     int     `json:"cpSatWorstPatientNumerator"`
		CPSATWorstPatientDen     int     `json:"cpSatWorstPatientDenominator"`
		CPSATWorstPatientPct     float64 `json:"cpSatWorstPatientPercent"`
		CPSATMeanGap             float64 `json:"cpSatMeanGapMinutes"`
		CPSATP90Gap              int     `json:"cpSatP90GapMinutes"`
		CPSATTotalGap            int     `json:"cpSatTotalGapMinutes"`
		SelectedOptimizer        string  `json:"selectedOptimizer"`
		SelectedPlaced           int     `json:"selectedPlaced"`
		SelectedMissing          int     `json:"selectedMissing"`
		SelectedSearchStatus     string  `json:"selectedSearchStatus"`
		SelectedCoveredPatients  int     `json:"selectedCoveredPatients"`
		SelectedIncomplete       int     `json:"selectedIncompletePatients"`
		SelectedWorstPatientNum  int     `json:"selectedWorstPatientNumerator"`
		SelectedWorstPatientDen  int     `json:"selectedWorstPatientDenominator"`
		SelectedWorstPatientPct  float64 `json:"selectedWorstPatientPercent"`
		SelectedMeanGap          float64 `json:"selectedMeanGapMinutes"`
		SelectedP90Gap           int     `json:"selectedP90GapMinutes"`
		SelectedTotalGap         int     `json:"selectedTotalGapMinutes"`
		Upper                    int     `json:"upper"`
		UpperStatus              string  `json:"upperStatus"`
		ProvenShortage           int     `json:"provenShortage"`
		Unresolved               int     `json:"unresolved"`
		RoomBoundSeconds         float64 `json:"roomBoundSeconds"`
		WallSeconds              float64 `json:"wallSeconds"`
	}{
		cp30Meta: meta, InputSHA256: fingerprint,
		FastPlaced: fast.ScheduledCount, FastMissing: fast.UnscheduledCount, FastSearchStatus: fast.SearchStatus,
		FastWallSeconds: fastSeconds, FastCoveredPatients: fastPatients.Covered, FastIncompletePatients: fastPatients.Incomplete,
		FastWorstPatientNum: fastPatients.WorstNum, FastWorstPatientDen: fastPatients.WorstDen, FastWorstPatientPct: fastPatients.WorstPct,
		FastMeanGap: fastQuality.GapMean, FastP90Gap: fastQuality.GapP90, FastTotalGap: fastQuality.GapTotal,
		CPSATBudgetSeconds: seconds, CPSATAccepted: cpAccepted, CPSATPlaced: cpPlaced, CPSATErrorClass: cpErrorClass,
		CPSATStatus: solverInfo.OptimizerStatus, CPSATFullStatus: solverInfo.FullStatus, CPSATSearchPhase: solverInfo.SearchPhase,
		CPSATHintPlaced: solverInfo.HintPlaced, CPSATBestObjectiveBound: solverInfo.BestObjectiveBound,
		CPSATWallSeconds: cpSeconds, CPSATModelSeconds: solverInfo.ModelSeconds, CPSATSolveSeconds: solverInfo.SolveSeconds,
		CPSATCoveredPatients: cpPatients.Covered, CPSATIncompletePatients: cpPatients.Incomplete,
		CPSATWorstPatientNum: cpPatients.WorstNum, CPSATWorstPatientDen: cpPatients.WorstDen, CPSATWorstPatientPct: cpPatients.WorstPct,
		CPSATMeanGap: cpQuality.GapMean, CPSATP90Gap: cpQuality.GapP90, CPSATTotalGap: cpQuality.GapTotal,
		SelectedOptimizer: selectedOptimizer, SelectedPlaced: selected.ScheduledCount, SelectedMissing: selected.UnscheduledCount,
		SelectedSearchStatus: selected.SearchStatus, SelectedCoveredPatients: selectedPatients.Covered,
		SelectedIncomplete: selectedPatients.Incomplete, SelectedWorstPatientNum: selectedPatients.WorstNum,
		SelectedWorstPatientDen: selectedPatients.WorstDen, SelectedWorstPatientPct: selectedPatients.WorstPct,
		SelectedMeanGap: selectedQuality.GapMean, SelectedP90Gap: selectedQuality.GapP90, SelectedTotalGap: selectedQuality.GapTotal,
		Upper: upper, UpperStatus: boundStatus, ProvenShortage: total - upper, Unresolved: max(0, upper-selected.ScheduledCount),
		RoomBoundSeconds: boundSeconds, WallSeconds: time.Since(started).Seconds(),
	}
	data, err := json.Marshal(output)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("BENCH30_HYBRID_JSON %s\n", data)
}
