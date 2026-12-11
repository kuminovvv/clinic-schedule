package main

import (
	"bytes"
	"context"
	"crypto/sha256"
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

// Build only from cp30Case, never an application or database payload. Exact
// room strings are safe as resource keys iff Go's room equality agrees on
// every pair. All other restrictions are independently enforced in Python.
func cp30GridPayload(in referenceInput) ([]byte, error) {
	rooms := []string{}
	patients := map[int]bool{}
	key := in.start.Format("2006-01-02")
	for _, plan := range in.plans {
		if plan.CourseKey != key || patients[plan.PatientNumber] {
			return nil, fmt.Errorf("unexpected course or duplicate patient")
		}
		patients[plan.PatientNumber] = true
		if err := validateCoursePrerequisites(plan, in.procedures); err != nil {
			return nil, err
		}
	}
	for _, p := range in.procedures {
		rooms = append(rooms, p.Room)
		if p.IsOptional || p.DurationMinutes+p.PreparationMinutes <= 0 ||
			(p.DurationMinutes+p.PreparationMinutes)%10 != 0 {
			return nil, fmt.Errorf("nonmandatory or non-grid combined duration")
		}
	}
	if in.cfg.TimeStepMinutes != 10 {
		return nil, fmt.Errorf("expected ten-minute fixture grid")
	}
	input := optimizerPayload{StartDate: key, CourseKey: key, Plans: in.plans,
		Procedures: in.procedures, Settings: in.cfg, Absences: in.absences}
	for _, s := range in.occupied {
		if s.patient == nil || patients[*s.patient] || s.sourcePlanDate == "" ||
			s.sourcePlanDate == key || s.procedureID != "" ||
			s.start.Second() != 0 || s.start.Nanosecond() != 0 ||
			s.end.Second() != 0 || s.end.Nanosecond() != 0 {
			return nil, fmt.Errorf("expected external minute-precision room-only occupancy")
		}
		rooms = append(rooms, s.room)
		input.Occupied = append(input.Occupied, optimizerBusySlot{
			StartAt: s.start.Format("2006-01-02T15:04"), EndAt: s.end.Format("2006-01-02T15:04"),
			PatientNumber: s.patient, ProcedureID: s.procedureID, SourcePlanDate: s.sourcePlanDate, Room: s.room,
		})
	}
	for _, a := range rooms {
		if a == "" || strings.TrimSpace(a) != a {
			return nil, fmt.Errorf("noncanonical room")
		}
		for _, b := range rooms {
			if sameRoom(a, b) != (a == b) {
				return nil, fmt.Errorf("raw room equality differs from Go")
			}
		}
	}
	return json.Marshal(input)
}

func TestCP30GridExactGuards(t *testing.T) {
	for i := 1; i <= 30; i++ {
		in, meta, err := cp30Case(i)
		if err != nil {
			t.Fatal(err)
		}
		payload, err := cp30GridPayload(in)
		if err != nil {
			t.Fatalf("%s: %v", meta.Case, err)
		}
		digest, err := in.fingerprint()
		if err != nil || digest != fmt.Sprintf("%x", sha256.Sum256(payload)) {
			t.Fatalf("%s: payload mismatch: %v", meta.Case, err)
		}
	}
}

func TestCP30GridExact(t *testing.T) {
	raw := os.Getenv("CLINIC_CP_GRID_CASE")
	if raw == "" {
		t.Skip("opt-in independent exact grid diagnostic")
	}
	index, err := strconv.Atoi(raw)
	if err != nil {
		t.Fatal(err)
	}
	in, meta, err := cp30Case(index)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := cp30GridPayload(in)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := in.fingerprint()
	if err != nil || digest != fmt.Sprintf("%x", sha256.Sum256(payload)) {
		t.Fatalf("fixture fingerprint mismatch: %v", err)
	}
	python := os.Getenv("CLINIC_OPTIMIZER_PYTHON")
	if python == "" {
		python = "python3"
	}
	script := filepath.Join("optimizer", "cpsat_grid_exact.py")
	if _, err := os.Stat(script); err != nil {
		script = filepath.Join("..", "..", script)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, script)
	cmd.Stdin = bytes.NewReader(payload)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	began := time.Now()
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("grid exact solver: %v: %s", err, stderr.String())
	}
	var result struct {
		optimizerResult
		InputSHA256   string  `json:"inputSHA256"`
		Demand        int     `json:"demand"`
		Placed        *int    `json:"scheduledCount"`
		Missing       *int    `json:"unscheduledCount"`
		Maximum       *int    `json:"maximum"`
		Variables     int     `json:"variables"`
		Constraints   int     `json:"constraints"`
		StartOptions  int     `json:"startOptions"`
		Workers       int     `json:"workers"`
		BudgetSeconds float64 `json:"budgetSeconds"`
		Seed          int     `json:"seed"`
	}
	if err := json.Unmarshal(out, &result); err != nil {
		t.Fatal(err)
	}
	if result.InputSHA256 != digest || result.Demand != meta.Demand {
		t.Fatal("grid diagnostic input hash or demand mismatch")
	}
	audited := false
	switch result.OptimizerStatus {
	case "OPTIMAL", "FEASIBLE":
		if result.Placed == nil || result.Missing == nil || *result.Placed != len(result.Appointments) ||
			*result.Placed < 0 || *result.Missing < 0 || *result.Placed+*result.Missing != meta.Demand {
			t.Fatal("invalid incumbent counts")
		}
		if result.OptimizerStatus == "OPTIMAL" {
			if result.Maximum == nil || *result.Maximum != *result.Placed ||
				result.BestObjectiveBound != float64(*result.Placed) {
				t.Fatal("invalid global optimal result")
			}
		} else if result.Maximum != nil {
			t.Fatal("FEASIBLE does not prove a maximum")
		}
		candidate, err := validateOptimizedSchedule(in.start, in.plans, in.procedures, in.cfg,
			in.occupied, in.absences, result.Appointments)
		if err != nil {
			t.Fatal(err)
		}
		if err := referenceValidate(in, candidate); err != nil {
			t.Fatal(err)
		}
		if candidate.ScheduledCount != *result.Placed || candidate.UnscheduledCount != *result.Missing {
			t.Fatal("audited counts differ")
		}
		audited = true
	case "UNKNOWN":
		if result.Maximum != nil || result.Placed != nil || result.Missing != nil || len(result.Appointments) != 0 {
			t.Fatal("UNKNOWN must not claim an incumbent or proof")
		}
	default:
		t.Fatalf("unexpected solver status: %s", result.OptimizerStatus)
	}
	summary := struct {
		Case          string  `json:"case"`
		Hash          string  `json:"inputSHA256"`
		Status        string  `json:"status"`
		Demand        int     `json:"demand"`
		Placed        *int    `json:"placed"`
		Maximum       *int    `json:"maximum"`
		Bound         float64 `json:"bestObjectiveBound"`
		Audited       bool    `json:"audited"`
		Seconds       float64 `json:"wallSeconds"`
		ModelSeconds  float64 `json:"modelSeconds"`
		SolveSeconds  float64 `json:"solveSeconds"`
		StartOptions  int     `json:"startOptions"`
		Variables     int     `json:"variables"`
		Constraints   int     `json:"constraints"`
		Workers       int     `json:"workers"`
		BudgetSeconds float64 `json:"budgetSeconds"`
		Seed          int     `json:"seed"`
	}{
		meta.Case, digest, result.OptimizerStatus, meta.Demand, result.Placed, result.Maximum,
		result.BestObjectiveBound, audited, time.Since(began).Seconds(), result.ModelSeconds,
		result.SolveSeconds, result.StartOptions, result.Variables, result.Constraints,
		result.Workers, result.BudgetSeconds, result.Seed,
	}
	row, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("CLINIC_CP_GRID_RESULT_DIR"); dir != "" {
		artifact, err := json.MarshalIndent(struct {
			Summary json.RawMessage `json:"summary"`
			Solver  json.RawMessage `json:"solver"`
		}{row, out}, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(filepath.Join(dir, meta.Case+".json"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if err != nil {
			t.Fatal(err)
		}
		_, writeErr := f.Write(artifact)
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		if writeErr != nil {
			t.Fatal(writeErr)
		}
	}
	fmt.Printf("GRID_EXACT_JSON %s\n", row)
}
