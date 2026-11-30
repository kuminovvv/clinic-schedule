package main

import (
	"bytes"
	"context"
	"encoding/json"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAlternativePreparationCountsSharedCapacity(t *testing.T) {
	p := patientPlan{PatientNumber: 1, Severity: "high", ProcedureCounts: map[string]int{"flex": 3, "fixed": 2, "pool": 2, "bath": 3}, ProcedurePrerequisites: map[string]string{"fixed": "pool"}, ProcedurePrerequisiteAlternatives: map[string][]string{"flex": {"pool", "bath"}}}
	got, err := allocatePrerequisiteCounts(p)
	if err != nil || got["flex"]["bath"] != 3 || got["fixed"]["pool"] != 2 {
		t.Fatalf("allocation: %v %v", got, err)
	}
	p.ProcedureCounts["bath"] = 2
	if _, err := allocatePrerequisiteCounts(p); err == nil {
		t.Fatal("reused a preparation")
	}
}

func TestCatalogPreservesPatientPreparationRoles(t *testing.T) {
	db := isolatedScheduleDatabase(t)
	api := &server{db: db}
	date := "2099-01-05"
	catalog := []procedure{
		{ID: "target", Name: "Target", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7, DefaultSessionCount: 1},
		{ID: "pool", Name: "Pool", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7, DefaultSessionCount: 1, IsRelaxing: true},
		{ID: "bath", Name: "Bath", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7, DefaultSessionCount: 1, IsRelaxing: true},
	}
	if r := courseRulesCatalogSave(t, api, catalog); r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	p := patientPlan{PatientNumber: 1, Severity: "high", StayDays: 7, ProcedureIDs: []string{"target", "pool", "bath"}, ProcedureCounts: map[string]int{"target": 1, "pool": 1, "bath": 1}}
	p.ProcedurePrerequisites = map[string]string{"target": "pool"}
	plan := dayPlan{Date: date, Plans: []patientPlan{p}}
	save := func() {
		t.Helper()
		r := courseRulesRequest(t, api.saveDayPlan, http.MethodPut, "/v1/day-plans", "", plan)
		if r.Code != 200 {
			t.Fatalf("save: %d %s", r.Code, r.Body.String())
		}
		if err := json.Unmarshal(r.Body.Bytes(), &plan); err != nil {
			t.Fatal(err)
		}
	}
	assertBlocked := func(index int, relaxing bool) {
		t.Helper()
		changed := append([]procedure(nil), catalog...)
		changed[index].IsRelaxing = relaxing
		r := courseRulesCatalogSave(t, api, changed)
		if r.Code != 400 || !strings.Contains(r.Body.String(), "linked procedures must preserve") {
			t.Fatalf("role change: %d %s", r.Code, r.Body.String())
		}
		var actual bool
		if err := db.QueryRow(context.Background(), "SELECT is_relaxing FROM procedures WHERE id=$1", changed[index].ID).Scan(&actual); err != nil || actual != catalog[index].IsRelaxing {
			t.Fatalf("role changed: %v %v", actual, err)
		}
		loaded, err := loadDayPlan(context.Background(), db, date)
		if err != nil || !equalDayPlanContents(plan, loaded) {
			t.Fatalf("plan changed: %+v %v", loaded, err)
		}
	}
	save()
	assertBlocked(0, true)
	assertBlocked(1, false)
	plan.Plans[0].ProcedurePrerequisites = nil
	plan.Plans[0].ProcedurePrerequisiteAlternatives = map[string][]string{"target": {"pool", "bath"}}
	save()
	assertBlocked(0, true)
	assertBlocked(1, false)
	assertBlocked(2, false)
	// Verify the deployment compatibility query before/after alternatives.
	const safeSQL = "SELECT NOT EXISTS (SELECT 1 FROM day_plan_items i WHERE COALESCE(jsonb_array_length(to_jsonb(i)->'prerequisite_alternative_ids'),0)>0) AND NOT EXISTS (SELECT 1 FROM procedures p WHERE to_jsonb(p)->>'is_optional'='true') AND NOT EXISTS (SELECT 1 FROM appointments a WHERE to_jsonb(a)->>'is_optional'='true')"
	var safe bool
	if err := db.QueryRow(context.Background(), safeSQL).Scan(&safe); err != nil || safe {
		t.Fatalf("unsafe downgrade permitted: %v %v", safe, err)
	}
	plan.Plans[0].ProcedurePrerequisiteAlternatives = nil
	plan.Plans[0].ProcedurePrerequisiteOverrides = map[string]*string{"target": nil}
	save()
	assertBlocked(0, true)
	if err := db.QueryRow(context.Background(), safeSQL).Scan(&safe); err != nil || !safe {
		t.Fatalf("empty alternatives: %v %v", safe, err)
	}
	if _, err := db.Exec(context.Background(), "UPDATE procedures SET is_optional=true WHERE id='bath'"); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(context.Background(), safeSQL).Scan(&safe); err != nil || safe {
		t.Fatalf("optional catalog downgrade: %v %v", safe, err)
	}
	if _, err := db.Exec(context.Background(), "UPDATE procedures SET is_optional=false WHERE id='bath'"); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(context.Background(), "SELECT NOT EXISTS (SELECT 1 FROM (SELECT 'legacy' AS procedure_id) i WHERE COALESCE(jsonb_array_length(to_jsonb(i)->'prerequisite_alternative_ids'),0)>0)").Scan(&safe); err != nil || !safe {
		t.Fatalf("legacy schema: %v %v", safe, err)
	}
	plan.Plans[0].ProcedurePrerequisiteOverrides = nil
	save()
	catalog[0].IsRelaxing = true
	if r := courseRulesCatalogSave(t, api, catalog); r.Code != 200 {
		t.Fatalf("unlinked role: %d %s", r.Code, r.Body.String())
	}
}

func TestConcurrentCatalogAndAlternativePlan(t *testing.T) {
	db := isolatedScheduleDatabase(t)
	api := &server{db: db}
	catalog := []procedure{
		{ID: "target", Name: "Target", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7, DefaultSessionCount: 1},
		{ID: "pool", Name: "Pool", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7, DefaultSessionCount: 1, IsRelaxing: true},
		{ID: "bath", Name: "Bath", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7, DefaultSessionCount: 1, IsRelaxing: true},
	}
	if r := courseRulesCatalogSave(t, api, catalog); r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	plan := dayPlan{Date: "2099-01-05", Plans: []patientPlan{{PatientNumber: 1, Severity: "high", StayDays: 7, ProcedureIDs: []string{"target", "pool", "bath"}, ProcedureCounts: map[string]int{"target": 1, "pool": 1, "bath": 1}, ProcedurePrerequisiteAlternatives: map[string][]string{"target": {"pool", "bath"}}}}}
	catalog[1].IsRelaxing = false
	payload, _ := json.Marshal(catalog)
	catalogReq := catalogMutationRequest(t, api, http.MethodPut, "/v1/procedures", bytes.NewReader(payload))
	payload, _ = json.Marshal(plan)
	planReq := httptest.NewRequest(http.MethodPut, "/v1/day-plans", bytes.NewReader(payload))
	start := make(chan struct{})
	catalogResult, planResult := make(chan int, 1), make(chan int, 1)
	go func() {
		<-start
		r := httptest.NewRecorder()
		api.saveProcedures(r, catalogReq)
		catalogResult <- r.Code
	}()
	go func() { <-start; r := httptest.NewRecorder(); api.saveDayPlan(r, planReq); planResult <- r.Code }()
	close(start)
	c, p := <-catalogResult, <-planResult
	if !((c == 200 && p == 422) || (c == 400 && p == 200)) {
		t.Fatalf("inconsistent catalog/plan: %d %d", c, p)
	}
}

func TestAlternativePreparationRoundTripAndRegenerate(t *testing.T) {
	db := isolatedScheduleDatabase(t)
	api := &server{db: db}
	date := "2099-01-05"
	catalog := []procedure{
		{ID: "afk", Name: "AFK", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7, DefaultSessionCount: 3},
		{ID: "pool", Name: "Pool", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7, DefaultSessionCount: 2, IsRelaxing: true},
		{ID: "bath", Name: "Bath", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7, DefaultSessionCount: 1, IsRelaxing: true},
	}
	if r := courseRulesCatalogSave(t, api, catalog); r.Code != 200 {
		t.Fatalf("catalog: %d %s", r.Code, r.Body.String())
	}
	plan := dayPlan{Date: date, Plans: []patientPlan{{PatientNumber: 1, Severity: "high", StayDays: 7, ProcedureIDs: []string{"afk", "pool", "bath"}, ProcedureCounts: map[string]int{"afk": 3, "pool": 2, "bath": 1}, ProcedurePrerequisiteAlternatives: map[string][]string{"afk": {"pool", "bath"}}}}}
	if r := courseRulesRequest(t, api.saveDayPlan, http.MethodPut, "/v1/day-plans", "", plan); r.Code != 200 {
		t.Fatalf("save plan: %d %s", r.Code, r.Body.String())
	}
	loaded, err := loadDayPlan(context.Background(), db, date)
	if err != nil || len(loaded.Plans) != 1 || len(loaded.Plans[0].ProcedurePrerequisiteAlternatives["afk"]) != 2 {
		t.Fatalf("round trip: %+v %v", loaded, err)
	}
	generate := func() scheduleResponse {
		r := courseRulesRequest(t, api.generate, http.MethodPost, "/v1/schedules/generate", "", scheduleRequest{Date: date})
		if r.Code != 200 {
			t.Fatalf("generate: %d %s", r.Code, r.Body.String())
		}
		var result scheduleResponse
		if err := json.Unmarshal(r.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.ScheduledCount != 6 || result.UnscheduledCount != 0 {
			t.Fatalf("wrong counts: %+v", result)
		}
		return result
	}
	result := generate()
	var bath, target appointment
	for _, a := range result.Appointments {
		if a.ProcedureID == "bath" {
			bath = a
		}
	}
	for _, a := range result.Appointments {
		if a.ProcedureID == "afk" && a.StartAt[:10] == bath.StartAt[:10] {
			target = a
		}
	}
	if bath.ID == "" || target.ID == "" {
		t.Fatal("missing bath/AFK pair")
	}
	if r := courseRulesRequest(t, api.deleteAppointment, http.MethodDelete, "/v1/appointments/"+bath.ID, bath.ID, nil); r.Code != 409 {
		t.Fatalf("cancel required alternative: %d %s", r.Code, r.Body.String())
	}
	// Once both appointments are protected, the remaining course has only
	// pool capacity. It must still regenerate with the same prescription.
	if _, err := db.Exec(context.Background(), "UPDATE appointments SET manually_modified=true WHERE id IN ($1,$2)", bath.ID, target.ID); err != nil {
		t.Fatal(err)
	}
	generate()
	var kept int
	if err := db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE id IN ($1,$2) AND manually_modified AND status='scheduled'", bath.ID, target.ID).Scan(&kept); err != nil || kept != 2 {
		t.Fatalf("lost protected pair: %d %v", kept, err)
	}
	loaded.Plans[0].ProcedureCounts["afk"] = 4
	if r := courseRulesRequest(t, api.saveDayPlan, http.MethodPut, "/v1/day-plans", "", loaded); r.Code != 422 {
		t.Fatalf("insufficient preparation accepted: %d %s", r.Code, r.Body.String())
	}
}

func TestAlternativePreparationSchedule(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)
	week := defaultWorkWeek()
	for i := range week {
		week[i].Open = true
		week[i].Breaks = nil
	}
	config := settings{TimeStepMinutes: 10, WorkWeek: week}
	procedures := map[string]procedure{
		"afk":  {ID: "afk", Name: "AFK", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7, Room: "afk"},
		"pool": {ID: "pool", Name: "Pool", DurationMinutes: 30, MinIntervalDays: 2, DefaultWeeklyCount: 4, Room: "pool", IsRelaxing: true},
		"bath": {ID: "bath", Name: "Bath", DurationMinutes: 30, MinIntervalDays: 2, DefaultWeeklyCount: 4, Room: "bath", IsRelaxing: true},
	}
	plans := []patientPlan{{PatientNumber: 1, Severity: "high", StayDays: 15, ProcedureIDs: []string{"afk", "pool", "bath"}, ProcedureCounts: map[string]int{"afk": 15, "pool": 8, "bath": 7}, ProcedurePrerequisiteAlternatives: map[string][]string{"afk": {"pool", "bath"}}}}
	initial, err := createCourseScheduleFast(start, plans, procedures, config, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := finishMandatoryCourseSearch(context.Background(), start, plans, procedures, config, nil, nil, initial)
	if err != nil || result.ScheduledCount != 30 || result.SearchStatus != "complete" {
		t.Fatalf("got %d/30, %s: %v", result.ScheduledCount, result.SearchStatus, err)
	}
	counts := map[string]int{}
	for _, a := range result.Appointments {
		counts[a.ProcedureID]++
	}
	if counts["afk"] != 15 || counts["pool"] != 8 || counts["bath"] != 7 {
		t.Fatalf("prescriptions changed: %v", counts)
	}
	if err := validateGeneratedCourse(start, plans, procedures, config, nil, nil, result); err != nil {
		t.Fatal(err)
	}
}

func TestJointPairsChoosePreparationByActualRoomAvailability(t *testing.T) {
	start := time.Date(2099, 1, 5, 0, 0, 0, 0, time.Local)
	week := defaultWorkWeek()
	for i := range week {
		week[i].Open = true
	}
	config := settings{TimeStepMinutes: 10, WorkWeek: week}
	procedures := map[string]procedure{}
	for _, id := range []string{"afk", "massage", "bath", "pool"} {
		procedures[id] = procedure{ID: id, Name: id, Room: id, DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 5, IsRelaxing: id == "bath" || id == "pool"}
	}
	plans := []patientPlan{{PatientNumber: 1, Severity: "high", StayDays: 2,
		ProcedureIDs:                      []string{"afk", "massage", "bath", "pool"},
		ProcedureCounts:                   map[string]int{"afk": 1, "massage": 1, "bath": 1, "pool": 1},
		ProcedurePrerequisiteAlternatives: map[string][]string{"afk": {"bath", "pool"}, "massage": {"bath", "pool"}}}}
	// Day 1 admits only pool + AFK, day 2 only bath + massage.
	// The initial quota allocation chooses the opposite pair types.
	other := 99
	var occupied []timeSlot
	for day, rooms := range [][]string{{"bath", "massage"}, {"pool", "afk"}} {
		for _, room := range rooms {
			d := start.AddDate(0, 0, day)
			occupied = append(occupied, timeSlot{start: d, end: d.Add(24 * time.Hour), patient: &other, room: room})
		}
	}
	initial, err := globalCourseAttempt(context.Background(), start, plans, procedures, config, occupied, nil, rand.New(rand.NewSource(1)), 0)
	if err != nil || initial.UnscheduledCount == 0 {
		t.Fatalf("expected initial fixed allocation to fail: %d %v", initial.ScheduledCount, err)
	}
	joint, err := globalCourseAttempt(context.Background(), start, plans, procedures, config, occupied, nil, rand.New(rand.NewSource(1)), 1)
	if err != nil || joint.ScheduledCount != 4 || joint.UnscheduledCount != 0 {
		t.Fatalf("joint search: %d/4 %v", joint.ScheduledCount, err)
	}
	if err := validateGeneratedCourse(start, plans, procedures, config, occupied, nil, joint); err != nil {
		t.Fatal(err)
	}
	result, err := finishMandatoryCourseSearch(context.Background(), start, plans, procedures, config, occupied, nil, initial)
	if err != nil || result.SearchStatus != "complete" || result.ScheduledCount != 4 {
		t.Fatalf("fallback: %d/4 %s %v", result.ScheduledCount, result.SearchStatus, err)
	}
}

func TestAlternativePreparationSharedDecember538(t *testing.T) {
	_, procedures := decemberCourseFixture()
	bath := procedures["bath"]
	bath.MinIntervalDays = 1
	procedures["bath"] = bath
	ids := [][]string{
		{"pool", "bak", "paraffin", "montessori", "defectologist", "electro", "bath", "afk", "massage"},
		{"pool", "bath", "montessori", "paraffin", "bak", "defectologist"},
		{"afk", "pool", "magnet", "electro", "bak", "montessori", "bath", "massage", "paraffin", "defectologist"},
		{"afk", "pool", "bak", "montessori", "bath", "massage", "defectologist"},
		{"bak", "paraffin", "montessori", "pool", "magnet", "electro", "defectologist"},
		{"pool", "defectologist", "bak", "paraffin", "montessori", "bath"},
	}
	plans := []patientPlan{}
	for i, list := range ids {
		n := i + 1
		p := patientPlan{PatientNumber: n, Severity: "medium", StayDays: 31, ProcedureIDs: list, ProcedureCounts: map[string]int{}}
		for _, id := range list {
			p.ProcedureCounts[id] = procedures[id].DefaultSessionCount
		}
		if n%2 == 0 {
			p.Severity = "high"
			p.ProcedureCounts["pool"] = 15
			p.ProcedureCounts["bath"] = 15
		}
		if n == 4 {
			p.ProcedurePrerequisiteAlternatives = map[string][]string{"afk": {"pool", "bath"}, "massage": {"bath", "pool"}}
		}
		plans = append(plans, p)
	}
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)
	config := settings{TimeStepMinutes: 10, WorkWeek: defaultWorkWeek()}
	initial, err := createCourseScheduleFast(start, plans, procedures, config, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := finishMandatoryCourseSearch(context.Background(), start, plans, procedures, config, nil, nil, initial)
	t.Logf("initial %d, final %d/538", initial.ScheduledCount, result.ScheduledCount)
	got := map[int]map[string]int{}
	for _, a := range result.Appointments {
		n := *a.PatientNumber
		if got[n] == nil {
			got[n] = map[string]int{}
		}
		got[n][a.ProcedureID]++
	}
	for _, p := range plans {
		for _, id := range p.ProcedureIDs {
			if got[p.PatientNumber][id] != p.ProcedureCounts[id] {
				t.Logf("patient %d %s: %d/%d", p.PatientNumber, id, got[p.PatientNumber][id], p.ProcedureCounts[id])
			}
		}
	}
	// Three patients need all 15 compulsory Tue/Wed/Thu bath dates.
	// The shared room fits exactly three 90-minute sessions on those
	// days. Each of the other two bath patients has only eight dates left.
	if err != nil || result.SearchStatus != "infeasible" || !strings.Contains(result.InfeasibilityProof, "не более 8") || result.ScheduledCount+result.UnscheduledCount != 538 {
		t.Fatalf("expected room/date infeasibility proof: %d %s %q %v", result.ScheduledCount, result.SearchStatus, result.InfeasibilityProof, err)
	}
	if err := validateGeneratedCourse(start, plans, procedures, config, nil, nil, result); err != nil {
		t.Fatal(err)
	}
}

func TestSeriesDayCapacityCompulsoryDates(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)
	var days []int
	for i := 0; i < 31; i++ {
		weekday := start.AddDate(0, 0, i).Weekday()
		if weekday != time.Saturday && weekday != time.Sunday {
			days = append(days, i)
		}
	}
	if got := seriesDayCapacity(days, -1, 1, 3); got != 15 {
		t.Fatalf("capacity %d", got)
	}
	for _, day := range days {
		weekday := start.AddDate(0, 0, day).Weekday()
		forced := weekday == time.Tuesday || weekday == time.Wednesday || weekday == time.Thursday
		if got := seriesDayCapacity(days, day, 1, 3) < 15; got != forced {
			t.Fatalf("day %d compulsory: %v, want %v", day, got, forced)
		}
	}
}
