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

type cpPatientBoundRow struct {
	PatientNumber  int     `json:"patientNumber"`
	Demand         int     `json:"demand"`
	Status         string  `json:"status"`
	Maximum        *int    `json:"maximum"`
	Upper          int     `json:"upper"`
	Incumbent      *int    `json:"relaxationIncumbent"`
	ProvenShortage int     `json:"provenShortage"`
	Seconds        float64 `json:"seconds"`
}

type cpPatientBoundResult struct {
	Demand         int                 `json:"demand"`
	Status         string              `json:"status"`
	Maximum        *int                `json:"maximum"`
	Upper          int                 `json:"upper"`
	ProvenShortage int                 `json:"provenShortage"`
	Patients       []cpPatientBoundRow `json:"patients"`
}

func cpPatientBoundPayload(in referenceInput) ([]byte, error) {
	input := struct {
		optimizerPayload
		RoomKeysCanonical bool `json:"roomKeysCanonical"`
	}{
		optimizerPayload: optimizerPayload{
			StartDate:  in.start.Format("2006-01-02"),
			CourseKey:  in.start.Format("2006-01-02"),
			Plans:      in.plans,
			Procedures: make(map[string]procedure, len(in.procedures)),
			Settings:   in.cfg, Absences: in.absences,
		},
		RoomKeysCanonical: true,
	}
	for id, p := range in.procedures {
		p.Room = roomKey(p.Room)
		input.Procedures[id] = p
	}
	for _, p := range in.plans {
		if p.CourseKey != "" && p.CourseKey != input.CourseKey {
			return nil, fmt.Errorf("patient bound requires one course key")
		}
	}
	for _, s := range in.occupied {
		if s.start.Second() != 0 || s.start.Nanosecond() != 0 || s.end.Second() != 0 || s.end.Nanosecond() != 0 {
			return nil, fmt.Errorf("patient bound requires minute-aligned occupancy")
		}
		input.Occupied = append(input.Occupied, optimizerBusySlot{
			StartAt:       s.start.Format("2006-01-02T15:04"),
			EndAt:         s.end.Format("2006-01-02T15:04"),
			PatientNumber: s.patient, ProcedureID: s.procedureID,
			SourcePlanDate: s.sourcePlanDate, Room: roomKey(s.room),
		})
	}
	return json.Marshal(input)
}

func cp30PatientBound(in referenceInput) (cpPatientBoundResult, error) {
	data, err := cpPatientBoundPayload(in)
	if err != nil {
		return cpPatientBoundResult{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	python := os.Getenv("CLINIC_OPTIMIZER_PYTHON")
	if python == "" {
		python = "python3"
	}
	script := filepath.Join("optimizer", "cpsat_patient_bound.py")
	if _, err := os.Stat(script); os.IsNotExist(err) {
		script = filepath.Join("..", "..", script)
	}
	cmd := exec.CommandContext(ctx, python, "-B", script)
	// Optionally run the diagnostic in an already available local image.
	// This avoids rebuilding the benchmark image just to add this test.
	if image := os.Getenv("CLINIC_CP_PATIENT_BOUND_DOCKER_IMAGE"); image != "" {
		dir, err := filepath.Abs(filepath.Dir(script))
		if err != nil {
			return cpPatientBoundResult{}, err
		}
		budget := os.Getenv("CLINIC_CP_PATIENT_BOUND_SECONDS")
		if budget == "" {
			budget = "1"
		}
		cmd = exec.CommandContext(ctx, "docker", "run", "--rm", "-i", "--pull=never",
			"--network", "none", "--read-only", "--cpus", "1",
			"--mount", "type=bind,source="+dir+",target=/audit,readonly",
			"-e", "CLINIC_CP_PATIENT_BOUND_SECONDS="+budget,
			"-e", "CLINIC_CP_PATIENT_BOUND_PATTERNS="+os.Getenv("CLINIC_CP_PATIENT_BOUND_PATTERNS"),
			"-w", "/audit", image, "python3", "-B", "cpsat_patient_bound.py")
	}
	cmd.Stdin = bytes.NewReader(data)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return cpPatientBoundResult{}, fmt.Errorf("patient bound: %w: %s", err, stderr.String())
	}
	var b cpPatientBoundResult
	if err := json.Unmarshal(out, &b); err != nil {
		return b, err
	}
	demandByPatient := map[int]int{}
	for _, p := range in.plans {
		demandByPatient[p.PatientNumber] = mandatoryDemand([]patientPlan{p}, in.procedures)
	}
	total, upper, exact := 0, 0, true
	for _, row := range b.Patients {
		demand, ok := demandByPatient[row.PatientNumber]
		delete(demandByPatient, row.PatientNumber)
		if !ok || row.Demand != demand || row.Upper < 0 || row.Upper > demand ||
			row.ProvenShortage != demand-row.Upper || row.Seconds < 0 {
			return b, fmt.Errorf("invalid patient bound row: %+v", row)
		}
		if row.Status == "OPTIMAL" {
			if row.Maximum == nil || row.Incumbent == nil || *row.Maximum != row.Upper || *row.Incumbent != row.Upper {
				return b, fmt.Errorf("invalid exact patient maximum")
			}
		} else {
			exact = false
			if row.Maximum != nil || (row.Status != "FEASIBLE" && row.Status != "UNKNOWN") ||
				(row.Status == "UNKNOWN" && (row.Incumbent != nil || row.Upper != demand)) ||
				(row.Status == "FEASIBLE" && (row.Incumbent == nil || *row.Incumbent < 0 || *row.Incumbent > row.Upper)) {
				return b, fmt.Errorf("invalid incomplete patient bound")
			}
		}
		total += demand
		upper += row.Upper
	}
	if len(demandByPatient) != 0 || b.Demand != total || b.Upper != upper || b.ProvenShortage != total-upper ||
		(exact && (b.Status != "OPTIMAL" || b.Maximum == nil || *b.Maximum != upper)) ||
		(!exact && (b.Status != "PARTIAL" || b.Maximum != nil)) {
		return b, fmt.Errorf("invalid aggregate patient bound")
	}
	return b, nil
}

func TestCP30PatientBounds(t *testing.T) {
	if os.Getenv("CLINIC_CP_30_PATIENT_BOUND") != "1" {
		t.Skip("opt-in synthetic patient diagnostic")
	}
	cases := []int{3, 20}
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
		b, err := cp30PatientBound(in)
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
			cpPatientBoundResult
			Seconds float64 `json:"seconds"`
		}{meta.Case, fingerprint, b, time.Since(began).Seconds()})
		if err != nil {
			t.Fatal(err)
		}
		fmt.Printf("PATIENT_BOUND_JSON %s\n", data)
	}
}
