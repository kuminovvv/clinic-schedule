package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Constructive full-course benchmarks. These are separate from the previous
// 15 arbitrary-demand courses: the required quantities come from a planted
// timetable built without invoking either scheduler.
type planted15Spec struct {
	name                                                                             string
	patients, days, kinds, rooms, daily                                              int
	stagger, absent, external, short, prep, alternatives, protected, optional, mixed bool
}

var planted15Specs = [...]planted15Spec{
	{"Один пациент, короткий курс", 1, 3, 2, 2, 2, false, false, false, false, false, false, false, false, false},
	{"Два пациента, разные планы", 2, 7, 4, 3, 2, false, false, false, false, false, false, false, false, false},
	{"Очередь к общим кабинетам", 4, 7, 5, 2, 3, false, false, false, false, false, false, false, false, false},
	{"Разные даты поступления", 3, 10, 5, 3, 3, true, false, false, false, false, false, false, false, false},
	{"Отсутствия в течение курса", 5, 12, 6, 4, 3, false, true, false, false, false, false, false, false, false},
	{"Обязательная подготовка", 4, 14, 6, 4, 3, false, false, false, false, true, false, false, false, false},
	{"Альтернативы подготовки", 5, 14, 7, 4, 3, true, false, false, false, true, true, false, false, false},
	{"Дополнительные процедуры", 5, 14, 7, 4, 3, false, false, false, false, false, false, false, true, false},
	{"Защищённый ручной сеанс", 5, 15, 7, 4, 3, false, false, false, false, false, false, true, false, false},
	{"Разные длительности", 7, 21, 8, 5, 3, true, false, false, false, false, false, false, false, false},
	{"Внешняя занятость кабинетов", 9, 21, 9, 4, 3, false, false, true, false, false, false, false, false, false},
	{"Индивидуальные сроки", 10, 28, 9, 5, 3, true, true, false, false, false, false, false, false, true},
	{"Короткий рабочий день", 12, 28, 9, 4, 3, true, false, false, true, false, false, false, false, true},
	{"Большой курс с подготовкой", 14, 35, 10, 5, 3, true, true, true, false, true, false, false, false, true},
	{"Пиковый курс с ограничениями", 18, 42, 12, 4, 4, true, true, true, true, true, true, false, true, true},
}

type planted15Case struct {
	input                                        referenceInput
	fullPlans                                    []patientPlan
	witness                                      scheduleResponse
	protected                                    []appointment
	optionalDemand, fullDemand                   int
	name                                         string
	steps                                        []string
	patients, kinds, rooms, days, absences, busy int
}

func makePlanted15Case(index int) (planted15Case, error) {
	var c planted15Case
	if index < 1 || index > len(planted15Specs) {
		return c, fmt.Errorf("invalid scenario %d", index)
	}
	spec := planted15Specs[index-1]
	start := time.Date(2027, 2, 1, 0, 0, 0, 0, time.Local).AddDate(0, 0, (index-1)*7)
	return makePlantedSpec(index, spec, start, nil)
}

// A nil RNG preserves the original benchmark exactly. The independent suite
// uses a separate deterministic seed for every workload, not solver output.
func makePlantedSpec(index int, spec planted15Spec, start time.Time, rng *rand.Rand) (planted15Case, error) {
	key := start.Format("2006-01-02")
	c := planted15Case{
		input: referenceInput{start: start, cfg: settings{TimeStepMinutes: 10, WorkWeek: defaultWorkWeek()}, procedures: map[string]procedure{}, absences: map[int]map[string]bool{}},
		name:  spec.name, patients: spec.patients, kinds: spec.kinds, rooms: spec.rooms, days: spec.days,
		steps: []string{"Выбрать дату плана " + key, "Настроить процедуры, длительности, кабинеты и частоту",
			fmt.Sprintf("Добавить %d пациентов с индивидуальными назначениями", spec.patients)},
	}
	if spec.short {
		for i := range c.input.cfg.WorkWeek {
			if c.input.cfg.WorkWeek[i].Open {
				c.input.cfg.WorkWeek[i].End = "14:00"
				c.input.cfg.WorkWeek[i].Breaks = []weeklyBreak{{ID: "pause", Name: "Перерыв", Start: "11:30", End: "12:00"}}
			}
		}
		c.steps = append(c.steps, "Сократить часы работы и назначить перерыв")
	}
	ids := make([]string, spec.kinds)
	for j := range ids {
		id := fmt.Sprintf("planted-%02d-%02d", index, j+1)
		ids[j] = id
		room := fmt.Sprintf("Кабинет %d", j%spec.rooms+1)
		if j%4 == 3 {
			room = fmt.Sprintf(" кабинет %d ", j%spec.rooms+1)
		}
		p := procedure{ID: id, Position: j, Name: user15Names[(j+index+3)%len(user15Names)],
			DurationMinutes:    []int{20, 30, 40, 50}[(j+index)%4],
			PreparationMinutes: 10 * (j % 5 / 4),
			MinIntervalDays:    []int{1, 2, 1, 3, 1}[(j+index)%5],
			DefaultWeeklyCount: []int{3, 4, 5, 2, 4}[(j*2+index)%5], Room: room}
		if spec.prep && (j == 0 || (spec.alternatives && j == 1)) {
			p.IsRelaxing = true
			p.MinIntervalDays = 1
			p.DefaultWeeklyCount = 5
		}
		if spec.optional && j == spec.kinds-1 {
			p.IsOptional = true
		}
		if rng != nil {
			p.DurationMinutes = []int{20, 30, 40, 50, 60}[rng.Intn(5)]
			p.PreparationMinutes = []int{0, 0, 10, 20}[rng.Intn(4)]
			p.Room = fmt.Sprintf("Кабинет %d", 1+rng.Intn(spec.rooms))
			if j%4 == 3 {
				p.Room = " " + strings.ToLower(p.Room) + " "
			}
			if !p.IsRelaxing {
				p.MinIntervalDays = 1 + rng.Intn(3)
				p.DefaultWeeklyCount = 2 + rng.Intn(4)
			}
		}
		c.input.procedures[id] = p
	}
	if spec.external {
		other := 9900
		for d := 0; d < spec.days+7; d++ {
			date := start.AddDate(0, 0, d)
			if date.Weekday() != time.Tuesday && date.Weekday() != time.Thursday {
				continue
			}
			c.input.occupied = append(c.input.occupied, timeSlot{
				start: date.Add(9*time.Hour + 30*time.Minute), end: date.Add(11 * time.Hour),
				room: fmt.Sprintf("Кабинет %d", 1+(d/7)%spec.rooms), patient: &other, sourcePlanDate: "2026-01-01"})
			c.busy++
		}
		c.steps = append(c.steps, "Учитывать брони кабинетов из других курсов")
	}
	plans := make([]patientPlan, spec.patients)
	horizon := 0
	for i := range plans {
		stay := spec.days
		if spec.mixed {
			stay = max(7, spec.days-((i*3)%11))
		}
		offset := 0
		if spec.stagger {
			offset = i % 5
		}
		if rng != nil {
			if spec.stagger {
				offset = rng.Intn(6)
			}
			if spec.mixed {
				stay = max(7, spec.days-rng.Intn(9))
			}
		}
		horizon = max(horizon, offset+stay)
		arrival := start.AddDate(0, 0, offset)
		severity := []string{"low", "medium", "high"}[(i+index)%3]
		if spec.prep && i%2 == 0 {
			severity = "high"
		}
		plans[i] = patientPlan{PatientNumber: i + 1, Severity: severity, StayDays: stay, StartOffset: offset,
			ArrivalDate: arrival.Format("2006-01-02"), DepartureDate: arrival.AddDate(0, 0, stay-1).Format("2006-01-02"),
			CourseKey: key, ProcedureCounts: map[string]int{}, ProcedurePrerequisites: map[string]string{},
			ProcedurePrerequisiteAlternatives: map[string][]string{}}
		if spec.absent && stay > 7 && i%3 != 2 {
			for _, delta := range []int{2 + i%4, 7 + i%3} {
				if delta >= stay {
					continue
				}
				if c.input.absences[i+1] == nil {
					c.input.absences[i+1] = map[string]bool{}
				}
				c.input.absences[i+1][arrival.AddDate(0, 0, delta).Format("2006-01-02")] = true
				c.absences++
			}
		}
		if spec.prep && severity == "high" {
			if spec.alternatives {
				plans[i].ProcedurePrerequisiteAlternatives[ids[2]] = []string{ids[0], ids[1]}
			} else {
				plans[i].ProcedurePrerequisites[ids[2]] = ids[0]
			}
		}
	}
	if spec.absent {
		c.steps = append(c.steps, "Указать дни отсутствия пациентов")
	}
	if spec.prep {
		c.steps = append(c.steps, "Назначить подготовку перед сложной процедурой")
	}
	if spec.alternatives {
		c.steps = append(c.steps, "Выбрать альтернативные процедуры подготовки")
	}

	// Independent first-fit witness. Quantities are inferred from this calendar,
	// so all prescriptions have a concrete complete solution before v16 runs.
	slots := []appointment{}
	usage := map[int]map[string][]time.Time{}
	canAdd := func(n int, id string, date, from time.Time, extra []appointment) (appointment, bool) {
		p := c.input.procedures[id]
		priorDates := usage[n][id]
		inWeek := 0
		for _, prior := range priorDates {
			delta := abs64(calendarDayNumber(date) - calendarDayNumber(prior))
			if delta < int64(p.MinIntervalDays) {
				return appointment{}, false
			}
			if delta < 7 {
				inWeek++
			}
		}
		if inWeek >= p.DefaultWeeklyCount {
			return appointment{}, false
		}
		duration := time.Duration(p.DurationMinutes+p.PreparationMinutes) * time.Minute
		for at := from; at.Before(date.Add(16 * time.Hour)); at = at.Add(10 * time.Minute) {
			end := at.Add(duration)
			if !c.input.cfg.allowsAppointment(at, end) || !courseGridAligned(c.input.cfg, at) {
				continue
			}
			blocked := false
			for _, o := range c.input.occupied {
				if at.Before(o.end) && end.After(o.start) && (o.patient == nil || *o.patient == n || sameRoom(o.room, p.Room)) {
					blocked = true
					break
				}
			}
			if blocked {
				continue
			}
			for _, a := range slots {
				s, _ := time.ParseInLocation("2006-01-02T15:04", a.StartAt, time.Local)
				z, _ := time.ParseInLocation("2006-01-02T15:04", a.EndAt, time.Local)
				if at.Before(z) && end.After(s) && (*a.PatientNumber == n || sameRoom(a.Room, p.Room)) {
					blocked = true
					break
				}
			}
			if blocked {
				continue
			}
			for _, a := range extra {
				s, _ := time.ParseInLocation("2006-01-02T15:04", a.StartAt, time.Local)
				z, _ := time.ParseInLocation("2006-01-02T15:04", a.EndAt, time.Local)
				if at.Before(z) && end.After(s) && (*a.PatientNumber == n || sameRoom(a.Room, p.Room)) {
					blocked = true
					break
				}
			}
			if !blocked {
				patient := n
				return appointment{ID: fmt.Sprintf("plant-%02d-%06d", index, len(slots)+len(extra)),
					PatientNumber: &patient, ProcedureID: id, Room: p.Room, StartAt: at.Format("2006-01-02T15:04"),
					EndAt: end.Format("2006-01-02T15:04"), Status: "scheduled", GeneratedByPlanner: true, SourcePlanDate: key}, true
			}
		}
		return appointment{}, false
	}
	add := func(a appointment) {
		slots = append(slots, a)
		at, _ := time.ParseInLocation("2006-01-02T15:04", a.StartAt, time.Local)
		n := *a.PatientNumber
		if usage[n] == nil {
			usage[n] = map[string][]time.Time{}
		}
		usage[n][a.ProcedureID] = append(usage[n][a.ProcedureID], at)
		plans[n-1].ProcedureCounts[a.ProcedureID]++
	}
	for d := 0; d < horizon; d++ {
		date := start.AddDate(0, 0, d)
		var order []int
		if rng != nil {
			order = rng.Perm(spec.patients)
		}
		for j := 0; j < spec.patients; j++ {
			n := 1 + (j+d)%spec.patients
			if rng != nil {
				n = 1 + order[j]
			}
			plan := plans[n-1]
			if d < plan.StartOffset || d >= plan.StartOffset+plan.StayDays || c.input.absences[n][date.Format("2006-01-02")] {
				continue
			}
			earliest := date.Add(9*time.Hour + time.Duration((n+d+index)%3)*10*time.Minute)
			if spec.prep && plan.Severity == "high" && (d+n+index)%3 == 0 {
				prepID := ids[0]
				if spec.alternatives && (d+n)%2 == 0 {
					prepID = ids[1]
				}
				if prep, ok := canAdd(n, prepID, date, earliest, nil); ok {
					end, _ := time.ParseInLocation("2006-01-02T15:04", prep.EndAt, time.Local)
					if target, ok := canAdd(n, ids[2], date, end, []appointment{prep}); ok {
						add(prep)
						add(target)
						earliest, _ = time.ParseInLocation("2006-01-02T15:04", target.EndAt, time.Local)
					}
				}
			}
			for k := 0; k < spec.daily; k++ {
				pi := (n*3 + d + k*5 + index) % spec.kinds
				if rng != nil {
					pi = rng.Intn(spec.kinds)
				}
				id := ids[pi]
				p := c.input.procedures[id]
				if p.IsOptional || (spec.prep && plan.Severity == "high" && (p.IsRelaxing || pi == 2)) {
					continue
				}
				if a, ok := canAdd(n, id, date, earliest, nil); ok {
					add(a)
					if spec.prep && plan.Severity == "high" {
						earliest, _ = time.ParseInLocation("2006-01-02T15:04", a.EndAt, time.Local)
					}
				}
			}
		}
	}
	if len(slots) == 0 {
		return c, fmt.Errorf("scenario %d has no witness sessions", index)
	}
	for i := range plans {
		for _, id := range ids {
			if plans[i].ProcedureCounts[id] > 0 {
				plans[i].ProcedureIDs = append(plans[i].ProcedureIDs, id)
			}
		}
		if len(plans[i].ProcedureIDs) == 0 {
			return c, fmt.Errorf("scenario %d patient %d has no sessions", index, i+1)
		}
		if spec.optional && i%2 == 0 {
			id := ids[len(ids)-1]
			plans[i].ProcedureIDs = append(plans[i].ProcedureIDs, id)
			plans[i].ProcedureCounts[id] = 2
		}
		if rng != nil {
			for target := range plans[i].ProcedurePrerequisites {
				if plans[i].ProcedureCounts[target] == 0 {
					delete(plans[i].ProcedurePrerequisites, target)
				}
			}
			for target := range plans[i].ProcedurePrerequisiteAlternatives {
				if plans[i].ProcedureCounts[target] == 0 {
					delete(plans[i].ProcedurePrerequisiteAlternatives, target)
				}
			}
		}
		if err := validateCoursePrerequisites(plans[i], c.input.procedures); err != nil {
			return c, fmt.Errorf("patient %d: %w", i+1, err)
		}
	}
	c.fullPlans = plans
	mandatory, optional, err := mandatoryCoursePlans(catalogOptionalPlans(plans, c.input.procedures))
	if err != nil {
		return c, err
	}
	c.optionalDemand = optional
	c.fullDemand = mandatoryDemand(mandatory, c.input.procedures)
	c.input.plans = mandatory
	c.witness = scheduleResponse{Appointments: slots, ScheduledCount: len(slots)}
	if c.fullDemand != len(slots) {
		return c, fmt.Errorf("demand %d != planted slots %d", c.fullDemand, len(slots))
	}
	if spec.protected {
		idx := -1
		for j, a := range slots {
			if a.PatientNumber != nil && *a.PatientNumber == 1 {
				idx = j
				break
			}
		}
		if idx < 0 {
			return c, fmt.Errorf("no protected slot")
		}
		fixed := slots[idx]
		fixed.ManuallyModified = true
		c.protected = []appointment{fixed}
		a, _ := time.ParseInLocation("2006-01-02T15:04", fixed.StartAt, time.Local)
		z, _ := time.ParseInLocation("2006-01-02T15:04", fixed.EndAt, time.Local)
		n := *fixed.PatientNumber
		c.input.occupied = append(c.input.occupied, timeSlot{id: fixed.ID, patient: &n, procedureID: fixed.ProcedureID,
			room: fixed.Room, sourcePlanDate: key, start: a, end: z})
		c.input.plans[0].ProcedureCounts[fixed.ProcedureID]--
		if c.input.plans[0].ProcedureCounts[fixed.ProcedureID] == 0 {
			keep := []string{}
			for _, id := range c.input.plans[0].ProcedureIDs {
				if id != fixed.ProcedureID {
					keep = append(keep, id)
				}
			}
			c.input.plans[0].ProcedureIDs = keep
		}
		c.witness.Appointments = append(append([]appointment(nil), slots[:idx]...), slots[idx+1:]...)
		c.witness.ScheduledCount--
		c.steps = append(c.steps, "Сохранить вручную защищённый сеанс")
	}
	c.steps = append(c.steps, "Запросить preview без передачи расписания-свидетельства")
	if c.fullDemand < 1 || c.fullDemand > 3000 {
		return c, fmt.Errorf("invalid demand %d", c.fullDemand)
	}
	if err := referenceValidate(c.input, c.witness); err != nil {
		return c, fmt.Errorf("planted witness invalid: %w", err)
	}
	if len(c.protected) > 0 {
		full := c.witness
		full.ScheduledCount += len(c.protected)
		if err := validateFinalCourse(c.input.start, c.fullPlans, c.input.procedures, c.input.cfg, c.input.occupied, c.input.absences, c.protected, full); err != nil {
			return c, fmt.Errorf("protected witness invalid: %w", err)
		}
	}
	return c, nil
}

func TestPlanted15WitnessValidity(t *testing.T) {
	for i := range planted15Specs {
		c, err := makePlanted15Case(i + 1)
		if err != nil {
			t.Fatalf("case %02d: %v", i+1, err)
		}
		if c.witness.UnscheduledCount != 0 || c.witness.ScheduledCount+len(c.protected) != c.fullDemand {
			t.Fatalf("case %02d: incomplete constructed reference", i+1)
		}
		fmt.Printf("PLANTED15_WITNESS case=%02d patients=%d days=%d kinds=%d rooms=%d demand=%d absences=%d busy=%d protected=%d\n",
			i+1, c.patients, c.days, c.kinds, c.rooms, c.fullDemand, c.absences, c.busy, len(c.protected))
	}
}

func TestPlanted15Preview(t *testing.T) {
	raw := os.Getenv("CLINIC_PLANTED15_CASE")
	if raw == "" {
		t.Skip("opt-in reference benchmark")
	}
	index, err := strconv.Atoi(raw)
	if err != nil {
		t.Fatal(err)
	}
	c, err := benchmarkPlantedCase(index)
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	// The scheduler sees only the requested plan and resource constraints.
	// The constructed witness is withheld (never used as a hint).
	budget := adaptivePreviewBudget
	if raw := os.Getenv("CLINIC_PLANTED15_PREVIEW_BUDGET_SECONDS"); raw != "" {
		seconds, e := strconv.Atoi(raw)
		if e != nil || (seconds != 20 && seconds != 30 && seconds != 60) {
			t.Fatalf("unsupported benchmark preview budget %q", raw)
		}
		budget = time.Duration(seconds) * time.Second
	}
	shortTrial := os.Getenv("CLINIC_PLANTED15_SHORT_TRIAL") == "1"
	result, stats, err := adaptiveCoursePreviewTrial(context.Background(), c.input.start,
		c.input.plans, c.input.procedures, c.input.cfg, c.input.occupied, c.input.absences, budget, shortTrial)
	if err != nil {
		t.Fatalf("preview error: %v", err)
	}
	if err := referenceValidate(c.input, result); err != nil {
		t.Fatalf("independent reference audit: %v", err)
	}
	if os.Getenv("CLINIC_PLANTED15_LINKED_PROTECTED") == "1" {
		if err := auditLinkedProtected(c, result); err != nil {
			t.Fatalf("full protected audit: %v", err)
		}
	}
	if result.ScheduledCount > c.witness.ScheduledCount {
		t.Fatal("invalid count above known full-demand bound")
	}
	if len(c.protected) > 0 {
		full := result
		full.ScheduledCount += len(c.protected)
		if err := validateFinalCourse(c.input.start, c.fullPlans, c.input.procedures, c.input.cfg, c.input.occupied, c.input.absences, c.protected, full); err != nil {
			t.Fatalf("protected session lost: %v", err)
		}
	}
	hash, err := c.input.fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("CLINIC_PLANTED15_RESULT_DIR"); dir != "" {
		name := benchmarkPlantedName(index)
		if err := cp30WriteCertificate(dir, c.input, name+".reference", c.witness); err != nil {
			t.Fatal(err)
		}
		if err := cp30WriteCertificate(dir, c.input, name, result); err != nil {
			t.Fatal(err)
		}
	}
	n, d := previewWorstRatio(c.input.plans, c.input.procedures, result)
	if d < 1 {
		t.Fatal("invalid fairness denominator")
	}
	quality, err := cpFairMeasure(c.input, result)
	if err != nil {
		t.Fatal(err)
	}
	row := map[string]any{
		"case": benchmarkPlantedName(index), "title": c.name,
		"patients": c.patients, "days": c.days, "kinds": c.kinds, "rooms": c.rooms,
		"mandatory": c.fullDemand, "placed": result.ScheduledCount + len(c.protected),
		"missing": result.UnscheduledCount, "protected": len(c.protected),
		"absences": c.absences, "busy": c.busy, "optionalRequested": c.optionalDemand,
		"worstPatientPercent": 100 * float64(n) / float64(d), "waitingMinutes": quality.TotalGapMinutes,
		"wallSeconds": time.Since(started).Seconds(), "inputSHA256": hash, "preview": stats,
		"budgetSeconds": int(budget / time.Second), "shortTrial": shortTrial,
	}
	data, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("PLANTED15_JSON %s\n", data)
}

// A controlled diagnostic of the repair phase, not a fresh course benchmark.
// Read only the previously found, independently audited solver incumbent.
func TestPlanted15SavedNearFull(t *testing.T) {
	inputDir := os.Getenv("CLINIC_PLANTED15_REPAIR_INPUT")
	outputDir := os.Getenv("CLINIC_PLANTED15_RESULT_DIR")
	if inputDir == "" {
		t.Skip("opt-in saved incumbent repair")
	}
	index, err := strconv.Atoi(os.Getenv("CLINIC_PLANTED15_CASE"))
	if err != nil || outputDir == "" {
		t.Fatal("repair case and output directory required")
	}
	c, err := benchmarkPlantedCase(index)
	if err != nil {
		t.Fatal(err)
	}
	name := benchmarkPlantedName(index)
	total := mandatoryDemand(c.input.plans, c.input.procedures)
	old, err := cp30ReadCertificate(filepath.Join(inputDir, name+".certificate.json"), c.input, name, total)
	if err != nil {
		t.Fatal(err)
	}
	if old.UnscheduledCount == 0 {
		t.Fatal("expected incomplete incumbent")
	}
	linkedProtected := len(c.protected) > 0 && os.Getenv("CLINIC_PLANTED15_LINKED_PROTECTED") == "1"
	if len(c.protected) > 0 {
		if !linkedProtected || !previewSegmentFixedTrialEligible(c.input.start, c.input.plans, c.input.procedures, c.input.occupied, true) {
			t.Fatal("fixed repair requires an explicitly selected linked-protected reference and valid fixed matching")
		}
		if err := auditLinkedProtected(c, old); err != nil {
			t.Fatalf("protected incumbent audit: %v", err)
		}
	}
	options := map[string]string{
		"CLINIC_CP_SECONDS": "4", "CLINIC_CP_WORKERS": "2", "CLINIC_CP_SEARCH_SEED": "2",
		"CLINIC_CP_TIME_UNIT_MINUTES": "10", "CLINIC_CP_SEARCH_FULL_ONLY": "0",
		"CLINIC_CP_SEARCH_MAX_ONLY": "1", "CLINIC_CP_SEARCH_PACKING": "1",
		"CLINIC_CP_SEARCH_SPARSE_FROZEN": "1", "CLINIC_CP_SEARCH_NEIGHBORHOOD": "near-full-room",
	}
	if mode := os.Getenv("CLINIC_PLANTED15_REPAIR_MODE"); mode == "cover" || mode == "cover-hint" {
		options["CLINIC_CP_SEARCH_NEAR_FULL_COVER"] = "1"
		if mode == "cover-hint" {
			options["CLINIC_CP_SEARCH_NEAR_FULL_REPAIR_HINT"] = "1"
		}
	} else if mode == "hint" {
		options["CLINIC_CP_SEARCH_NEAR_FULL_REPAIR_HINT"] = "1"
	} else if mode == "max" {
		options["CLINIC_CP_SEARCH_NEAR_FULL_MAX"] = "1"
	}
	started := time.Now()
	var info optimizerResult
	got, err := createCourseScheduleCPTrialWithOptions(context.Background(), c.input.start, c.input.plans, c.input.procedures, c.input.cfg, c.input.occupied, c.input.absences, old.Appointments, 6*time.Second, &info, &optimizerInvocation{script: "cpsat_compact.py", env: options, canonicalRooms: true})
	best := old
	status := "retained"
	if err == nil {
		if e := referenceValidate(c.input, got); e != nil {
			t.Fatal(e)
		}
		if linkedProtected {
			if e := auditLinkedProtected(c, got); e != nil {
				t.Fatalf("protected repair audit: %v", e)
			}
		}
		if got.ScheduledCount > old.ScheduledCount {
			best = got
			status = "improved"
		}
	} else {
		fmt.Printf("REPAIR_REJECTED %v\n", err)
	}
	if err := cp30WriteCertificate(outputDir, c.input, name, best); err != nil {
		t.Fatal(err)
	}
	if err := cp30WriteCertificate(outputDir, c.input, name+".reference", c.witness); err != nil {
		t.Fatal(err)
	}
	fmt.Printf("SAVED_NEAR_FULL case=%s before=%d after=%d total=%d status=%s wall=%.3f solver=%.3f\n", name, old.ScheduledCount, best.ScheduledCount, total, status, time.Since(started).Seconds(), info.SolveSeconds)
}

// Paired comparison on exactly the same validated full incumbent. Not a
// fresh course search and not a claim about end-to-end latency.
func TestPlanted15SavedComfort(t *testing.T) {
	inputDir := os.Getenv("CLINIC_PLANTED15_COMFORT_INPUT")
	if inputDir == "" {
		t.Skip("opt-in saved comfort diagnostic")
	}
	out := os.Getenv("CLINIC_PLANTED15_RESULT_DIR")
	index, err := strconv.Atoi(os.Getenv("CLINIC_PLANTED15_CASE"))
	if err != nil || out == "" {
		t.Fatal("case and result directory required")
	}
	c, err := benchmarkPlantedCase(index)
	if err != nil {
		t.Fatal(err)
	}
	name := benchmarkPlantedName(index)
	old, err := cp30ReadCertificate(filepath.Join(inputDir, name+".certificate.json"), c.input, name, mandatoryDemand(c.input.plans, c.input.procedures))
	if err != nil {
		t.Fatal(err)
	}
	if old.UnscheduledCount != 0 || len(c.protected) > 0 {
		t.Fatal("full unprotected incumbent required")
	}
	before, _, err := cpComfortCompare(old.Appointments, old.Appointments)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"sparse", "daily"} {
		opts := map[string]string{"CLINIC_CP_SECONDS": "2", "CLINIC_CP_WORKERS": "2", "CLINIC_CP_TIME_UNIT_MINUTES": "10", "CLINIC_CP_SEARCH_SEED": "1", "CLINIC_CP_SEARCH_NEIGHBORHOOD": "quality-times", "CLINIC_CP_SEARCH_SPARSE_QUALITY": "1", "CLINIC_CP_SEARCH_MAX_ONLY": "1", "CLINIC_CP_SEARCH_FULL_ONLY": "0"}
		if mode == "daily" {
			opts["CLINIC_CP_SEARCH_DAY_QUALITY"] = "1"
		}
		started := time.Now()
		var info optimizerResult
		got, e := createCourseScheduleCPTrialWithOptions(context.Background(), c.input.start, c.input.plans, c.input.procedures, c.input.cfg, c.input.occupied, c.input.absences, old.Appointments, 4*time.Second, &info, &optimizerInvocation{script: "cpsat_compact.py", env: opts, canonicalRooms: true})
		best, after, status := old, before, "retained"
		if e == nil {
			if e := referenceValidate(c.input, got); e != nil {
				t.Fatal(e)
			}
			_, g, e := cpComfortCompare(old.Appointments, got.Appointments)
			if e != nil || got.ScheduledCount != old.ScheduledCount {
				t.Fatalf("invalid comfort candidate: %v", e)
			}
			if g < before {
				best, after, status = got, g, "improved"
			}
		} else {
			fmt.Printf("COMFORT_REJECTED %s %v\n", mode, e)
		}
		wall := time.Since(started).Seconds()
		dir := filepath.Join(out, mode)
		if e := os.MkdirAll(dir, 0755); e != nil {
			t.Fatal(e)
		}
		if e := cp30WriteCertificate(dir, c.input, name, best); e != nil {
			t.Fatal(e)
		}
		if e := cp30WriteCertificate(dir, c.input, name+".reference", c.witness); e != nil {
			t.Fatal(e)
		}
		if _, e := cp30ReadCertificate(filepath.Join(dir, name+".certificate.json"), c.input, name, old.ScheduledCount); e != nil {
			t.Fatal(e)
		}
		fmt.Printf("SAVED_COMFORT case=%s mode=%s count=%d before=%d after=%d status=%s wall=%.3f solver=%.3f\n", name, mode, best.ScheduledCount, before, after, status, wall, info.SolveSeconds)
	}
}

func TestPlanted15SavedCertificates(t *testing.T) {
	dir := os.Getenv("CLINIC_PLANTED15_VERIFY_DIR")
	if dir == "" {
		t.Skip("opt-in revalidation of constructive references")
	}
	indices := []int{}
	if raw := os.Getenv("CLINIC_PLANTED15_VERIFY_INDICES"); raw != "" {
		for _, value := range strings.Split(raw, ",") {
			i, err := strconv.Atoi(strings.TrimSpace(value))
			if err != nil || i < 1 || i > len(planted15Specs) {
				t.Fatalf("invalid certificate case index %q", value)
			}
			indices = append(indices, i)
		}
	} else {
		for i := range planted15Specs {
			indices = append(indices, i+1)
		}
	}
	for _, i := range indices {
		c, err := benchmarkPlantedCase(i)
		if err != nil {
			t.Fatal(err)
		}
		name := benchmarkPlantedName(i)
		remaining := c.fullDemand - len(c.protected)
		reference, err := cp30ReadCertificate(filepath.Join(dir, name+".reference.certificate.json"), c.input, name+".reference", remaining)
		if err != nil {
			t.Fatalf("%s witness: %v", name, err)
		}
		got, err := cp30ReadCertificate(filepath.Join(dir, name+".certificate.json"), c.input, name, remaining)
		if err != nil {
			t.Fatalf("%s solver result: %v", name, err)
		}
		if reference.ScheduledCount != remaining || reference.UnscheduledCount != 0 || got.ScheduledCount > reference.ScheduledCount {
			t.Fatalf("%s has no full feasible witness", name)
		}
		if os.Getenv("CLINIC_PLANTED15_LINKED_PROTECTED") == "1" {
			for _, result := range []scheduleResponse{reference, got} {
				if err := auditLinkedProtected(c, result); err != nil {
					t.Fatalf("%s protected audit: %v", name, err)
				}
			}
		}
		fmt.Printf("PLANTED15_CERTIFICATE case=%s demand=%d placed=%d confirmedFullFeasible=true\n",
			name, c.fullDemand, got.ScheduledCount+len(c.protected))
	}
}

func TestPlanted15ExportInputs(t *testing.T) {
	dir := os.Getenv("CLINIC_PLANTED15_EXPORT_DIR")
	if dir == "" {
		t.Skip("opt-in reviewable input export")
	}
	for i := range planted15Specs {
		c, err := benchmarkPlantedCase(i + 1)
		if err != nil {
			t.Fatal(err)
		}
		payload := courseOptimizerPayload(c.input.start, c.input.plans, c.input.procedures, c.input.cfg, c.input.occupied, c.input.absences, nil)
		raw, err := json.MarshalIndent(map[string]any{
			"title": c.name, "userActions": c.steps, "knownFeasibleMandatory": c.fullDemand,
			"optionalRequested": c.optionalDemand, "protected": c.protected,
			"userPlans": c.fullPlans, "input": payload,
		}, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, benchmarkPlantedName(i+1)+".input.json")
		f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if err != nil {
			t.Fatal(err)
		}
		_, e1 := f.Write(append(raw, '\n'))
		e2 := f.Close()
		if e1 != nil || e2 != nil {
			t.Fatalf("%s: %v %v", file, e1, e2)
		}
	}
}
