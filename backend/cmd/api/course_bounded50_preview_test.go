package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

type bounded50AuditData struct {
	Case      bounded50Meta `json:"case"`
	FullPlans []patientPlan `json:"fullPlans"`
	Protected []appointment `json:"protected"`
}

func bounded50ReadInput(dir, name string) (referenceInput, error) {
	var in referenceInput
	if !regexp.MustCompile("^bounded50-(full|error)-(0[1-9]|1[0-9]|2[0-5])$").MatchString(name) {
		return in, fmt.Errorf("invalid bounded50 case")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "inputs", name+".json"))
	if err != nil {
		return in, err
	}
	var p optimizerPayload
	if err = json.Unmarshal(raw, &p); err != nil {
		return in, err
	}
	if len(p.SearchHint) != 0 {
		return in, fmt.Errorf("unexpected witness hint")
	}
	start, err := time.ParseInLocation("2006-01-02", p.StartDate, time.Local)
	if err != nil {
		return in, err
	}
	in = referenceInput{start: start, plans: p.Plans, procedures: p.Procedures, cfg: p.Settings, absences: p.Absences}
	for i := range in.plans {
		in.plans[i].CourseKey = p.CourseKey
	}
	for i, s := range p.Occupied {
		a, e := time.ParseInLocation("2006-01-02T15:04", s.StartAt, time.Local)
		if e != nil {
			return in, e
		}
		b, e := time.ParseInLocation("2006-01-02T15:04", s.EndAt, time.Local)
		if e != nil {
			return in, e
		}
		in.occupied = append(in.occupied, timeSlot{id: fmt.Sprintf("input-slot-%d", i), start: a, end: b, patient: s.PatientNumber, room: s.Room, procedureID: s.ProcedureID, sourcePlanDate: s.SourcePlanDate})
	}
	return in, nil
}

// This function runs ONLY after the search returns (or in the separate audit).
// Bind protected IDs to the already-existing occupied slots; they are not hints.
func bounded50AuditResult(dir, name string, in referenceInput, result scheduleResponse) (bounded50AuditData, cpFairMetrics, error) {
	var data bounded50AuditData
	var quality cpFairMetrics
	raw, err := os.ReadFile(filepath.Join(dir, "metadata", name+".json"))
	if err != nil {
		return data, quality, err
	}
	if err = json.Unmarshal(raw, &data); err != nil {
		return data, quality, err
	}
	hash, err := in.fingerprint()
	if err != nil {
		return data, quality, err
	}
	if data.Case.Case != name || data.Case.InputSHA256 != hash ||
		data.Case.Protected != len(data.Protected) ||
		data.Case.Mandatory != mandatoryDemand(in.plans, in.procedures)+len(data.Protected) {
		return data, quality, fmt.Errorf("input/metadata mismatch")
	}
	proof, err := bounded50CheckProof(in, data.Case.Proof)
	if err != nil || proof != data.Case.Proof ||
		data.Case.Mandatory-proof.GroupDemand+proof.GroupUpper != data.Case.Upper {
		return data, quality, fmt.Errorf("invalid upper-bound proof: %v", err)
	}
	if err = referenceValidate(in, result); err != nil {
		return data, quality, err
	}
	if result.ScheduledCount+len(data.Protected) > data.Case.Upper {
		return data, quality, fmt.Errorf("result contradicts bound")
	}
	in.occupied = append([]timeSlot(nil), in.occupied...)
	for _, a := range data.Protected {
		s, e := appointmentSlot(a, in.start.Format("2006-01-02"))
		if e != nil {
			return data, quality, e
		}
		matches := 0
		for i, old := range in.occupied {
			if old.patient != nil && s.patient != nil && *old.patient == *s.patient &&
				old.procedureID == a.ProcedureID && old.sourcePlanDate == a.SourcePlanDate &&
				old.start.Equal(s.start) && old.end.Equal(s.end) && sameRoom(old.room, s.room) {
				in.occupied[i].id = a.ID
				matches++
			}
		}
		if matches != 1 {
			return data, quality, fmt.Errorf("protected slot matching count %d", matches)
		}
	}
	for i := range data.FullPlans {
		data.FullPlans[i].CourseKey = in.start.Format("2006-01-02")
	}
	if len(data.Protected) > 0 {
		if err = auditLinkedProtected(planted15Case{input: in, fullPlans: data.FullPlans, protected: data.Protected}, result); err != nil {
			return data, quality, err
		}
	}
	full := result
	full.Appointments = append(append([]appointment(nil), data.Protected...), result.Appointments...)
	full.ScheduledCount += len(data.Protected)
	in.plans, _, err = mandatoryCoursePlans(catalogOptionalPlans(data.FullPlans, in.procedures))
	if err != nil {
		return data, quality, err
	}
	if mandatoryDemand(in.plans, in.procedures) != data.Case.Mandatory {
		return data, quality, fmt.Errorf("full demand mismatch")
	}
	quality, err = cpFairMeasure(in, full)
	return data, quality, err
}

func TestBounded50Preview(t *testing.T) {
	name := os.Getenv("CLINIC_BOUNDED50_CASE")
	if name == "" {
		t.Skip("opt-in bounded50 preview")
	}
	dir := os.Getenv("CLINIC_BOUNDED50_INPUT_DIR")
	out := os.Getenv("CLINIC_BOUNDED50_RESULT_DIR")
	if dir == "" || out == "" {
		t.Fatal("missing explicit input/result directory")
	}
	in, err := bounded50ReadInput(dir, name)
	if err != nil {
		t.Fatal(err)
	}
	budget := 20 * time.Second
	if raw := os.Getenv("CLINIC_CP_BOUNDED50_RESEARCH_BUDGET"); raw != "" {
		switch raw {
		case "20", "60", "120":
			seconds, _ := strconv.Atoi(raw)
			budget = time.Duration(seconds) * time.Second
		default:
			t.Fatal("unsupported Bounded50 research budget; use 20, 60 or 120")
		}
	}
	started := time.Now()
	// No proof, case-specific target, metadata or reference certificate is
	// read by this test before the optimizer call. The case name is not
	// passed to adaptiveCoursePreviewTrial.
	result, stats, err := adaptiveCoursePreviewTrial(context.Background(), in.start, in.plans, in.procedures, in.cfg, in.occupied, in.absences, budget, true)
	wall := time.Since(started).Seconds()
	if err != nil {
		t.Fatal(err)
	}
	data, quality, err := bounded50AuditResult(dir, name, in, result)
	if err != nil {
		t.Fatal(err)
	}
	m := data.Case
	if err = cp30WriteCertificate(out, in, name, result); err != nil {
		t.Fatal(err)
	}
	row := map[string]any{
		"case": name, "pair": m.Pair, "overloaded": m.Overloaded, "kind": m.Proof.Kind,
		"patients": m.Patients, "mandatory": m.Mandatory, "upperBound": m.Upper,
		"placed": quality.Placed, "missing": m.Mandatory - quality.Placed,
		"unavoidableMissing": m.UnavoidableMissing, "avoidableMissing": m.Upper - quality.Placed,
		"protected": m.Protected, "worstPatientPercent": 100 * quality.WorstRatio,
		"waitingMinutes": quality.TotalGapMinutes, "fairness": quality,
		"wallSeconds": wall, "inputSHA256": m.InputSHA256, "preview": stats,
		"searchStatus": result.SearchStatus, "infeasibilityProof": result.InfeasibilityProof,
	}
	raw, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("BOUNDED50_JSON %s\n", raw)
}

func TestBounded50SavedResults(t *testing.T) {
	out := os.Getenv("CLINIC_BOUNDED50_VERIFY_RESULTS")
	if out == "" {
		t.Skip("opt-in saved result audit")
	}
	dir := os.Getenv("CLINIC_BOUNDED50_INPUT_DIR")
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []bounded50Meta
	if err = json.Unmarshal(raw, &rows); err != nil || len(rows) != 50 {
		t.Fatalf("bad manifest: %v", err)
	}
	// Explicit subset for the bounded gate only. Default still requires all
	// fifty saved certificates; reject unknown or duplicate subset names.
	subset := map[string]bool{}
	if raw := os.Getenv("CLINIC_BOUNDED50_VERIFY_SUBSET"); raw != "" {
		for _, name := range strings.Split(raw, ",") {
			if subset[name] {
				t.Fatalf("duplicate subset case %s", name)
			}
			subset[name] = true
		}
	}
	verified := 0
	for _, m := range rows {
		if len(subset) > 0 && !subset[m.Case] {
			continue
		}
		in, e := bounded50ReadInput(dir, m.Case)
		if e != nil {
			t.Fatal(e)
		}
		got, e := cp30ReadCertificate(filepath.Join(out, m.Case+".certificate.json"), in, m.Case, m.Mandatory-m.Protected)
		if e != nil {
			t.Fatalf("%s: %v", m.Case, e)
		}
		data, q, e := bounded50AuditResult(dir, m.Case, in, got)
		if e != nil || data.Case != m {
			t.Fatalf("%s: audit/manifest mismatch: %v", m.Case, e)
		}
		t.Logf("BOUNDED50_RESULT_VERIFIED %s %d/%d", m.Case, q.Placed, m.Upper)
		verified++
	}
	if len(subset) > 0 && verified != len(subset) {
		t.Fatalf("unknown subset cases: verified %d/%d", verified, len(subset))
	}
}

// TestBounded50CandidateAudit independently audits an offline neighborhood
// repair candidate before it can be promoted to a saved certificate. The
// candidate file is only a search result; the original deterministic input,
// clinical validator, fairness audit and upper-bound proof remain authoritative.
func TestBounded50CandidateAudit(t *testing.T) {
	candidatePath := os.Getenv("CLINIC_BOUNDED50_CANDIDATE_FILE")
	if candidatePath == "" {
		t.Skip("explicit offline candidate audit required")
	}
	name := os.Getenv("CLINIC_BOUNDED50_CASE")
	dir := os.Getenv("CLINIC_BOUNDED50_INPUT_DIR")
	out := os.Getenv("CLINIC_BOUNDED50_RESULT_DIR")
	if name == "" || dir == "" || out == "" {
		t.Fatal("missing explicit candidate audit paths")
	}
	in, err := bounded50ReadInput(dir, name)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(candidatePath)
	if err != nil {
		t.Fatal(err)
	}
	var result scheduleResponse
	if err = json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Appointments) == 0 {
		t.Fatal("candidate has no appointments")
	}
	plans := make(map[int]patientPlan, len(in.plans))
	for _, plan := range in.plans {
		plans[plan.PatientNumber] = plan
	}
	for i := range result.Appointments {
		a := &result.Appointments[i]
		if a.PatientNumber == nil {
			t.Fatalf("candidate appointment %d has no patient", i)
		}
		if _, ok := plans[*a.PatientNumber]; !ok {
			t.Fatalf("candidate appointment %d has unknown patient %d", i, *a.PatientNumber)
		}
		p, ok := in.procedures[a.ProcedureID]
		if !ok {
			t.Fatalf("candidate appointment %d has unknown procedure %q", i, a.ProcedureID)
		}
		if a.ID == "" {
			a.ID = fmt.Sprintf("window-repair-%d-%s-%s", *a.PatientNumber, a.ProcedureID, a.StartAt)
		}
		if a.Title == "" {
			a.Title = fmt.Sprintf("Пациент %d · %s", *a.PatientNumber, p.Name)
		}
		if a.Description == "" {
			a.Description = fmt.Sprintf("%d мин + %d мин подготовка", p.DurationMinutes, p.PreparationMinutes)
		}
		if a.Color == "" {
			a.Color = "blue"
			if p.IsRelaxing {
				a.Color = "teal"
			}
		}
		if a.Status == "" {
			a.Status = "scheduled"
		}
		if a.Room == "" {
			a.Room = p.Room
		}
		a.GeneratedByPlanner = true
		a.Optional = p.IsOptional
	}
	result.ScheduledCount = len(result.Appointments)
	result.UnscheduledCount = mandatoryDemand(in.plans, in.procedures) - result.ScheduledCount
	data, quality, err := bounded50AuditResult(dir, name, in, result)
	if err != nil {
		t.Fatal(err)
	}
	if err = cp30WriteCertificate(out, in, name, result); err != nil {
		t.Fatal(err)
	}
	t.Logf("BOUNDED50_CANDIDATE_AUDITED %s %d/%d worst=%.1f%%", name, quality.Placed, data.Case.Upper, 100*quality.WorstRatio)
}
