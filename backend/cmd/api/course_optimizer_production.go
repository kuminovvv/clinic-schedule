package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

var errHybridBusy = errors.New("hybrid schedule optimizer is busy")
var errHybridUnavailable = errors.New("hybrid schedule optimizer is unavailable")

// The writable API has a distinct, operator-controlled switch. Never relax
// the separate read-only shadow startup requirements or let a request choose
// an optimizer. Fast Go remains an explicit operational mode.
func configuredProductionScheduleOptimizer(mode string, previewOnly bool) (coursePreviewOptimizer, error) {
	if previewOnly && mode != "" {
		return nil, fmt.Errorf("CLINIC_SCHEDULE_OPTIMIZER cannot be set on the shadow server")
	}
	switch mode {
	case "", "fast":
		return nil, nil
	case "adaptive-cp-sat":
		return newProductionHybridOptimizer(adaptiveCoursePreview), nil
	default:
		return nil, fmt.Errorf("invalid CLINIC_SCHEDULE_OPTIMIZER")
	}
}

type hybridCourseSolver func(context.Context, time.Time, []patientPlan, map[string]procedure, settings, []timeSlot, map[int]map[string]bool, time.Duration) (scheduleResponse, previewSearchStats, error)

func newProductionHybridOptimizer(solve hybridCourseSolver) coursePreviewOptimizer {
	admission := make(chan struct{}, 1)
	return func(ctx context.Context, day time.Time, plans []patientPlan, catalog map[string]procedure, cfg settings, occupied []timeSlot, absences map[int]map[string]bool) (scheduleResponse, error) {
		select {
		case admission <- struct{}{}:
			defer func() { <-admission }()
		default:
			return scheduleResponse{}, errHybridBusy
		}
		started := time.Now()
		result, stats, err := solve(ctx, day, plans, catalog, cfg, occupied, absences, adaptivePreviewBudget)
		// A full Go incumbent is an intended hybrid search outcome, but a
		// failed Python search must not silently become a Fast Go result.
		if err != nil || (stats.SolverCalls > 0 && stats.SolverResponses == 0) ||
			(stats.SolverResponses == 0 && result.UnscheduledCount > 0 && result.SearchStatus != "infeasible") {
			log.Printf("schedule optimizer=adaptive-cp-sat outcome=unavailable calls=%d responses=%d elapsed_ms=%d", stats.SolverCalls, stats.SolverResponses, time.Since(started).Milliseconds())
			return scheduleResponse{}, errHybridUnavailable
		}
		result.OptimizerMode = "adaptive-cp-sat"
		result.OptimizerOutcome = "go-incumbent"
		if stats.SolverResponses > 0 {
			result.OptimizerOutcome = "cp-sat-evaluated"
		}
		log.Printf("schedule optimizer=%s outcome=%s calls=%d responses=%d elapsed_ms=%d", result.OptimizerMode, result.OptimizerOutcome, stats.SolverCalls, stats.SolverResponses, time.Since(started).Milliseconds())
		return result, nil
	}
}

func verifyProductionHybridRuntime(ctx context.Context) error {
	python := os.Getenv("CLINIC_OPTIMIZER_PYTHON")
	if python == "" {
		python = "python3"
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, python, "-c", "from ortools.sat.python import cp_model; import cpsat_compact, cpsat_fairness, cpsat_validation, cpsat_preview_repair")
	script := os.Getenv("CLINIC_OPTIMIZER_SCRIPT")
	if script == "" {
		script = "optimizer/cpsat_compact.py"
	}
	command.Dir = filepath.Dir(script)
	command.Env = optimizerChildEnv(os.Environ(), nil)
	if err := command.Run(); err != nil {
		return fmt.Errorf("hybrid optimizer runtime is unavailable")
	}
	return nil
}
