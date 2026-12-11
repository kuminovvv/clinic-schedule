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

type cpCombinedBoundResult struct {
	cpPatientBoundResult
	DecisionStatus          string          `json:"decisionStatus,omitempty"`
	TestedTarget            *int            `json:"testedTarget,omitempty"`
	SegmentCoupling         bool            `json:"segmentCoupling"`
	OrderWindows            bool            `json:"orderWindows"`
	Incumbent               *int            `json:"relaxationIncumbent"`
	IndependentPatientUpper int             `json:"independentPatientUpper"`
	IndependentRoomUpper    int             `json:"independentRoomUpper"`
	Rooms                   json.RawMessage `json:"rooms"`
	ModelSeconds            float64         `json:"modelSeconds"`
	SolveSeconds            float64         `json:"solveSeconds"`
}

func cp30CombinedBound(in referenceInput) (cpCombinedBoundResult, error) {
	return cp30CombinedBoundContext(context.Background(), in)
}

func cp30CombinedBoundContext(parent context.Context, in referenceInput) (cpCombinedBoundResult, error) {
	data, err := cpPatientBoundPayload(in)
	if err != nil {
		return cpCombinedBoundResult{}, err
	}
	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	python := os.Getenv("CLINIC_OPTIMIZER_PYTHON")
	if python == "" {
		python = "python3"
	}
	script := filepath.Join("optimizer", "cpsat_combined_pattern_bound.py")
	if _, err := os.Stat(script); os.IsNotExist(err) {
		script = filepath.Join("..", "..", script)
	}
	cmd := exec.CommandContext(ctx, python, "-B", script)
	if image := os.Getenv("CLINIC_CP_PATIENT_BOUND_DOCKER_IMAGE"); image != "" {
		dir, err := filepath.Abs(filepath.Dir(script))
		if err != nil {
			return cpCombinedBoundResult{}, err
		}
		budget := os.Getenv("CLINIC_CP_COMBINED_BOUND_SECONDS")
		if budget == "" {
			budget = "5"
		}
		patientBudget := os.Getenv("CLINIC_CP_PATIENT_BOUND_SECONDS")
		if patientBudget == "" {
			patientBudget = "1"
		}
		cmd = exec.CommandContext(ctx, "docker", "run", "--rm", "-i", "--pull=never",
			"--network", "none", "--read-only", "--cpus", "1",
			"--mount", "type=bind,source="+dir+",target=/audit,readonly",
			"-e", "CLINIC_CP_COMBINED_BOUND_SECONDS="+budget,
			"-e", "CLINIC_CP_PATIENT_BOUND_SECONDS="+patientBudget,
			"-e", "CLINIC_CP_COMBINED_BOUND_TARGET="+os.Getenv("CLINIC_CP_COMBINED_BOUND_TARGET"),
			"-e", "CLINIC_CP_COMBINED_BOUND_SEGMENTS="+os.Getenv("CLINIC_CP_COMBINED_BOUND_SEGMENTS"),
			"-e", "CLINIC_CP_COMBINED_BOUND_ORDER_WINDOWS="+os.Getenv("CLINIC_CP_COMBINED_BOUND_ORDER_WINDOWS"),
			"-w", "/audit", image, "python3", "-B", "cpsat_combined_pattern_bound.py")
	}
	cmd.Stdin = bytes.NewReader(data)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return cpCombinedBoundResult{}, fmt.Errorf("combined bound: %w: %s", err, stderr.String())
	}
	var b cpCombinedBoundResult
	if err := json.Unmarshal(out, &b); err != nil {
		return b, err
	}
	if b.Demand != mandatoryDemand(in.plans, in.procedures) || b.Upper < 0 ||
		b.Upper > b.IndependentPatientUpper || b.Upper > b.IndependentRoomUpper ||
		b.IndependentPatientUpper > b.Demand || b.IndependentRoomUpper > b.Demand ||
		b.ProvenShortage != b.Demand-b.Upper {
		return b, fmt.Errorf("invalid combined bound totals")
	}
	switch b.Status {
	case "INFEASIBLE":
		if b.TestedTarget == nil || b.DecisionStatus != "INFEASIBLE" ||
			b.Maximum != nil || b.Incumbent != nil ||
			b.Upper != min(*b.TestedTarget-1, b.IndependentPatientUpper, b.IndependentRoomUpper) {
			return b, fmt.Errorf("invalid infeasible decision proof")
		}
	case "OPTIMAL":
		if b.TestedTarget != nil || b.Maximum == nil || b.Incumbent == nil || *b.Maximum != b.Upper || *b.Incumbent != b.Upper {
			return b, fmt.Errorf("invalid exact combined bound")
		}
	case "FEASIBLE":
		if b.Maximum != nil || b.Incumbent == nil || *b.Incumbent < 0 || *b.Incumbent > b.Upper {
			return b, fmt.Errorf("invalid incomplete combined bound")
		}
	case "UNKNOWN":
		if b.Maximum != nil || b.Incumbent != nil || b.Upper != min(b.IndependentPatientUpper, b.IndependentRoomUpper) {
			return b, fmt.Errorf("invalid unknown combined bound")
		}
	default:
		return b, fmt.Errorf("unexpected status: %s", b.Status)
	}
	return b, nil
}

func TestCP30CombinedPatternBounds(t *testing.T) {
	if os.Getenv("CLINIC_CP_30_COMBINED_BOUND") != "1" {
		t.Skip("opt-in synthetic combined pattern diagnostic")
	}
	cases := []int{20, 30, 23, 24, 29}
	if raw := os.Getenv("CLINIC_CP_PATIENT_BOUND_CASES"); raw != "" {
		cases = nil
		for _, item := range strings.Split(raw, ",") {
			i, err := strconv.Atoi(item)
			if err != nil {
				t.Fatal(err)
			}
			cases = append(cases, i)
		}
	}
	for _, i := range cases {
		in, meta, err := cp30Case(i)
		if err != nil {
			t.Fatal(err)
		}
		began := time.Now()
		b, err := cp30CombinedBound(in)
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
			cpCombinedBoundResult
			Seconds float64 `json:"seconds"`
		}{meta.Case, fingerprint, b, time.Since(began).Seconds()})
		if err != nil {
			t.Fatal(err)
		}
		fmt.Printf("COMBINED_BOUND_JSON %s\n", data)
	}
}
