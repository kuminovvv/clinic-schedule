package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

type cpJointBound struct {
	Demand              int    `json:"demand"`
	Status              string `json:"status"`
	Maximum             *int   `json:"maximum"`
	RelaxationIncumbent *int   `json:"relaxationIncumbent"`
	ProvenShortage      *int   `json:"provenShortage"`
}

func cp30JointBound(in referenceInput) (cpJointBound, error) {
	input := optimizerPayload{StartDate: in.start.Format("2006-01-02"), CourseKey: in.start.Format("2006-01-02"), Plans: in.plans, Procedures: in.procedures, Settings: in.cfg, Absences: in.absences}
	for _, s := range in.occupied {
		input.Occupied = append(input.Occupied, optimizerBusySlot{StartAt: s.start.Format("2006-01-02T15:04"), EndAt: s.end.Format("2006-01-02T15:04"), PatientNumber: s.patient, ProcedureID: s.procedureID, SourcePlanDate: s.sourcePlanDate, Room: s.room})
	}
	data, err := json.Marshal(input)
	if err != nil {
		return cpJointBound{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Second)
	defer cancel()
	python := os.Getenv("CLINIC_OPTIMIZER_PYTHON")
	if python == "" {
		python = "python3"
	}
	cmd := exec.CommandContext(ctx, python, "optimizer/cpsat_joint_bound.py")
	cmd.Stdin = bytes.NewReader(data)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return cpJointBound{}, fmt.Errorf("joint bound: %w: %s", err, stderr.String())
	}
	var b cpJointBound
	if err := json.Unmarshal(out, &b); err != nil {
		return b, err
	}
	if b.Demand != mandatoryDemand(in.plans, in.procedures) {
		return b, fmt.Errorf("joint bound demand mismatch")
	}
	if b.Status == "OPTIMAL" {
		if b.Maximum == nil || b.ProvenShortage == nil || *b.Maximum < 0 || *b.Maximum > b.Demand || *b.ProvenShortage != b.Demand-*b.Maximum {
			return b, fmt.Errorf("invalid joint bound proof")
		}
	} else if b.Maximum != nil || b.ProvenShortage != nil {
		return b, fmt.Errorf("unproved joint bound must not report shortage")
	}
	return b, nil
}

func TestCP30JointBounds(t *testing.T) {
	if os.Getenv("CLINIC_CP_30_JOINT_BOUND") != "1" {
		t.Skip("opt-in synthetic joint diagnostic")
	}
	indices := []int{3, 18, 20, 23, 24, 29, 30}
	if raw := os.Getenv("CLINIC_CP_30_JOINT_CASES"); raw != "" {
		indices = nil
		for _, v := range strings.Split(raw, ",") {
			i, err := strconv.Atoi(v)
			if err != nil {
				t.Fatal(err)
			}
			indices = append(indices, i)
		}
	}
	for _, i := range indices {
		in, meta, err := cp30Case(i)
		if err != nil {
			t.Fatal(err)
		}
		began := time.Now()
		b, err := cp30JointBound(in)
		if err != nil {
			t.Fatal(err)
		}
		fingerprint, err := in.fingerprint()
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(struct {
			Case        string `json:"case"`
			InputSHA256 string `json:"inputSHA256"`
			cpJointBound
			Seconds float64 `json:"seconds"`
		}{meta.Case, fingerprint, b, time.Since(began).Seconds()})
		if err != nil {
			t.Fatal(err)
		}
		fmt.Printf("JOINT_BOUND_JSON %s\n", data)
	}
}

// The independent time-indexed Boolean model uses neither compact intervals
// nor room-relaxation cuts. Restrict the proof to the exact synthetic inputs.
func TestCP30GridProof(t *testing.T) {
	raw := os.Getenv("CLINIC_CP_30_GRID_CASE")
	if raw == "" {
		t.Skip("opt-in independent grid diagnostic")
	}
	index, err := strconv.Atoi(raw)
	if err != nil {
		t.Fatal(err)
	}
	in, meta, err := cp30Case(index)
	if err != nil {
		t.Fatal(err)
	}
	input := optimizerPayload{StartDate: in.start.Format("2006-01-02"), CourseKey: in.start.Format("2006-01-02"), Plans: in.plans, Procedures: in.procedures, Settings: in.cfg, Absences: in.absences}
	rooms := []string{}
	for _, p := range in.procedures {
		rooms = append(rooms, p.Room)
	}
	for _, s := range in.occupied {
		input.Occupied = append(input.Occupied, optimizerBusySlot{StartAt: s.start.Format("2006-01-02T15:04"), EndAt: s.end.Format("2006-01-02T15:04"), PatientNumber: s.patient, ProcedureID: s.procedureID, SourcePlanDate: s.sourcePlanDate, Room: s.room})
		rooms = append(rooms, s.room)
	}
	for _, a := range rooms {
		for _, b := range rooms {
			if (a == b) != sameRoom(a, b) {
				t.Fatal("grid proof room equivalence mismatch")
			}
		}
	}
	payload, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	fingerprint, err := in.fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	python := os.Getenv("CLINIC_OPTIMIZER_PYTHON")
	if python == "" {
		python = "python3"
	}
	cmd := exec.CommandContext(ctx, python, "optimizer/cpsat_grid_exact.py")
	cmd.Stdin = bytes.NewReader(payload)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	started := time.Now()
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("grid proof: %v: %s", err, stderr.String())
	}
	var info struct {
		Status       string          `json:"optimizerStatus"`
		Hash         string          `json:"inputSHA256"`
		Demand       int             `json:"demand"`
		Placed       *int            `json:"scheduledCount"`
		Maximum      *int            `json:"maximum"`
		Appointments []optimizedSlot `json:"appointments"`
	}
	if err = json.Unmarshal(out, &info); err != nil {
		t.Fatal(err)
	}
	if info.Hash != fingerprint || info.Demand != meta.Demand {
		t.Fatal("grid proof input mismatch")
	}
	if info.Status == "OPTIMAL" || info.Status == "FEASIBLE" {
		result, err := validateOptimizedSchedule(in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences, info.Appointments)
		if err != nil {
			t.Fatal(err)
		}
		if err = referenceValidate(in, result); err != nil {
			t.Fatal(err)
		}
		if info.Placed == nil || *info.Placed != result.ScheduledCount {
			t.Fatal("grid proof count mismatch")
		}
		if info.Status == "OPTIMAL" {
			if info.Maximum == nil || *info.Maximum != result.ScheduledCount {
				t.Fatal("invalid exact proof")
			}
		} else if info.Maximum != nil {
			t.Fatal("FEASIBLE is not an exact proof")
		}
		if dir := os.Getenv("CLINIC_CP_30_CERTIFICATE_DIR"); dir != "" {
			if err = cp30WriteCertificate(dir, in, meta.Case, result); err != nil {
				t.Fatal(err)
			}
		}
	} else if info.Maximum != nil || info.Placed != nil {
		t.Fatal("unproved grid diagnostic returned a count")
	}
	data, err := json.Marshal(struct {
		Case    string  `json:"case"`
		Hash    string  `json:"inputSHA256"`
		Demand  int     `json:"demand"`
		Status  string  `json:"status"`
		Placed  *int    `json:"placed"`
		Maximum *int    `json:"maximum"`
		Seconds float64 `json:"seconds"`
	}{meta.Case, fingerprint, meta.Demand, info.Status, info.Placed, info.Maximum, time.Since(started).Seconds()})
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("GRID_PROOF_JSON %s\n", data)
}
