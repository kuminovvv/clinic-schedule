package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var referenceNames = []string{"reference-01", "reference-02", "reference-03", "reference-04", "reference-05", "reference-06", "reference-07"}

type referenceInput struct {
	start      time.Time
	plans      []patientPlan
	procedures map[string]procedure
	cfg        settings
	occupied   []timeSlot
	absences   map[int]map[string]bool
}

type referenceCertificate struct {
	Case         string        `json:"case"`
	InputSHA256  string        `json:"inputSHA256"`
	Method       string        `json:"method"`
	Appointments []appointment `json:"appointments"`
}

// Fixed test design, specified before generating certificates. No medical
// recommendations: these are synthetic variants of existing clinic fixtures.
func makeReferenceInput(name string) (referenceInput, error) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)
	in := referenceInput{start: start, cfg: settings{TimeStepMinutes: 10, WorkWeek: defaultWorkWeek()}}
	switch name {
	case "reference-05", "reference-06", "reference-07":
		in, _, err := denseReference(name)
		return in, err
	case "reference-01":
		in.plans, in.procedures = linkedCourseFixture()
		// New: 6 patients, distinct preparation alternatives, absences.
		// A longer synthetic stay preserves all original prescribed counts.
		p := &in.plans[5]
		delete(p.ProcedurePrerequisites, "afk")
		p.ProcedurePrerequisiteAlternatives = map[string][]string{"afk": {"pool", "bath"}}
		in.absences = map[int]map[string]bool{6: {"2026-12-02": true, "2026-12-16": true}}
		for i := range in.plans {
			p := &in.plans[i]
			p.CourseKey = start.Format("2006-01-02")
			p.StayDays = 42
			p.ArrivalDate = start.Format("2006-01-02")
			p.DepartureDate = start.AddDate(0, 0, 41).Format("2006-01-02")
		}
	case "reference-02":
		in.plans, in.procedures, in.occupied, in.absences, _ = largeCPBenchmarkFixture("large-01", start)
	case "reference-03":
		in.plans, in.procedures, in.occupied, in.absences, _ = largeCPBenchmarkFixture("large-06", start)
	case "reference-04":
		// New: 12 patients, staggered arrivals, linked prerequisites,
		// absences and external room blocks. Keep all 1236 assignments.
		in.plans, in.procedures, in.occupied, in.absences, _ = largeCPBenchmarkFixture("large-10", start)
		for i := range in.plans {
			p := &in.plans[i]
			p.StayDays = 49
			p.DepartureDate = start.AddDate(0, 0, p.StartOffset+p.StayDays-1).Format("2006-01-02")
		}
		// Continue the same external occupancy pattern for the added week.
		other := 999
		for d := 42 + 33; d < 49+33; d++ {
			day := start.AddDate(0, 0, d)
			if day.Weekday() == time.Wednesday {
				in.occupied = append(in.occupied, timeSlot{start: day.Add(9 * time.Hour), end: day.Add(12 * time.Hour), patient: &other, room: in.procedures["bath"].Room, sourcePlanDate: "2026-11-01"})
			}
			if day.Weekday() == time.Friday {
				in.occupied = append(in.occupied, timeSlot{start: day.Add(14 * time.Hour), end: day.Add(16 * time.Hour), patient: &other, room: in.procedures["afk"].Room, sourcePlanDate: "2026-11-01"})
			}
		}
	default:
		return in, fmt.Errorf("unknown reference case")
	}
	return in, nil
}

func (in referenceInput) fingerprint() (string, error) {
	p := optimizerPayload{StartDate: in.start.Format("2006-01-02"), CourseKey: in.start.Format("2006-01-02"), Plans: in.plans, Procedures: in.procedures, Settings: in.cfg, Absences: in.absences}
	for _, s := range in.occupied {
		p.Occupied = append(p.Occupied, optimizerBusySlot{StartAt: s.start.Format("2006-01-02T15:04"), EndAt: s.end.Format("2006-01-02T15:04"), PatientNumber: s.patient, ProcedureID: s.procedureID, SourcePlanDate: s.sourcePlanDate, Room: s.room})
	}
	data, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

func referenceDirectory() string {
	if dir := os.Getenv("CLINIC_CP_REFERENCE_DIR"); dir != "" {
		return dir
	}
	if _, err := os.Stat("optimizer"); err == nil {
		return filepath.Join("optimizer", "reference_cases")
	}
	return filepath.Join("..", "..", "optimizer", "reference_cases")
}
func referenceValidate(in referenceInput, result scheduleResponse) error {
	if err := validateGeneratedCourse(in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences, result); err != nil {
		return err
	}
	return jointAudit(in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences, result)
}
func readReferenceCertificate(name string, in referenceInput) (referenceCertificate, error) {
	var cert referenceCertificate
	data, err := os.ReadFile(filepath.Join(referenceDirectory(), name+".json"))
	if err != nil {
		return cert, err
	}
	if err = json.Unmarshal(data, &cert); err != nil {
		return cert, err
	}
	digest, err := in.fingerprint()
	if err != nil {
		return cert, err
	}
	total := mandatoryDemand(in.plans, in.procedures)
	if cert.Case != name || cert.InputSHA256 != digest || len(cert.Appointments) != total {
		return cert, fmt.Errorf("reference does not match full input demand/hash")
	}
	return cert, referenceValidate(in, scheduleResponse{Appointments: cert.Appointments, ScheduledCount: total})
}

// Generation is deliberately separate from blind trials. A long exact
// CP-SAT run finds a concrete witness, not a proof based on status alone.
// Existing certificates cannot be overwritten by this command.
func TestCPGenerateReference(t *testing.T) {
	if os.Getenv("CLINIC_CP_REFERENCE_GENERATE") != "1" {
		t.Skip("explicit reference generation required")
	}
	name := os.Getenv("CLINIC_CP_REFERENCE_CASE")
	in, err := makeReferenceInput(name)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := in.fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(referenceDirectory(), name+".json")
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("certificate already exists or path unavailable")
	}
	t.Setenv("CLINIC_CP_SEARCH_NEIGHBORHOOD", "")
	t.Setenv("CLINIC_CP_SEARCH_ROOM_BOUNDS", "0")
	t.Setenv("CLINIC_CP_SEARCH_FULL_ONLY", "1")
	t.Setenv("CLINIC_CP_SEARCH_MAX_ONLY", "0")
	t.Setenv("CLINIC_CP_SECONDS", "60")
	began := time.Now()
	var info optimizerResult
	method := "CP-SAT exact feasibility, 60-second solver budget; separately validated"
	var result scheduleResponse
	if name == "reference-05" || name == "reference-06" || name == "reference-07" {
		_, result, err = denseReference(name)
		method = "Independent constructive witness; counts derived from a valid packed calendar"
	} else {
		result, err = createCourseScheduleCPTrial(context.Background(), in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences, nil, 65*time.Second, &info)
	}
	if err != nil {
		t.Fatal(err)
	}
	if result.ScheduledCount != mandatoryDemand(in.plans, in.procedures) || result.UnscheduledCount != 0 {
		t.Fatal("no full witness")
	}
	if err = referenceValidate(in, result); err != nil {
		t.Fatal(err)
	}
	cert := referenceCertificate{Case: name, InputSHA256: digest, Method: method, Appointments: result.Appointments}
	data, err := json.MarshalIndent(cert, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		t.Fatal(err)
	}
	_, err = file.Write(append(data, '\n'))
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		t.Fatal("could not save witness")
	}
	fmt.Printf("REFERENCE case=%s patients=%d placed=%d/%d elapsed=%s hash=%s validation=pass\n", name, len(in.plans), result.ScheduledCount, result.ScheduledCount, time.Since(began), digest)
}

func TestCPVerifyReferences(t *testing.T) {
	if os.Getenv("CLINIC_CP_REFERENCE_VERIFY") != "1" {
		t.Skip("explicit frozen reference verification required")
	}
	for _, name := range referenceNames {
		t.Run(name, func(t *testing.T) {
			in, err := makeReferenceInput(name)
			if err != nil {
				t.Fatal(err)
			}
			cert, err := readReferenceCertificate(name, in)
			if err != nil {
				t.Fatal(err)
			}
			q, err := cpSnapshotQuality(cert.Appointments, in.cfg)
			if err != nil {
				t.Fatal(err)
			}
			fmt.Printf("CERTIFICATE case=%s placed=%d/%d patients=%d gap_mean=%.2f validated=true\n", name, len(cert.Appointments), mandatoryDemand(in.plans, in.procedures), len(in.plans), q.GapMean)
		})
	}
}

func TestCPBlindReference(t *testing.T) {
	name := os.Getenv("CLINIC_CP_REFERENCE_CASE")
	if os.Getenv("CLINIC_CP_REFERENCE_BLIND") != "1" {
		t.Skip("explicit blind reference trial required")
	}
	in, err := makeReferenceInput(name)
	if err != nil {
		t.Fatal(err)
	}
	mode := os.Getenv("CLINIC_CP_SEARCH_MODE")
	var result scheduleResponse
	began := time.Now()
	switch mode {
	case "go":
		result, err = createCourseScheduleFast(in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences)
		if err == nil {
			result, err = finishMandatoryCourseSearch(context.Background(), in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences, result)
		}
	case "adaptive", "quality", "extended-quality":
		result, err = cpAdaptiveBenchmark(t, in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences)
	case "exact", "date-time":
		t.Setenv("CLINIC_CP_SEARCH_NEIGHBORHOOD", "")
		t.Setenv("CLINIC_CP_SEARCH_ROOM_BOUNDS", "0")
		t.Setenv("CLINIC_CP_SEARCH_FULL_ONLY", "1")
		t.Setenv("CLINIC_CP_SEARCH_MAX_ONLY", "0")
		t.Setenv("CLINIC_CP_SEARCH_DATE_TIME", "0")
		if mode == "date-time" {
			t.Setenv("CLINIC_CP_SEARCH_DATE_TIME", "1")
		}
		var info optimizerResult
		result, err = createCourseScheduleCPTrial(context.Background(), in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences, nil, cpBenchmarkTimeout(t), &info)
		if err == nil {
			fmt.Printf("SEARCH phase=%s status=%s model=%.3fs solve=%.3fs rounds=%d cuts=%d\n", info.SearchPhase, info.OptimizerStatus, info.ModelSeconds, info.SolveSeconds, info.DateRounds, info.DateCuts)
		}
	default:
		t.Fatal("unknown blind mode")
	}
	elapsed := time.Since(began)
	if err != nil {
		t.Fatal(err)
	}
	if err = referenceValidate(in, result); err != nil {
		t.Fatal(err)
	}
	// Only AFTER search is over read the witness. Never send its dates or
	// times, counts of daily assignments, or hints to the tested optimizer.
	cert, err := readReferenceCertificate(name, in)
	if err != nil {
		t.Fatal(err)
	}
	q, err := cpSnapshotQuality(result.Appointments, in.cfg)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("BLIND case=%s mode=%s placed=%d/%d missing=%d full=%t elapsed=%s gap_mean=%.2f gap_p90=%d validation=pass\n", name, mode, result.ScheduledCount, len(cert.Appointments), result.UnscheduledCount, result.UnscheduledCount == 0, elapsed, q.GapMean, q.GapP90)
}
