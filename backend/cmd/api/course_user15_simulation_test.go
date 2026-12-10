package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// These inputs imitate fields a user enters in "Составить курс": a date,
// patient rows, admission dates, severity, selected procedures and their
// quantities. The catalogue, unavailable days, manual session and room
// occupancy are synthetic. No database or live clinic information is used.
type user15Profile struct {
	Name                         string
	Patients, Stay, Kinds, Rooms int
	Stagger, Load                int
	Absences, Busy, Preparation  bool
	Alternatives, Optional       bool
	ShortDay, VariableStay       bool
	Protected                    bool
}

var user15Profiles = [...]user15Profile{
	{"Первый короткий курс", 1, 3, 2, 2, 0, 65, false, false, false, false, false, false, false, false},
	{"Два пациента и разные процедуры", 2, 7, 4, 3, 0, 75, false, false, false, false, false, false, false, false},
	{"Очередь к общему кабинету", 4, 7, 5, 2, 0, 95, false, false, false, false, false, false, false, false},
	{"Пациенты поступают в разные дни", 3, 10, 5, 4, 2, 85, false, false, false, false, false, false, false, false},
	{"Изменение дат из-за отсутствий", 5, 9, 6, 4, 1, 85, true, false, false, false, false, false, false, false},
	{"Подготовка перед сложной процедурой", 3, 14, 6, 4, 0, 80, false, false, true, false, false, false, false, false},
	{"Выбор альтернативной подготовки", 4, 14, 7, 4, 1, 75, false, false, true, true, false, false, false, false},
	{"Дополнительные процедуры в свободных окнах", 4, 12, 6, 4, 0, 70, false, false, false, false, true, false, false, false},
	{"Повторная генерация с ручной записью", 3, 10, 5, 3, 0, 65, false, false, false, false, false, false, false, true},
	{"Длительности и подготовка кабинета", 6, 14, 8, 5, 1, 90, false, false, false, false, false, false, false, false},
	{"Внешняя занятость кабинетов", 8, 14, 8, 3, 0, 105, false, true, false, false, false, false, false, false},
	{"Разная длительность пребывания", 6, 28, 9, 5, 3, 90, true, false, false, false, false, false, true, false},
	{"Ограничение частоты и короткий день", 9, 21, 7, 4, 1, 100, false, false, false, false, false, true, false, false},
	{"Большой курс с подготовкой и отсутствиями", 12, 30, 10, 5, 2, 105, true, true, true, false, false, false, true, false},
	{"Пиковый спрос с дополнительными процедурами", 16, 42, 12, 4, 2, 115, true, true, true, true, true, true, true, false},
}

var user15Names = [...]string{
	"Двигательная практика", "Сенсорная адаптация", "Координационная тренировка",
	"Дыхательная практика", "Функциональная гимнастика", "Когнитивный тренинг",
	"Мелкая моторика", "Индивидуальная реабилитация", "Логопедическая практика",
	"Тренировка равновесия", "Упражнения на внимание", "Мягкая растяжка",
	"Восстановительный сеанс", "Обучение навыкам", "Групповая практика",
	"Модуль релаксации", "Тренировка ходьбы", "Психомоторный тренинг",
}

type user15Input struct {
	Reference         referenceInput
	FullPlans         []patientPlan
	Protected         []appointment
	OptionalRequested int
	Label             string
	Scenario          int
	Kinds             int
	Rooms             int
	AbsenceDays       int
	ExternalBlocks    int
	FullDemand        int
	Steps             []string
}

func makeUser15Input(index int) (user15Input, error) {
	var scenario user15Input
	if index < 1 || index > len(user15Profiles) {
		return scenario, fmt.Errorf("unknown user scenario %d", index)
	}
	spec := user15Profiles[index-1]
	day := time.Date(2027, 1, 4, 0, 0, 0, 0, time.Local).AddDate(0, 0, (index-1)*7)
	startKey := day.Format("2006-01-02")
	scenario = user15Input{
		Label: spec.Name, Scenario: index, Kinds: spec.Kinds, Rooms: spec.Rooms,
		Steps: []string{"Выбрать дату плана " + startKey, "Создать или настроить каталог процедур",
			fmt.Sprintf("Добавить пациентов: %d", spec.Patients), "Указать поступление, выезд, тяжесть и количество сеансов"},
		Reference: referenceInput{start: day, procedures: map[string]procedure{},
			cfg:      settings{TimeStepMinutes: 10, WorkWeek: defaultWorkWeek()},
			absences: map[int]map[string]bool{}},
	}
	if spec.ShortDay {
		for i := range scenario.Reference.cfg.WorkWeek {
			if scenario.Reference.cfg.WorkWeek[i].Open {
				scenario.Reference.cfg.WorkWeek[i].End = "14:00"
				scenario.Reference.cfg.WorkWeek[i].Breaks = []weeklyBreak{{ID: "pause", Name: "Перерыв", Start: "11:30", End: "12:00"}}
			}
		}
		scenario.Steps = append(scenario.Steps, "Изменить рабочие часы и перерыв клиники")
	}
	ids := make([]string, spec.Kinds)
	for j := range ids {
		id := fmt.Sprintf("synthetic-%02d-%02d", index, j+1)
		ids[j] = id
		minutes := []int{20, 30, 40, 50, 60, 30, 40, 20}[((j*3)+(index-1))%8]
		interval := 1
		if j > 1 && (j+index)%5 == 0 {
			interval = 2
		}
		if index == 13 && j%3 == 0 {
			interval = 3
		}
		weekly := []int{3, 5, 2, 4, 5, 3}[((j + index - 1) % 6)]
		roomNumber := j%spec.Rooms + 1
		room := fmt.Sprintf("Кабинет %d", roomNumber)
		if j > 0 && j%4 == 0 {
			room = fmt.Sprintf(" кабинет %d ", roomNumber)
		}
		p := procedure{
			ID: id, Position: j,
			Name:            user15Names[(j+index-1)%len(user15Names)],
			DurationMinutes: minutes, PreparationMinutes: (j % 4 / 3) * 10,
			MinIntervalDays: interval, DefaultWeeklyCount: weekly, Room: room,
		}
		if spec.Preparation && (j == 0 || (spec.Alternatives && j == 1)) {
			p.IsRelaxing = true
			p.MinIntervalDays = 1
			p.DefaultWeeklyCount = 5
		}
		if spec.Optional && j == spec.Kinds-1 {
			p.IsOptional = true
		}
		scenario.Reference.procedures[id] = p
	}
	for i := 0; i < spec.Patients; i++ {
		stay := spec.Stay
		if spec.VariableStay {
			stay = max(5, spec.Stay-((i*3)%12))
		}
		offset := 0
		if spec.Stagger > 0 {
			offset = (i * spec.Stagger) % (spec.Stagger*4 + 1)
		}
		arrival := day.AddDate(0, 0, offset)
		severity := []string{"medium", "low", "high"}[(i+index)%3]
		if spec.Preparation && i%2 == 0 {
			severity = "high"
		}
		p := patientPlan{PatientNumber: i + 1, Severity: severity,
			ArrivalDate:   arrival.Format("2006-01-02"),
			DepartureDate: arrival.AddDate(0, 0, stay-1).Format("2006-01-02"),
			StayDays:      stay, StartOffset: offset, CourseKey: startKey,
			ProcedureCounts: map[string]int{}, ProcedurePrerequisites: map[string]string{},
			ProcedurePrerequisiteAlternatives: map[string][]string{}}
		pick := 2 + (i+index)%max(1, min(5, spec.Kinds)-1)
		for k := 0; k < pick; k++ {
			j := (i + k*2 + index) % spec.Kinds
			if spec.Preparation && severity == "high" && k == 0 {
				j = 2
			}
			id := ids[j]
			if _, exists := p.ProcedureCounts[id]; exists {
				continue
			}
			proc := scenario.Reference.procedures[id]
			maxByDays := (stay + proc.MinIntervalDays - 1) / proc.MinIntervalDays
			weekly := max(1, int(math.Ceil(float64(stay)*float64(proc.DefaultWeeklyCount)/7)))
			requested := max(1, int(math.Round(float64(weekly*spec.Load)/100)))
			p.ProcedureCounts[id] = min(maxByDays, requested)
			p.ProcedureIDs = append(p.ProcedureIDs, id)
		}
		if spec.Preparation && severity == "high" {
			// The UI adds relaxing prerequisites when a high-severity patient
			// selects a complex procedure. An alternative needs either prep.
			target := ids[2]
			if p.ProcedureCounts[target] == 0 {
				p.ProcedureIDs = append(p.ProcedureIDs, target)
				p.ProcedureCounts[target] = min(3, stay/3)
			}
			if p.ProcedureCounts[ids[0]] == 0 {
				p.ProcedureIDs = append(p.ProcedureIDs, ids[0])
			}
			if spec.Alternatives {
				if p.ProcedureCounts[ids[1]] == 0 {
					p.ProcedureIDs = append(p.ProcedureIDs, ids[1])
				}
				count := p.ProcedureCounts[target]
				p.ProcedureCounts[ids[0]] = max(p.ProcedureCounts[ids[0]], (count+1)/2)
				p.ProcedureCounts[ids[1]] = max(p.ProcedureCounts[ids[1]], count/2)
				p.ProcedurePrerequisiteAlternatives[target] = []string{ids[0], ids[1]}
			} else {
				p.ProcedureCounts[ids[0]] = max(p.ProcedureCounts[ids[0]], p.ProcedureCounts[target])
				p.ProcedurePrerequisites[target] = ids[0]
			}
		}
		if spec.Optional && p.ProcedureCounts[ids[len(ids)-1]] == 0 && i%2 == 0 {
			id := ids[len(ids)-1]
			p.ProcedureIDs = append(p.ProcedureIDs, id)
			p.ProcedureCounts[id] = 2
		}
		if err := normalizePatientTreatmentDates(startKey, &p); err != nil {
			return scenario, err
		}
		if err := validateCoursePrerequisites(p, scenario.Reference.procedures); err != nil {
			return scenario, err
		}
		scenario.FullPlans = append(scenario.FullPlans, p)
		if spec.Absences && i%3 != 2 && stay >= 7 {
			absent := arrival.AddDate(0, 0, 2+(i%4)).Format("2006-01-02")
			scenario.Reference.absences[p.PatientNumber] = map[string]bool{absent: true}
			scenario.AbsenceDays++
		}
	}
	if spec.Absences {
		scenario.Steps = append(scenario.Steps, "Отметить дни отсутствия нескольких пациентов")
	}
	if spec.Preparation {
		scenario.Steps = append(scenario.Steps, "Назначить подготовку перед сложной процедурой")
	}
	if spec.Alternatives {
		scenario.Steps = append(scenario.Steps, "Для отдельных пациентов выбрать альтернативные способы подготовки")
	}
	if spec.Optional {
		scenario.Steps = append(scenario.Steps, "Добавить необязательные процедуры для свободных окон")
	}
	if spec.Busy {
		otherPatient := 8000
		for d := 0; d < spec.Stay+spec.Stagger*4; d++ {
			at := day.AddDate(0, 0, d)
			if at.Weekday() != time.Tuesday && at.Weekday() != time.Thursday {
				continue
			}
			room := scenario.Reference.procedures[ids[(d/7)%spec.Kinds]].Room
			scenario.Reference.occupied = append(scenario.Reference.occupied, timeSlot{
				start: at.Add(9*time.Hour + 30*time.Minute), end: at.Add(12 * time.Hour),
				room: room, patient: &otherPatient, sourcePlanDate: "2026-12-01"})
			scenario.ExternalBlocks++
		}
		scenario.Steps = append(scenario.Steps, "Учесть уже занятые кабинеты по другим курсам")
	}
	fullWithOptional := catalogOptionalPlans(scenario.FullPlans, scenario.Reference.procedures)
	mandatory, optionalRequested, err := mandatoryCoursePlans(fullWithOptional)
	if err != nil {
		return scenario, err
	}
	scenario.OptionalRequested = optionalRequested
	scenario.FullDemand = mandatoryDemand(mandatory, scenario.Reference.procedures)
	if spec.Protected {
		// Simulate a protected manual edit exactly as the API does: leave the
		// booked appointment in occupancy and subtract it from remaining work.
		p := &mandatory[0]
		id := p.ProcedureIDs[0]
		proc := scenario.Reference.procedures[id]
		at, _ := parseISODate(p.ArrivalDate)
		start := at.Add(9 * time.Hour)
		end := start.Add(time.Duration(proc.DurationMinutes+proc.PreparationMinutes) * time.Minute)
		patient := p.PatientNumber
		protected := appointment{ID: "manual-protected-1", PatientNumber: &patient,
			ProcedureID: id, Room: proc.Room, StartAt: start.Format("2006-01-02T15:04"),
			EndAt: end.Format("2006-01-02T15:04"), SourcePlanDate: startKey,
			ManuallyModified: true, GeneratedByPlanner: true}
		scenario.Protected = []appointment{protected}
		scenario.Reference.occupied = append(scenario.Reference.occupied, timeSlot{
			id: protected.ID, patient: &patient, procedureID: id,
			start: start, end: end, room: proc.Room, sourcePlanDate: startKey})
		if err := validateProtectedCourseAppointments(day, scenario.FullPlans, scenario.Reference.procedures,
			scenario.Reference.cfg, scenario.Reference.occupied, scenario.Reference.absences, scenario.Protected); err != nil {
			return scenario, fmt.Errorf("invalid simulated manual edit: %w", err)
		}
		p.ProcedureCounts[id]--
		if p.ProcedureCounts[id] == 0 {
			filtered := []string{}
			for _, candidate := range p.ProcedureIDs {
				if candidate != id {
					filtered = append(filtered, candidate)
				}
			}
			p.ProcedureIDs = filtered
		}
		scenario.Steps = append(scenario.Steps, "Сохранить один вручную исправленный сеанс и повторить preview")
	}
	scenario.Reference.plans = mandatory
	if scenario.FullDemand > 3000 || scenario.FullDemand < 1 {
		return scenario, fmt.Errorf("invalid synthetic user demand: %d", scenario.FullDemand)
	}
	scenario.Steps = append(scenario.Steps, "Нажать «Составить курс процедур» и проверить предварительный результат")
	return scenario, nil
}

func TestUser15InputScenarios(t *testing.T) {
	seen := map[string]bool{}
	for index := 1; index <= len(user15Profiles); index++ {
		s, err := makeUser15Input(index)
		if err != nil {
			t.Fatalf("scenario %d: %v", index, err)
		}
		if seen[s.Label] {
			t.Fatalf("duplicate scenario title: %s", s.Label)
		}
		seen[s.Label] = true
		if len(s.FullPlans) != user15Profiles[index-1].Patients {
			t.Fatal("patient count differs from user setup")
		}
		for _, p := range s.FullPlans {
			if p.ArrivalDate > p.DepartureDate || len(p.ProcedureIDs) == 0 {
				t.Fatalf("%s invalid patient selection: %+v", s.Label, p)
			}
		}
		if err := validateWorkWeekForSimulation(s.Reference.cfg.WorkWeek); err != nil {
			t.Fatalf("%s: %v", s.Label, err)
		}
		fmt.Printf("USER15_INPUT scenario=%02d name=%q patients=%d kinds=%d days=%d mandatory=%d optional=%d absences=%d blocks=%d\n",
			index, s.Label, len(s.FullPlans), s.Kinds, user15Profiles[index-1].Stay,
			s.FullDemand, s.OptionalRequested, s.AbsenceDays, s.ExternalBlocks)
	}
}

func validateWorkWeekForSimulation(week []workingDay) error {
	if !validWorkWeek(week) {
		return fmt.Errorf("invalid clinic work week")
	}
	return nil
}

// In the isolated container this exercises the real Go preview coordinator
// with the same in-memory plans produced by the simulated user actions.
func TestUser15AdaptivePreview(t *testing.T) {
	raw := os.Getenv("CLINIC_USER15_CASE")
	if raw == "" {
		t.Skip("opt-in isolated user scenario simulation")
	}
	index, err := strconv.Atoi(raw)
	if err != nil {
		t.Fatal(err)
	}
	s, err := makeUser15Input(index)
	if err != nil {
		t.Fatal(err)
	}
	in := s.Reference
	started := time.Now()
	mode := os.Getenv("CLINIC_USER15_MODE")
	var result scheduleResponse
	var stats previewSearchStats
	switch mode {
	case "", "adaptive":
		result, stats, err = adaptiveCoursePreview(context.Background(), in.start, in.plans, in.procedures,
			in.cfg, in.occupied, in.absences, adaptivePreviewBudget)
	case "go":
		result, err = createCourseScheduleWithAbsences(in.start, in.plans, in.procedures,
			in.cfg, in.occupied, in.absences)
		if err == nil {
			result, err = finishMandatoryCourseSearch(context.Background(), in.start, in.plans,
				in.procedures, in.cfg, in.occupied, in.absences, result)
		}
	default:
		t.Fatal("invalid user scenario solver mode")
	}
	if err != nil {
		t.Fatalf("user scenario preview failed: %v", err)
	}
	if err := referenceValidate(in, result); err != nil {
		t.Fatalf("independent Go/joint audit: %v", err)
	}
	if result.ScheduledCount+result.UnscheduledCount != mandatoryDemand(in.plans, in.procedures) {
		t.Fatal("remaining mandatory count inconsistent")
	}
	if len(s.Protected) > 0 {
		fullResult := result
		fullResult.ScheduledCount += len(s.Protected)
		if err := validateFinalCourse(in.start, s.FullPlans, in.procedures, in.cfg, in.occupied,
			in.absences, s.Protected, fullResult); err != nil {
			t.Fatalf("protected final schedule: %v", err)
		}
	}
	fullWithOptional := catalogOptionalPlans(s.FullPlans, in.procedures)
	var optional []appointment
	// Match the real API: extra sessions are attempted only after every
	// mandatory session has been placed.
	if result.UnscheduledCount == 0 && s.OptionalRequested > 0 {
		optional, err = addOptionalCourseSessions(fullWithOptional, in.procedures, in.cfg,
			in.occupied, result.Appointments, nil, nil, in.absences)
		if err != nil {
			t.Fatal(err)
		}
	}
	fullResult := result
	fullResult.Appointments = append(append([]appointment(nil), result.Appointments...), optional...)
	fullResult.ScheduledCount += len(s.Protected)
	fullResult.OptionalScheduledCount = len(optional)
	if err := validateFinalCourse(in.start, s.FullPlans, in.procedures, in.cfg, in.occupied,
		in.absences, s.Protected, fullResult); err != nil {
		t.Fatalf("full user course including optional and manual: %v", err)
	}
	fairness, err := cpFairMeasure(in, result)
	if err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("CLINIC_USER15_RESULT_DIR"); dir != "" {
		name := fmt.Sprintf("user-%02d", index)
		if err := cp30WriteCertificate(dir, in, name, result); err != nil {
			t.Fatal(err)
		}
	}
	hash, err := in.fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(struct {
		Case              string             `json:"case"`
		Mode              string             `json:"mode"`
		Title             string             `json:"title"`
		Steps             []string           `json:"steps"`
		Patients          int                `json:"patients"`
		StayDays          int                `json:"stayDays"`
		ProcedureKinds    int                `json:"procedureKinds"`
		Rooms             int                `json:"rooms"`
		Demand            int                `json:"demand"`
		Placed            int                `json:"placed"`
		Missing           int                `json:"missing"`
		Protected         int                `json:"protected"`
		OptionalRequested int                `json:"optionalRequested"`
		OptionalPlaced    int                `json:"optionalPlaced"`
		AbsenceDays       int                `json:"absenceDays"`
		ExternalBlocks    int                `json:"externalBlocks"`
		WorstPatient      float64            `json:"worstPatientPercent"`
		Waiting           int                `json:"waitingMinutes"`
		WallSeconds       float64            `json:"wallSeconds"`
		InputSHA256       string             `json:"inputSHA256"`
		Preview           previewSearchStats `json:"preview"`
	}{
		Case: fmt.Sprintf("user-%02d", index), Mode: func() string {
			if mode == "" {
				return "adaptive"
			}
			return mode
		}(), Title: s.Label, Steps: s.Steps,
		Patients: len(s.FullPlans), StayDays: user15Profiles[index-1].Stay,
		ProcedureKinds: s.Kinds, Rooms: s.Rooms,
		Demand: s.FullDemand, Placed: fullResult.ScheduledCount, Missing: result.UnscheduledCount,
		Protected: len(s.Protected), OptionalRequested: s.OptionalRequested, OptionalPlaced: len(optional),
		AbsenceDays: s.AbsenceDays, ExternalBlocks: s.ExternalBlocks,
		WorstPatient: 100 * fairness.WorstRatio, Waiting: fairness.TotalGapMinutes,
		WallSeconds: time.Since(started).Seconds(), InputSHA256: hash, Preview: stats,
	})
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("USER15_JSON %s\n", data)
}

// Certificates can be reopened independently of the preview process and
// verified against regenerated, unchanged user selections.
func TestUser15SavedCertificates(t *testing.T) {
	dir := os.Getenv("CLINIC_USER15_VERIFY_DIR")
	if dir == "" {
		t.Skip("opt-in saved synthetic user certificates")
	}
	for i := range user15Profiles {
		s, err := makeUser15Input(i + 1)
		if err != nil {
			t.Fatal(err)
		}
		name := fmt.Sprintf("user-%02d", i+1)
		result, err := cp30ReadCertificate(filepath.Join(dir, name+".certificate.json"),
			s.Reference, name, mandatoryDemand(s.Reference.plans, s.Reference.procedures))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		fmt.Printf("USER15_CERTIFICATE case=%s placed=%d inputVerified=true\n", name, result.ScheduledCount)
	}
}

// Export the complete synthetic UI-side selections for manual review and
// future independent comparisons. Create-only keeps existing evidence intact.
func TestUser15ExportInputs(t *testing.T) {
	dir := os.Getenv("CLINIC_USER15_EXPORT_DIR")
	if dir == "" {
		t.Skip("opt-in user scenario input export")
	}
	for i := 1; i <= len(user15Profiles); i++ {
		s, err := makeUser15Input(i)
		if err != nil {
			t.Fatal(err)
		}
		busy := []optimizerBusySlot{}
		for _, occupied := range s.Reference.occupied {
			busy = append(busy, optimizerBusySlot{
				StartAt:       occupied.start.Format("2006-01-02T15:04"),
				EndAt:         occupied.end.Format("2006-01-02T15:04"),
				PatientNumber: occupied.patient, Room: occupied.room,
				ProcedureID: occupied.procedureID, SourcePlanDate: occupied.sourcePlanDate,
			})
		}
		raw, err := json.MarshalIndent(struct {
			Scenario   int                     `json:"scenario"`
			Title      string                  `json:"title"`
			Actions    []string                `json:"userActions"`
			CourseDate string                  `json:"courseDate"`
			Patients   []patientPlan           `json:"patients"`
			Catalog    map[string]procedure    `json:"catalog"`
			Settings   settings                `json:"settings"`
			Absences   map[int]map[string]bool `json:"absences"`
			Booked     []optimizerBusySlot     `json:"bookedSlots"`
			Manual     []appointment           `json:"manuallyProtected"`
			Mandatory  int                     `json:"mandatoryRequested"`
			Optional   int                     `json:"optionalRequested"`
		}{
			Scenario: i, Title: s.Label, Actions: s.Steps,
			CourseDate: s.Reference.start.Format("2006-01-02"),
			Patients:   s.FullPlans, Catalog: s.Reference.procedures,
			Settings: s.Reference.cfg, Absences: s.Reference.absences,
			Booked: busy, Manual: s.Protected,
			Mandatory: s.FullDemand, Optional: s.OptionalRequested,
		}, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		name := fmt.Sprintf("user-%02d.input.json", i)
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if err != nil {
			t.Fatal(err)
		}
		_, writeErr := f.Write(append(raw, '\n'))
		closeErr := f.Close()
		if writeErr != nil || closeErr != nil {
			t.Fatalf("cannot save %s: write=%v close=%v", name, writeErr, closeErr)
		}
	}
}
