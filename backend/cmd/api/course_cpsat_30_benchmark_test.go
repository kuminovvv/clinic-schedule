package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// This is a reproducible, deliberately synthetic stress matrix. A "period"
// means seven calendar days of stay for each patient. All clinical durations,
// preparation rules, weekly frequency limits and prerequisites come from the
// existing clinic fixtures; only the prescribed session counts and admission
// profiles vary between synthetic courses.
type cp30Meta struct {
	Case           string  `json:"case"`
	Patients       int     `json:"patients"`
	Periods        int     `json:"periods"`
	StayDays       int     `json:"stayDays"`
	Demand         int     `json:"demand"`
	Load           string  `json:"load"`
	LoadFactor     float64 `json:"loadFactor"`
	Fixture        string  `json:"fixture"`
	StaggerDays    int     `json:"staggerDays"`
	AbsenceDays    int     `json:"absenceDays"`
	ExternalBlocks int     `json:"externalBlocks"`
}

func cp30Case(index int) (referenceInput, cp30Meta, error) {
	var in referenceInput
	var meta cp30Meta
	if index < 1 || index > 30 {
		return in, meta, fmt.Errorf("30-case index out of range: %d", index)
	}
	periods := [...]int{1, 2, 3, 5, 8}
	patients := [...]int{2, 4, 6, 8, 10, 12}
	loads := [...]struct {
		name   string
		factor float64
	}{{"light", 0.65}, {"normal", 0.85}, {"dense", 1.0}, {"heavy", 1.15}, {"stress", 1.3}}
	i := index - 1
	weeks := periods[i/6]
	n := patients[i%6]
	load := loads[(i/6+i%6)%len(loads)]
	linked := i%4 == 1 || i%4 == 2
	absent := i%3 != 0
	busy := i%4 >= 2
	stride := [...]int{0, 1, 2, 3}[i%4]
	stay := 7 * weeks
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)
	in = referenceInput{start: start, cfg: settings{TimeStepMinutes: 10, WorkWeek: defaultWorkWeek()},
		absences: map[int]map[string]bool{}}
	meta = cp30Meta{Case: fmt.Sprintf("course-%02d", index), Patients: n, Periods: weeks,
		StayDays: stay, Load: load.name, LoadFactor: load.factor, StaggerDays: stride}
	if linked {
		meta.Fixture = "linked"
	} else {
		meta.Fixture = "standard"
	}
	for k := 0; k < n; k++ {
		var base []patientPlan
		if linked {
			base, in.procedures = linkedCourseFixture()
		} else {
			base, in.procedures = decemberCourseFixture()
		}
		p := base[k%len(base)]
		p.PatientNumber = k + 1
		p.CourseKey = start.Format("2006-01-02")
		p.StayDays = stay
		p.StartOffset = k * stride
		arrival := start.AddDate(0, 0, p.StartOffset)
		p.ArrivalDate = arrival.Format("2006-01-02")
		p.DepartureDate = arrival.AddDate(0, 0, stay-1).Format("2006-01-02")
		for _, id := range p.ProcedureIDs {
			proc := in.procedures[id]
			// Prescribed counts vary, but no catalog medical rule is relaxed.
			count := int(math.Round(float64(p.ProcedureCounts[id]) * float64(stay) / 31 * load.factor))
			weekly := proc.DefaultWeeklyCount
			if weekly <= 0 {
				weekly = 7
			}
			interval := proc.MinIntervalDays
			if interval < 1 {
				interval = 1
			}
			count = min(max(1, count), weekly*weeks, (stay+interval-1)/interval)
			p.ProcedureCounts[id] = count
		}
		// If a linked target needs a separate preparation, request no more
		// target sessions than the prescribed preparation sessions.
		for target, prep := range p.ProcedurePrerequisites {
			if p.ProcedureCounts[target] > p.ProcedureCounts[prep] {
				p.ProcedureCounts[target] = p.ProcedureCounts[prep]
			}
		}
		if err := validateCoursePrerequisites(p, in.procedures); err != nil {
			return in, meta, fmt.Errorf("%s patient %d: %w", meta.Case, p.PatientNumber, err)
		}
		in.plans = append(in.plans, p)
		if absent {
			in.absences[p.PatientNumber] = map[string]bool{}
			for _, offset := range []int{2 + k%3, stay - 3 - k%2} {
				if offset >= 0 && offset < stay {
					day := arrival.AddDate(0, 0, offset).Format("2006-01-02")
					in.absences[p.PatientNumber][day] = true
				}
			}
			meta.AbsenceDays += len(in.absences[p.PatientNumber])
		}
	}
	if busy {
		other := 999
		for d := 0; d < stay+(n-1)*stride; d++ {
			day := start.AddDate(0, 0, d)
			if day.Weekday() == time.Wednesday {
				in.occupied = append(in.occupied, timeSlot{
					start: day.Add(9 * time.Hour), end: day.Add(12 * time.Hour),
					patient: &other, room: in.procedures["bath"].Room, sourcePlanDate: "2026-11-01"})
			}
			if day.Weekday() == time.Friday {
				in.occupied = append(in.occupied, timeSlot{
					start: day.Add(14 * time.Hour), end: day.Add(16 * time.Hour),
					patient: &other, room: in.procedures["afk"].Room, sourcePlanDate: "2026-11-01"})
			}
		}
	}
	meta.ExternalBlocks = len(in.occupied)
	meta.Demand = mandatoryDemand(in.plans, in.procedures)
	if meta.Demand <= 0 || meta.Demand > 3000 {
		return in, meta, fmt.Errorf("invalid demand for %s: %d", meta.Case, meta.Demand)
	}
	return in, meta, nil
}

func TestCP30MatrixInput(t *testing.T) {
	seen := map[string]bool{}
	for i := 1; i <= 30; i++ {
		in, m, err := cp30Case(i)
		if err != nil {
			t.Fatal(err)
		}
		if seen[m.Case] || m.Patients != len(in.plans) || m.StayDays != m.Periods*7 ||
			m.Demand != mandatoryDemand(in.plans, in.procedures) {
			t.Fatalf("malformed 30-case input: %+v", m)
		}
		seen[m.Case] = true
		a, b, err := cp30Case(i)
		if err != nil || a.start != in.start || b != m {
			t.Fatalf("nondeterministic case: %d: %+v, %v", i, b, err)
		}
	}
}

func TestCP30TenMinuteTimeUnitCompatibility(t *testing.T) {
	for i := 1; i <= 30; i++ {
		in, meta, err := cp30Case(i)
		if err != nil {
			t.Fatal(err)
		}
		if in.cfg.TimeStepMinutes%10 != 0 {
			t.Fatalf("%s: time step %d is not divisible by 10", meta.Case, in.cfg.TimeStepMinutes)
		}
		for _, plan := range in.plans {
			for _, id := range plan.ProcedureIDs {
				p := in.procedures[id]
				duration := p.DurationMinutes + p.PreparationMinutes
				if duration <= 0 || duration%10 != 0 {
					t.Fatalf("%s: %s duration %d is incompatible with ten-minute units", meta.Case, id, duration)
				}
			}
		}
	}
}

// A partial certificate is a concrete independently audited schedule, with
// its exact synthetic input fingerprint. Never substitute a count for a hint.
func cp30ReadCertificate(path string, in referenceInput, name string, total int) (scheduleResponse, error) {
	var cert referenceCertificate
	raw, err := os.ReadFile(path)
	if err != nil {
		return scheduleResponse{}, err
	}
	if err = json.Unmarshal(raw, &cert); err != nil {
		return scheduleResponse{}, err
	}
	digest, err := in.fingerprint()
	if err != nil {
		return scheduleResponse{}, err
	}
	if cert.Case != name || cert.InputSHA256 != digest || len(cert.Appointments) > total {
		return scheduleResponse{}, fmt.Errorf("certificate does not match synthetic course")
	}
	result := scheduleResponse{Appointments: cert.Appointments, ScheduledCount: len(cert.Appointments), UnscheduledCount: total - len(cert.Appointments)}
	return result, referenceValidate(in, result)
}

func cp30WriteCertificate(dir string, in referenceInput, name string, result scheduleResponse) error {
	digest, err := in.fingerprint()
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(referenceCertificate{Case: name, InputSHA256: digest, Method: "Independently audited synthetic benchmark", Appointments: result.Appointments}, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, name+".certificate.json"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(append(raw, '\n'))
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

// Re-open the persisted witnesses after the solver process has exited and
// validate them against the original deterministic course, not the log alone.
func TestCP30SavedCertificates(t *testing.T) {
	rawRuns := os.Getenv("CLINIC_CP_30_VERIFY_RUNS")
	if rawRuns == "" {
		t.Skip("opt-in saved synthetic certificates")
	}
	root := filepath.Join(filepath.Dir(referenceDirectory()), "benchmark30_results")
	for _, run := range strings.Split(rawRuns, ",") {
		if run == "" || filepath.Base(run) != run || run == "." || run == ".." {
			t.Fatal("invalid run name")
		}
		dir := filepath.Join(root, run)
		raw, err := os.ReadFile(filepath.Join(dir, "results.json"))
		if err != nil {
			t.Fatal(err)
		}
		var rows []struct {
			Case      string `json:"case"`
			Demand    int    `json:"demand"`
			Placed    int    `json:"placed"`
			Hash      string `json:"inputSHA256"`
			Validated bool   `json:"validated"`
		}
		raw = bytes.TrimSpace(bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf}))
		// Windows PowerShell's pipeline serializes a single result as an
		// object. Support historical single-case runs without rewriting them.
		if len(raw) > 0 && raw[0] == '{' {
			raw = append(append([]byte{'['}, raw...), ']')
		}
		if err = json.Unmarshal(raw, &rows); err != nil {
			t.Fatal(err)
		}
		if len(rows) == 0 {
			t.Fatal("empty run")
		}
		for _, row := range rows {
			index, err := strconv.Atoi(strings.TrimPrefix(row.Case, "course-"))
			if err != nil {
				t.Fatal(err)
			}
			in, meta, err := cp30Case(index)
			if err != nil {
				t.Fatal(err)
			}
			hash, err := in.fingerprint()
			if err != nil {
				t.Fatal(err)
			}
			if meta.Case != row.Case || meta.Demand != row.Demand || hash != row.Hash || !row.Validated {
				t.Fatal("saved run metadata mismatch")
			}
			result, err := cp30ReadCertificate(filepath.Join(dir, row.Case+".certificate.json"), in, row.Case, row.Demand)
			if err != nil {
				t.Fatal(err)
			}
			if result.ScheduledCount != row.Placed {
				t.Fatal("certificate placement count mismatch")
			}
			type patientRow struct {
				Patient int `json:"patient"`
				Demand  int `json:"demand"`
				Placed  int `json:"placed"`
			}
			placed := map[int]int{}
			for _, a := range result.Appointments {
				placed[*a.PatientNumber]++
			}
			patients := []patientRow{}
			worst := 100.0
			incomplete := 0
			for _, p := range in.plans {
				demand := mandatoryDemand([]patientPlan{p}, in.procedures)
				n := placed[p.PatientNumber]
				patients = append(patients, patientRow{p.PatientNumber, demand, n})
				if n < demand {
					incomplete++
				}
				if demand > 0 {
					worst = math.Min(worst, 100*float64(n)/float64(demand))
				}
			}
			data, err := json.Marshal(struct {
				Run                 string       `json:"run"`
				Case                string       `json:"case"`
				Placed              int          `json:"placed"`
				WorstPatientPercent float64      `json:"worstPatientPercent"`
				IncompletePatients  int          `json:"incompletePatients"`
				Patients            []patientRow `json:"patients"`
			}{run, row.Case, row.Placed, worst, incomplete, patients})
			if err != nil {
				t.Fatal(err)
			}
			fmt.Printf("CERTIFICATE_JSON %s\n", data)
		}
	}
}

// Run exactly one case per container, enabling a comparable CPU and memory
// budget and keeping independent validation on every reported candidate.
func TestCP30Benchmark(t *testing.T) {
	raw := os.Getenv("CLINIC_CP_30_CASE")
	if raw == "" {
		t.Skip("explicit one-of-thirty benchmark case required")
	}
	index, err := strconv.Atoi(raw)
	if err != nil {
		t.Fatal(err)
	}
	in, meta, err := cp30Case(index)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLINIC_CP_SEARCH_MODE", "extended-quality")
	started := time.Now()
	var result scheduleResponse
	var unified *cp30UnifiedStats
	var preview *previewSearchStats
	var bounds []cpRoomBound
	upper := meta.Demand
	if os.Getenv("CLINIC_CP_30_PREVIEW") == "1" {
		if os.Getenv("CLINIC_CP_30_INCUMBENT") != "" {
			t.Fatal("preview benchmark must start without a saved incumbent")
		}
		var stats previewSearchStats
		result, stats, err = adaptiveCoursePreview(context.Background(), in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences, adaptivePreviewBudget)
		preview = &stats
		upper = stats.Upper
	} else if rawBudget := os.Getenv("CLINIC_CP_30_UNIFIED_SECONDS"); rawBudget != "" && rawBudget != "0" {
		budget, parseErr := strconv.Atoi(rawBudget)
		if parseErr != nil || budget < 15 || budget > 180 {
			t.Fatal("invalid unified budget")
		}
		var initial *scheduleResponse
		if path := os.Getenv("CLINIC_CP_30_INCUMBENT"); path != "" {
			result, err = cp30ReadCertificate(path, in, meta.Case, meta.Demand)
			if err != nil {
				t.Fatal(err)
			}
			initial = &result
		}
		var stats cp30UnifiedStats
		result, bounds, upper, stats, err = cp30Unified(t, in, meta.Case, initial, budget)
		unified = &stats
	} else if path := os.Getenv("CLINIC_CP_30_INCUMBENT"); path != "" {
		result, err = cp30ReadCertificate(path, in, meta.Case, meta.Demand)
	} else {
		result, err = cpAdaptiveBenchmark(t, in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences)
	}
	if err != nil {
		t.Fatalf("BENCH30 failed %s: %v", meta.Case, err)
	}
	if err := referenceValidate(in, result); err != nil {
		t.Fatalf("BENCH30 independent audit failed %s: %v", meta.Case, err)
	}
	if result.ScheduledCount+result.UnscheduledCount != meta.Demand {
		t.Fatal("BENCH30 inconsistent mandatory counts")
	}
	quality, err := cpSnapshotQuality(result.Appointments, in.cfg)
	if err != nil {
		t.Fatal(err)
	}
	// Independent diagnostic: do not turn UNKNOWN into a proof of shortage.
	if unified == nil && preview == nil {
		bounds, err = cpBenchmarkRoomBounds(context.Background(), in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences)
		if err != nil {
			t.Logf("BENCH30 upper bound unavailable: %v", err)
		} else {
			upper, err = cpBenchmarkUpperCount(meta.Demand, bounds)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if result.ScheduledCount > upper {
		t.Fatal("BENCH30 verified solution exceeds diagnostic upper bound")
	}
	if raw := os.Getenv("CLINIC_CP_30_REPAIR_DAYS"); unified == nil && preview == nil && raw != "" && raw != "0" && result.ScheduledCount < upper {
		width, e1 := strconv.Atoi(raw)
		seconds, e2 := strconv.Atoi(os.Getenv("CLINIC_CP_30_REPAIR_SECONDS"))
		windows, e3 := strconv.Atoi(os.Getenv("CLINIC_CP_30_REPAIR_WINDOWS"))
		if e1 != nil || e2 != nil || e3 != nil || width < 1 || width > 28 || seconds < 1 || seconds > 30 || windows < 1 || windows > 20 {
			t.Fatal("invalid window repair parameters")
		}
		before := result.ScheduledCount
		switch os.Getenv("CLINIC_CP_30_REPAIR_MODE") {
		case "", "window":
			result, err = cp30WindowRepair(context.Background(), t, in, result, upper, width, seconds, windows)
		case "mask", "weighted-mask":
			result, err = cp30MaskRepair(context.Background(), t, in, result, bounds, upper, seconds, windows, os.Getenv("CLINIC_CP_30_REPAIR_MODE") == "weighted-mask")
		case "room-target":
			result, err = cp30TargetRoomRepair(context.Background(), t, in, result, bounds, upper, seconds, windows)
		default:
			t.Fatal("invalid repair mode")
		}
		if err != nil {
			t.Fatal(err)
		}
		if result.ScheduledCount > before {
			result = cpComfortBenchmark(t, in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences, result)
		}
	}
	if refine := os.Getenv("CLINIC_CP_30_REFINE_SECONDS"); unified == nil && preview == nil && refine != "" && refine != "0" && result.ScheduledCount < upper {
		seconds, parseErr := strconv.Atoi(refine)
		if parseErr != nil || seconds < 1 || seconds > 60 {
			t.Fatal("invalid optional refinement budget")
		}
		// Preserve the independently checked incumbent across attempts: the
		// direct hinted maximizer is permitted to fail or regress.
		before := result.ScheduledCount
		t.Setenv("CLINIC_CP_SEARCH_NEIGHBORHOOD", "")
		t.Setenv("CLINIC_CP_SEARCH_FULL_ONLY", "0")
		t.Setenv("CLINIC_CP_SEARCH_MAX_ONLY", "1")
		t.Setenv("CLINIC_CP_SEARCH_ROOM_BOUNDS", "1")
		t.Setenv("CLINIC_CP_SECONDS", strconv.Itoa(seconds))
		var info optimizerResult
		candidate, cpErr := createCourseScheduleCPTrial(
			context.Background(), in.start, in.plans, in.procedures, in.cfg,
			in.occupied, in.absences, result.Appointments, time.Duration(seconds+5)*time.Second, &info)
		if cpErr != nil {
			fmt.Printf("REFINE rejected=%v retained=%d\n", cpErr, result.ScheduledCount)
		} else {
			if candidate.ScheduledCount > upper {
				t.Fatal("refined candidate contradicts independent room upper bound")
			}
			if candidate.ScheduledCount > result.ScheduledCount {
				result = cpComfortBenchmark(t, in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences, candidate)
			}
			fmt.Printf("REFINE before=%d candidate=%d retained=%d upper=%d status=%s\n",
				before, candidate.ScheduledCount, result.ScheduledCount, upper, info.OptimizerStatus)
		}
	}
	if err := referenceValidate(in, result); err != nil {
		t.Fatalf("BENCH30 final independent audit failed %s: %v", meta.Case, err)
	}
	quality, err = cpSnapshotQuality(result.Appointments, in.cfg)
	if err != nil {
		t.Fatal(err)
	}
	fingerprint, err := in.fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("CLINIC_CP_30_CERTIFICATE_DIR"); dir != "" {
		if err := cp30WriteCertificate(dir, in, meta.Case, result); err != nil {
			t.Fatal(err)
		}
	}
	output := struct {
		cp30Meta
		InputSHA256     string              `json:"inputSHA256"`
		Placed          int                 `json:"placed"`
		Missing         int                 `json:"missing"`
		Upper           int                 `json:"upper"`
		ProvenShort     int                 `json:"provenShortage"`
		Unresolved      int                 `json:"unresolved"`
		WallSeconds     float64             `json:"wallSeconds"`
		MeanGap         float64             `json:"meanGapMinutes"`
		P90Gap          int                 `json:"p90GapMinutes"`
		TotalGap        int                 `json:"totalGapMinutes"`
		SearchStatus    string              `json:"searchStatus"`
		Packing         string              `json:"packing"`
		Seed            string              `json:"seed"`
		TimeUnitMinutes int                 `json:"timeUnitMinutes"`
		Unified         *cp30UnifiedStats   `json:"unified,omitempty"`
		Preview         *previewSearchStats `json:"preview,omitempty"`
	}{
		cp30Meta: meta, Placed: result.ScheduledCount, Missing: result.UnscheduledCount,
		InputSHA256: fingerprint,
		Unified:     unified,
		Preview:     preview,
		Upper:       upper, ProvenShort: meta.Demand - upper, Unresolved: upper - result.ScheduledCount,
		WallSeconds: time.Since(started).Seconds(), MeanGap: quality.GapMean,
		P90Gap: quality.GapP90, TotalGap: quality.GapTotal, SearchStatus: result.SearchStatus,
		Packing: os.Getenv("CLINIC_CP_SEARCH_PACKING"), Seed: os.Getenv("CLINIC_CP_SEARCH_SEED"),
		TimeUnitMinutes: func() int {
			value, parseErr := strconv.Atoi(os.Getenv("CLINIC_CP_TIME_UNIT_MINUTES"))
			if parseErr != nil || value == 0 {
				return 1
			}
			return value
		}(),
	}
	data, err := json.Marshal(output)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("BENCH30_JSON %s\n", data)
}
