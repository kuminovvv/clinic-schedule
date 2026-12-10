package main

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Synthetic-only model comparison over frozen linked-protected workloads.
// The planted witness is withheld from the optimizer and used only by the
// independent Go audit. This test is never included in the runtime image.
func TestModelQualityLinkedProtected(t *testing.T) {
	profile := os.Getenv("CLINIC_CP_MODEL_BENCH_PROFILE")
	if profile == "" {
		t.Skip("explicit synthetic model-quality profile required")
	}
	if profile != "default" && profile != "segment" && profile != "segment-hash" {
		t.Fatalf("unsupported model-quality profile %q", profile)
	}
	rawCases := os.Getenv("CLINIC_CP_MODEL_BENCH_CASES")
	if rawCases == "" {
		rawCases = "6"
	}
	var indices []int
	for _, raw := range strings.Split(rawCases, ",") {
		index, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || index < 1 || index > len(linkedProtectedSpecs) {
			t.Fatalf("invalid linked-protected case index %q", raw)
		}
		indices = append(indices, index)
	}
	for _, index := range indices {
		t.Run(fmt.Sprintf("case_%02d", index), func(t *testing.T) {
			c, err := makeLinkedProtectedCase(index)
			if err != nil {
				t.Fatal(err)
			}
			inputBytes, err := json.Marshal(c.input)
			if err != nil {
				t.Fatal(err)
			}
			inputHash := sha256.Sum256(inputBytes)
			seed := 1
			if profile == "segment-hash" {
				seed = 1 + int(binary.BigEndian.Uint32(inputHash[:4])%4)
				t.Setenv("CLINIC_CP_PREVIEW_SEGMENT_SEED", strconv.Itoa(seed))
			} else if configured := os.Getenv("CLINIC_CP_PREVIEW_SEGMENT_SEED"); configured != "" {
				seed, err = strconv.Atoi(configured)
				if err != nil {
					t.Fatalf("invalid segment seed %q", configured)
				}
			}
			started := time.Now()
			var result scheduleResponse
			var stats previewSearchStats
			if profile == "segment" || profile == "segment-hash" {
				result, stats, err = adaptiveCoursePreviewTrial(context.Background(), c.input.start,
					c.input.plans, c.input.procedures, c.input.cfg, c.input.occupied,
					c.input.absences, adaptivePreviewBudget, true)
			} else {
				result, stats, err = adaptiveCoursePreview(context.Background(), c.input.start,
					c.input.plans, c.input.procedures, c.input.cfg, c.input.occupied,
					c.input.absences, adaptivePreviewBudget)
			}
			wall := time.Since(started)
			if err != nil {
				t.Fatal(err)
			}
			if err := auditLinkedProtected(c, result); err != nil {
				t.Fatalf("independent linked-protected audit: %v", err)
			}
			totalPlaced := result.ScheduledCount + len(c.protected)
			if totalPlaced+result.UnscheduledCount != c.fullDemand {
				t.Fatalf("invalid aggregate count: placed=%d missing=%d demand=%d",
					totalPlaced, result.UnscheduledCount, c.fullDemand)
			}
			summary := struct {
				Case             int                `json:"case"`
				Name             string             `json:"name"`
				Profile          string             `json:"profile"`
				Seed             int                `json:"seed"`
				InputFingerprint string             `json:"inputFingerprint"`
				Demand           int                `json:"demand"`
				Protected        int                `json:"protected"`
				GeneratedPlaced  int                `json:"generatedPlaced"`
				TotalPlaced      int                `json:"totalPlaced"`
				Missing          int                `json:"missing"`
				WallSeconds      float64            `json:"wallSeconds"`
				SearchStatus     string             `json:"searchStatus"`
				Stats            previewSearchStats `json:"stats"`
			}{
				Case: index, Name: c.name, Profile: profile, Seed: seed,
				InputFingerprint: fmt.Sprintf("%x", inputHash[:8]), Demand: c.fullDemand,
				Protected: len(c.protected), GeneratedPlaced: result.ScheduledCount,
				TotalPlaced: totalPlaced, Missing: result.UnscheduledCount,
				WallSeconds: wall.Seconds(), SearchStatus: result.SearchStatus, Stats: stats,
			}
			raw, err := json.Marshal(summary)
			if err != nil {
				t.Fatal(err)
			}
			fmt.Printf("MODEL_QUALITY_JSON %s\n", raw)
			t.Logf("MODEL_QUALITY case=%d placed=%d/%d missing=%d wall=%.2fs audit=PASS",
				index, totalPlaced, c.fullDemand, result.UnscheduledCount, wall.Seconds())
		})
	}
}
