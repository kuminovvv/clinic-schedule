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

func TestCP30TargetRepair(t *testing.T) {
	raw := os.Getenv("CLINIC_CP_TARGET_CASES")
	if raw == "" {
		t.Skip("opt-in target repair on certified synthetic courses 23 and 24")
	}
	root, outDir := os.Getenv("CLINIC_CP_TARGET_INPUT_DIR"), os.Getenv("CLINIC_CP_TARGET_RESULT_DIR")
	if root == "" || outDir == "" {
		t.Fatal("explicit input and output directories required")
	}
	type row struct {
		cp30Meta
		InputSHA256     string  `json:"inputSHA256"`
		Placed          int     `json:"placed"`
		Missing         int     `json:"missing"`
		Upper           int     `json:"upper"`
		ProvenShortage  int     `json:"provenShortage"`
		Unresolved      int     `json:"unresolved"`
		WallSeconds     float64 `json:"wallSeconds"`
		MeanGapMinutes  float64 `json:"meanGapMinutes"`
		P90GapMinutes   int     `json:"p90GapMinutes"`
		TotalGapMinutes int     `json:"totalGapMinutes"`
		SearchStatus    string  `json:"searchStatus"`
		Packing         string  `json:"packing"`
		Seed            string  `json:"seed"`
		TimeUnitMinutes int     `json:"timeUnitMinutes"`
		Validated       bool    `json:"validated"`
	}
	var rows []row
	for _, value := range strings.Split(raw, ",") {
		index, err := strconv.Atoi(value)
		if err != nil || (index != 23 && index != 24) {
			t.Fatal("only courses 23 and 24 supported")
		}
		in, meta, err := cp30Case(index)
		if err != nil {
			t.Fatal(err)
		}
		inputRun, upper, placed := "window14_from_compressed_seed5", 1102, 1101
		if index == 24 {
			inputRun, upper, placed = "window21_from_window14_seed6", 1594, 1593
		}
		if override := os.Getenv("CLINIC_CP_TARGET_INPUT_RUN"); override != "" {
			inputRun = override
		}
		best, err := cp30ReadCertificate(filepath.Join(root, inputRun, meta.Case+".certificate.json"), in, meta.Case, meta.Demand)
		if err != nil || best.ScheduledCount != placed {
			t.Fatalf("invalid certified incumbent %s: %v", meta.Case, err)
		}
		digest, err := in.fingerprint()
		if err != nil {
			t.Fatal(err)
		}
		payload, err := cp30GridPayload(in)
		if err != nil {
			t.Fatal(err)
		}
		var input optimizerPayload
		if err := json.Unmarshal(payload, &input); err != nil {
			t.Fatal(err)
		}
		for _, a := range best.Appointments {
			input.SearchHint = append(input.SearchHint, optimizedSlot{PatientNumber: *a.PatientNumber,
				ProcedureID: a.ProcedureID, StartAt: a.StartAt, EndAt: a.EndAt})
		}
		payload, err = json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		python := os.Getenv("CLINIC_OPTIMIZER_PYTHON")
		if python == "" {
			python = "python3"
		}
		ctx, cancel := context.WithTimeout(context.Background(), 220*time.Second)
		cmd := exec.CommandContext(ctx, python, "optimizer/cpsat_target_repair.py")
		cmd.Env = append(os.Environ(), fmt.Sprintf("CLINIC_CP_TARGET_COUNT=%d", upper))
		cmd.Stdin = bytes.NewReader(payload)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		started := time.Now()
		resultJSON, runErr := cmd.Output()
		cancel()
		fmt.Printf("TARGET %s incumbent=%d target=%d inputSHA256=%s\n%s\n", meta.Case, placed, upper, digest, stderr.String())
		if runErr != nil {
			t.Fatalf("target solver failed; original certificate retained: %v", runErr)
		}
		var result struct {
			optimizerResult
			ScheduledCount   int             `json:"scheduledCount"`
			UnscheduledCount int             `json:"unscheduledCount"`
			RoomUpper        int             `json:"roomUpper"`
			Attempts         json.RawMessage `json:"attempts"`
		}
		if err := json.Unmarshal(resultJSON, &result); err != nil {
			t.Fatal(err)
		}
		if result.RoomUpper != upper || result.ScheduledCount != len(result.Appointments) ||
			result.ScheduledCount+result.UnscheduledCount != meta.Demand ||
			result.ScheduledCount < placed || result.ScheduledCount > upper {
			t.Fatal("invalid target repair counts")
		}
		if result.OptimizerStatus != "RETAINED" && result.OptimizerStatus != "FEASIBLE" && result.OptimizerStatus != "OPTIMAL" {
			t.Fatal("unexpected target repair status")
		}
		candidate, err := validateOptimizedSchedule(in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences, result.Appointments)
		if err != nil {
			t.Fatal(err)
		}
		if err := referenceValidate(in, candidate); err != nil {
			t.Fatal(err)
		}
		if candidate.ScheduledCount != result.ScheduledCount {
			t.Fatal("audited count mismatch")
		}
		if candidate.ScheduledCount > best.ScheduledCount {
			best = candidate
		}
		quality, err := cpSnapshotQuality(best.Appointments, in.cfg)
		if err != nil {
			t.Fatal(err)
		}
		if err := cp30WriteCertificate(outDir, in, meta.Case, best); err != nil {
			t.Fatal(err)
		}
		r := row{cp30Meta: meta, InputSHA256: digest, Placed: best.ScheduledCount,
			Missing: meta.Demand - best.ScheduledCount, Upper: upper, ProvenShortage: meta.Demand - upper,
			Unresolved: upper - best.ScheduledCount, WallSeconds: time.Since(started).Seconds(),
			MeanGapMinutes: quality.GapMean, P90GapMinutes: quality.GapP90, TotalGapMinutes: quality.GapTotal,
			SearchStatus: best.SearchStatus, Packing: "1", Seed: os.Getenv("CLINIC_CP_TARGET_SEED"),
			TimeUnitMinutes: 10, Validated: true}
		rows = append(rows, r)
		data, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Printf("TARGET_RESULT %s status=%s attempts=%s\nBENCH30_JSON %s\n", meta.Case, result.OptimizerStatus, result.Attempts, data)
		// A date-master INFEASIBLE result excludes the target in an unrestricted
		// necessary relaxation. With the audited witness exactly one below the
		// independently verified room upper, this establishes the global maximum.
		// Restricted mode failures and timeout statuses never produce a proof.
		var attempts []struct {
			Mode   string `json:"mode"`
			Status string `json:"status"`
		}
		if err := json.Unmarshal(result.Attempts, &attempts); err != nil {
			t.Fatal(err)
		}
		for _, a := range attempts {
			if a.Mode == "date-master" && a.Status == "INFEASIBLE" && best.ScheduledCount+1 == upper {
				proof, err := json.Marshal(struct {
					Case        string `json:"case"`
					InputSHA256 string `json:"inputSHA256"`
					Demand      int    `json:"demand"`
					Status      string `json:"status"`
					Maximum     int    `json:"maximum"`
					Method      string `json:"method"`
				}{meta.Case, digest, meta.Demand, "OPTIMAL", best.ScheduledCount,
					"audited incumbent plus infeasible unrestricted date/window target relaxation"})
				if err != nil {
					t.Fatal(err)
				}
				fmt.Printf("GRID_PROOF_JSON %s\n", proof)
				break
			}
		}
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
