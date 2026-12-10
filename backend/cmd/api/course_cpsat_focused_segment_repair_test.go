package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestCP30FocusedSegmentRepair(t *testing.T) {
	if os.Getenv("CLINIC_CP_FOCUSED_REPAIR") != "1" {
		t.Skip("opt-in course30 local repair")
	}
	in, meta, err := cp30Case(30)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := in.fingerprint()
	if err != nil || digest != "3ef3fe9be18407db9375ac406ad08dd39ee1fe215135713dd7b0ff99d1709733" {
		t.Fatal("unexpected fixture fingerprint", digest, err)
	}
	root := os.Getenv("CLINIC_CP_FOCUSED_ROOT")
	outDir := os.Getenv("CLINIC_CP_FOCUSED_OUT")
	image := os.Getenv("CLINIC_CP_PATIENT_BOUND_DOCKER_IMAGE")
	if root == "" || outDir == "" || image == "" {
		t.Fatal("explicit result root, output, local Docker image required")
	}
	best, err := cp30ReadCertificate(filepath.Join(root, "weighted_mask30_seed11", meta.Case+".certificate.json"), in, meta.Case, meta.Demand)
	if err != nil || best.ScheduledCount != 2414 {
		t.Fatal("invalid incumbent", best.ScheduledCount, err)
	}
	payload, err := cp30GridPayload(in)
	if err != nil {
		t.Fatal(err)
	}
	var input optimizerPayload
	if err = json.Unmarshal(payload, &input); err != nil {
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
	dir, err := filepath.Abs(filepath.Join("..", "..", "optimizer"))
	if err != nil {
		t.Fatal(err)
	}
	budget := os.Getenv("CLINIC_CP_FOCUSED_SECONDS")
	if budget == "" {
		budget = "85"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 115*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "run", "--rm", "-i", "--pull=never", "--network", "none",
		"--read-only", "--cpus", "1", "--mount", "type=bind,source="+dir+",target=/audit,readonly",
		"-e", "CLINIC_CP_FOCUSED_SECONDS="+budget, "-w", "/audit", image, "python3", "-B", "cpsat_focused_segment_repair.py")
	cmd.Stdin = bytes.NewReader(payload)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	began := time.Now()
	resultJSON, err := cmd.Output()
	fmt.Printf("FOCUSED_REPAIR hash=%s incumbent=%d\n%s\n", digest, best.ScheduledCount, stderr.String())
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		optimizerResult
		ScheduledCount   int             `json:"scheduledCount"`
		UnscheduledCount int             `json:"unscheduledCount"`
		Attempts         json.RawMessage `json:"attempts"`
	}
	if err = json.Unmarshal(resultJSON, &result); err != nil {
		t.Fatal(err)
	}
	const upper = 2424
	if result.ScheduledCount != len(result.Appointments) ||
		result.ScheduledCount+result.UnscheduledCount != meta.Demand ||
		result.ScheduledCount < best.ScheduledCount || result.ScheduledCount > upper {
		t.Fatal("unexpected repair counts")
	}
	candidate, err := validateOptimizedSchedule(in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences, result.Appointments)
	if err != nil {
		t.Fatal(err)
	}
	if err = referenceValidate(in, candidate); err != nil || candidate.ScheduledCount != result.ScheduledCount {
		t.Fatal("repair audit failed", err)
	}
	fmt.Printf("FOCUSED_AUDITED placed=%d upper=%d status=%s elapsed=%.3fs\n", candidate.ScheduledCount, upper, result.OptimizerStatus, time.Since(began).Seconds())
	if candidate.ScheduledCount == best.ScheduledCount {
		return
	}
	quality, err := cpSnapshotQuality(candidate.Appointments, in.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err = cp30WriteCertificate(outDir, in, meta.Case, candidate); err != nil {
		t.Fatal(err)
	}
	r := struct {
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
	}{meta, digest, candidate.ScheduledCount, meta.Demand - candidate.ScheduledCount, upper,
		meta.Demand - upper, upper - candidate.ScheduledCount, time.Since(began).Seconds(),
		quality.GapMean, quality.GapP90, quality.GapTotal, "FEASIBLE", "1", "19", 10, true}
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("BENCH30_JSON %s\n", data)
	f, err := os.OpenFile(filepath.Join(outDir, "results.json"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.Write(append(append([]byte("["), data...), ']', '\n'))
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
}
