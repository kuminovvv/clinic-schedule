package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

type cpFairPatient struct {
	PatientNumber int     `json:"patientNumber"`
	Demand        int     `json:"demand"`
	Placed        int     `json:"placed"`
	Deficit       int     `json:"deficit"`
	Ratio         float64 `json:"ratio"`
}

type cpFairMetrics struct {
	Placed           int             `json:"placed"`
	Patients         []cpFairPatient `json:"patients"`
	WorstNumerator   int             `json:"worstNumerator"`
	WorstDenominator int             `json:"worstDenominator"`
	WorstRatio       float64         `json:"worstRatio"`
	DeficitSquares   int             `json:"deficitSquares"`
	MeanGapMinutes   float64         `json:"meanGapMinutes"`
	P90GapMinutes    int             `json:"p90GapMinutes"`
	TotalGapMinutes  int             `json:"totalGapMinutes"`
	PatientDays      int             `json:"patientDays"`
	MeanSpanMinutes  float64         `json:"meanSpanMinutes"`
}

func cpFairMeasure(in referenceInput, result scheduleResponse) (cpFairMetrics, error) {
	m := cpFairMetrics{Placed: result.ScheduledCount, WorstNumerator: 1, WorstDenominator: 1}
	counts := map[int]int{}
	for _, a := range result.Appointments {
		if a.PatientNumber == nil || a.Optional {
			return m, fmt.Errorf("nonmandatory fairness row")
		}
		counts[*a.PatientNumber]++
	}
	sum := 0
	for _, p := range in.plans {
		demand := 0
		for _, pid := range p.ProcedureIDs {
			if !in.procedures[pid].IsOptional {
				demand += p.ProcedureCounts[pid]
			}
		}
		placed := counts[p.PatientNumber]
		if demand <= 0 || placed > demand {
			return m, fmt.Errorf("invalid patient fairness counts")
		}
		deficit := demand - placed
		m.Patients = append(m.Patients, cpFairPatient{p.PatientNumber, demand, placed, deficit, float64(placed) / float64(demand)})
		m.DeficitSquares += deficit * deficit
		if placed*m.WorstDenominator < m.WorstNumerator*demand {
			m.WorstNumerator, m.WorstDenominator = placed, demand
		}
		sum += placed
	}
	if sum != result.ScheduledCount || sum != len(result.Appointments) {
		return m, fmt.Errorf("patient totals differ")
	}
	m.WorstRatio = float64(m.WorstNumerator) / float64(m.WorstDenominator)
	quality, err := cpSnapshotQuality(result.Appointments, in.cfg)
	if err != nil {
		return m, err
	}
	m.MeanGapMinutes, m.P90GapMinutes, m.TotalGapMinutes = quality.GapMean, quality.GapP90, quality.GapTotal
	m.PatientDays, m.MeanSpanMinutes = quality.PatientDays, quality.SpanMean
	return m, nil
}

// Exact rational comparison; a rounded percentage is not an improvement.
func cpFairAccept(before, after cpFairMetrics) bool {
	return before.Placed == after.Placed &&
		after.WorstNumerator*before.WorstDenominator > before.WorstNumerator*after.WorstDenominator
}

func TestCPFairAcceptance(t *testing.T) {
	before := cpFairMetrics{Placed: 20, WorstNumerator: 8, WorstDenominator: 10}
	for _, trial := range []struct {
		after cpFairMetrics
		want  bool
	}{
		{cpFairMetrics{Placed: 20, WorstNumerator: 81, WorstDenominator: 100}, true},
		{cpFairMetrics{Placed: 21, WorstNumerator: 9, WorstDenominator: 10}, false},
		{cpFairMetrics{Placed: 20, WorstNumerator: 4, WorstDenominator: 5}, false},
		{cpFairMetrics{Placed: 20, WorstNumerator: 79, WorstDenominator: 100}, false},
	} {
		if cpFairAccept(before, trial.after) != trial.want {
			t.Fatal("incorrect fixed-total exact-ratio acceptance")
		}
	}
}

func TestCP30Fairness(t *testing.T) {
	raw := os.Getenv("CLINIC_CP_FAIR_CASES")
	if raw == "" {
		t.Skip("opt-in synthetic fairness experiment")
	}
	root, outDir := os.Getenv("CLINIC_CP_FAIR_INPUT_DIR"), os.Getenv("CLINIC_CP_FAIR_RESULT_DIR")
	if root == "" || outDir == "" {
		t.Fatal("explicit input/output directories required")
	}
	type row struct {
		Case            string          `json:"case"`
		InputSHA256     string          `json:"inputSHA256"`
		SourceRun       string          `json:"sourceRun"`
		Demand          int             `json:"demand"`
		FixedTotal      int             `json:"fixedTotal"`
		Accepted        bool            `json:"accepted"`
		Validated       bool            `json:"validated"`
		Before          cpFairMetrics   `json:"before"`
		After           cpFairMetrics   `json:"after"`
		WallSeconds     float64         `json:"wallSeconds"`
		SolverStatus    string          `json:"solverStatus"`
		Attempts        json.RawMessage `json:"attempts"`
		GreedyTransfers int             `json:"greedyTransfers"`
	}
	var rows []row
	for _, value := range strings.Split(raw, ",") {
		index, err := strconv.Atoi(value)
		if err != nil || (index != 29 && index != 30) {
			t.Fatal("only synthetic courses 29 and 30 supported")
		}
		in, meta, err := cp30Case(index)
		if err != nil {
			t.Fatal(err)
		}
		source, expected := "room_target_from_mask_seed9", 2080
		if index == 30 {
			source, expected = "weighted_mask30_seed11", 2414
			if os.Getenv("CLINIC_CP_FAIR_FINAL30") == "1" {
				source, expected = "focused_segment30_seed19", 2417
			}
		}
		incumbent, err := cp30ReadCertificate(filepath.Join(root, source, meta.Case+".certificate.json"), in, meta.Case, meta.Demand)
		if err != nil || incumbent.ScheduledCount != expected {
			t.Fatalf("invalid incumbent %s: %v", meta.Case, err)
		}
		digest, err := in.fingerprint()
		if err != nil {
			t.Fatal(err)
		}
		before, err := cpFairMeasure(in, incumbent)
		if err != nil {
			t.Fatal(err)
		}
		data, err := cp30GridPayload(in)
		if err != nil {
			t.Fatal(err)
		}
		var payload optimizerPayload
		if err = json.Unmarshal(data, &payload); err != nil {
			t.Fatal(err)
		}
		for _, a := range incumbent.Appointments {
			payload.SearchHint = append(payload.SearchHint, optimizedSlot{PatientNumber: *a.PatientNumber,
				ProcedureID: a.ProcedureID, StartAt: a.StartAt, EndAt: a.EndAt})
		}
		data, err = json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		python := os.Getenv("CLINIC_OPTIMIZER_PYTHON")
		if python == "" {
			python = "python3"
		}
		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
		cmd := exec.CommandContext(ctx, python, "optimizer/cpsat_fairness.py")
		cmd.Stdin = bytes.NewReader(data)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		started := time.Now()
		output, runErr := cmd.Output()
		cancel()
		fmt.Printf("FAIRNESS %s inputSHA256=%s\n%s\n", meta.Case, digest, stderr.String())
		if runErr != nil {
			t.Fatalf("fairness solver error; original retained: %v", runErr)
		}
		var result struct {
			optimizerResult
			ScheduledCount   int             `json:"scheduledCount"`
			UnscheduledCount int             `json:"unscheduledCount"`
			Attempts         json.RawMessage `json:"attempts"`
			GreedyTransfers  int             `json:"greedyTransfers"`
		}
		if err = json.Unmarshal(output, &result); err != nil {
			t.Fatal(err)
		}
		if result.ScheduledCount != expected || len(result.Appointments) != expected ||
			result.ScheduledCount+result.UnscheduledCount != meta.Demand {
			t.Fatal("fairness candidate changed cardinality")
		}
		candidate, err := validateOptimizedSchedule(in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences, result.Appointments)
		if err != nil {
			t.Fatal(err)
		}
		if err = referenceValidate(in, candidate); err != nil {
			t.Fatal(err)
		}
		after, err := cpFairMeasure(in, candidate)
		if err != nil {
			t.Fatal(err)
		}
		accepted := cpFairAccept(before, after)
		if !accepted {
			candidate = incumbent
			after = before
		}
		if err = cp30WriteCertificate(outDir, in, meta.Case, candidate); err != nil {
			t.Fatal(err)
		}
		r := row{meta.Case, digest, source, meta.Demand, expected, accepted, true, before, after,
			time.Since(started).Seconds(), result.OptimizerStatus, result.Attempts, result.GreedyTransfers}
		rows = append(rows, r)
		encoded, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Printf("FAIRNESS_JSON %s\n", encoded)
	}
	data, err := json.MarshalIndent(rows, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(outDir, "results.json"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.Write(append(data, '\n'))
	closeErr := f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
}

// Isolated comfort experiment: preserve every daily assignment and never
// worsen a patient-day. The original fairness certificates remain untouched.
func TestCP30FairnessComfort(t *testing.T) {
	root, outDir := os.Getenv("CLINIC_CP_FAIR_COMFORT_INPUT_DIR"), os.Getenv("CLINIC_CP_FAIR_COMFORT_RESULT_DIR")
	if root == "" || outDir == "" {
		t.Skip("opt-in comfort refinement of fairness certificates")
	}
	t.Setenv("CLINIC_OPTIMIZER_SCRIPT", "optimizer/cpsat_compact.py")
	t.Setenv("CLINIC_CP_TIME_UNIT_MINUTES", "10")
	t.Setenv("CLINIC_CP_SEARCH_PACKING", "1")
	t.Setenv("CLINIC_CP_SEARCH_DAILY_PATTERNS", "0")
	t.Setenv("CLINIC_CP_SEARCH_CACHED_ROOM_CAPS", "")
	t.Setenv("CLINIC_CP_SEARCH_DATE_TIME", "0")
	t.Setenv("CLINIC_CP_WORKERS", "2")
	t.Setenv("CLINIC_CP_SEARCH_SEED", "13")
	type row struct {
		Case                      string        `json:"case"`
		InputSHA256               string        `json:"inputSHA256"`
		SourceRun                 string        `json:"sourceRun"`
		Accepted                  bool          `json:"accepted"`
		Validated                 bool          `json:"validated"`
		DailyAssignmentsPreserved bool          `json:"dailyAssignmentsPreserved"`
		Before                    cpFairMetrics `json:"before"`
		After                     cpFairMetrics `json:"after"`
		WallSeconds               float64       `json:"wallSeconds"`
	}
	var rows []row
	indices, source := []int{29, 30}, "fairness29_30_seed12"
	if os.Getenv("CLINIC_CP_FAIR_FINAL30") == "1" {
		indices, source = []int{30}, "fairness30_2417_seed20"
	}
	for _, index := range indices {
		in, meta, err := cp30Case(index)
		if err != nil {
			t.Fatal(err)
		}
		incumbent, err := cp30ReadCertificate(filepath.Join(root, meta.Case+".certificate.json"), in, meta.Case, meta.Demand)
		if err != nil {
			t.Fatal(err)
		}
		before, err := cpFairMeasure(in, incumbent)
		if err != nil {
			t.Fatal(err)
		}
		wantTotal, wantN, wantD := 2080, 227, 245
		if index == 30 {
			wantTotal, wantN, wantD = 2414, 156, 178
			if os.Getenv("CLINIC_CP_FAIR_FINAL30") == "1" {
				wantTotal, wantN, wantD = 2417, before.WorstNumerator, before.WorstDenominator
			}
		}
		if before.Placed != wantTotal || before.WorstNumerator*wantD != wantN*before.WorstDenominator {
			t.Fatal("unexpected fairness certificate")
		}
		started := time.Now()
		candidate := cpComfortBenchmark(t, in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences, incumbent)
		elapsed := time.Since(started).Seconds()
		if err = referenceValidate(in, candidate); err != nil {
			t.Fatal(err)
		}
		oldGap, newGap, err := cpComfortCompare(incumbent.Appointments, candidate.Appointments)
		if err != nil {
			t.Fatal(err)
		}
		after, err := cpFairMeasure(in, candidate)
		if err != nil {
			t.Fatal(err)
		}
		if before.Placed != after.Placed || before.WorstNumerator*after.WorstDenominator != after.WorstNumerator*before.WorstDenominator ||
			oldGap != before.TotalGapMinutes || newGap != after.TotalGapMinutes || newGap > oldGap ||
			len(before.Patients) != len(after.Patients) {
			t.Fatal("comfort refinement changed fairness or waiting worsened")
		}
		for i, p := range before.Patients {
			if p != after.Patients[i] {
				t.Fatal("patient allocation changed")
			}
		}
		if newGap == oldGap {
			candidate = incumbent
			after = before
		}
		if err = cp30WriteCertificate(outDir, in, meta.Case, candidate); err != nil {
			t.Fatal(err)
		}
		digest, err := in.fingerprint()
		if err != nil {
			t.Fatal(err)
		}
		r := row{meta.Case, digest, source, newGap < oldGap, true, true, before, after, elapsed}
		rows = append(rows, r)
		raw, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Printf("FAIR_COMFORT_JSON %s\n", raw)
	}
	data, err := json.MarshalIndent(rows, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(outDir, "results.json"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.Write(append(data, '\n'))
	closeErr := f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
}
