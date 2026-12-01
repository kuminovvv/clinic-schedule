package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func draftTestRequest(t *testing.T, handler func(http.ResponseWriter, *http.Request), method, path string, body any, status int) *httptest.ResponseRecorder {
	t.Helper()
	r := courseRulesRequest(t, handler, method, path, "", body)
	if r.Code != status {
		t.Fatalf("%s %s: got %d want %d: %s", method, path, r.Code, status, r.Body.String())
	}
	return r
}

func decodeTestDraft(t *testing.T, r *httptest.ResponseRecorder) scheduleDraft {
	t.Helper()
	var draft scheduleDraft
	if err := json.Unmarshal(r.Body.Bytes(), &draft); err != nil || draft.ID == "" {
		t.Fatalf("invalid draft %s: %v", r.Body.String(), err)
	}
	return draft
}

func TestDraftProtectedOptionalAndPublishedReports(t *testing.T) {
	db := isolatedScheduleDatabase(t)
	api := &server{db: db}
	ctx := context.Background()
	const date = "2099-01-05"
	procedures := []procedure{}
	for _, id := range []string{"a", "b", "c", "extra"} {
		procedures = append(procedures, procedure{ID: id, Name: id, DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7, DefaultSessionCount: 1, Room: id, IsOptional: id == "extra"})
	}
	if r := courseRulesCatalogSave(t, api, procedures); r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	plan := dayPlan{Date: date, Plans: []patientPlan{{PatientNumber: 1, Severity: "medium", StayDays: 1, ProcedureIDs: []string{"a", "b", "c", "extra"}, ProcedureCounts: map[string]int{"a": 1, "b": 1, "c": 1, "extra": 1}}}}
	draftTestRequest(t, api.saveDayPlan, "PUT", "/v1/day-plans", plan, 200)
	// Keep an immutable extra between two mandatory anchors. A third
	// mandatory procedure is impossible while its room is occupied.
	if _, err := db.Exec(ctx, `INSERT INTO appointments(id,title,start_at,end_at,color,status,generated_by_planner,manually_modified,patient_number,source_plan_date,source_procedure_id,room,is_optional)
		VALUES('a','a','2099-01-05 09:00','2099-01-05 09:30','blue','scheduled',true,true,1,$1,'a','a',false),
		('extra','extra','2099-01-05 10:00','2099-01-05 10:30','blue','scheduled',true,true,1,$1,'extra','extra',true),
		('b','b','2099-01-05 11:00','2099-01-05 11:30','blue','scheduled',true,false,1,$1,'b','b',false),
		('block','block','2099-01-05 09:00','2099-01-05 16:00','blue','scheduled',false,false,9,NULL,NULL,'c',false)`, date); err != nil {
		t.Fatal(err)
	}
	var preview scheduleResponse
	r := draftTestRequest(t, api.generate, "POST", "/v1/schedules/generate", scheduleRequest{Date: date, Preview: true}, 200)
	if err := json.Unmarshal(r.Body.Bytes(), &preview); err != nil || preview.UnscheduledCount != 1 || preview.OptionalScheduledCount != 0 || preview.DraftProtected == nil || preview.DraftProtected.Mandatory != 1 {
		t.Fatalf("preview: %+v %v", preview, err)
	}
	create := func(placements []draftPlacement) scheduleDraft {
		return decodeTestDraft(t, draftTestRequest(t, api.generate, "POST", "/v1/schedules/generate", scheduleRequest{Date: date, Draft: &draftSeed{Basis: preview.DraftBasis, Placements: placements}}, 201))
	}
	// A partial seed with no after-anchor is editable, but must not publish
	// because that would strand the protected optional booking.
	draft := create([]draftPlacement{{PatientNumber: 1, ProcedureID: "b", StartAt: date + "T09:30"}})
	ref := draftReference{Date: date, ID: draft.ID, Revision: draft.Revision}
	r = draftTestRequest(t, api.publishScheduleDraft, "POST", "/v1/schedule-drafts/publish", draftPublish{draftReference: ref, ConfirmIncomplete: true}, 409)
	if !strings.Contains(r.Body.String(), "protected optional session") {
		t.Fatal(r.Body.String())
	}
	// Manual movement creates a valid gap. No new extras are scheduled.
	draft = decodeTestDraft(t, draftTestRequest(t, api.editScheduleDraft, "POST", "/v1/schedule-drafts/edit", draftEdit{draftReference: ref, Action: "move", AppointmentID: draft.Result.Appointments[0].ID, StartAt: date + "T11:00"}, 200))
	if draft.Result.OptionalScheduledCount != 0 || len(draft.ProtectedIDs) != 2 {
		t.Fatalf("draft protected totals: %+v", draft)
	}
	ref.Revision = draft.Revision
	r = draftTestRequest(t, api.publishScheduleDraft, "POST", "/v1/schedule-drafts/publish", draftPublish{draftReference: ref, ConfirmIncomplete: true}, 200)
	var published scheduleResponse
	if err := json.Unmarshal(r.Body.Bytes(), &published); err != nil || published.ScheduledCount != 2 || published.UnscheduledCount != 1 || published.OptionalScheduledCount != 1 {
		t.Fatalf("publish: %s %v", r.Body.String(), err)
	}
	var count int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM appointments WHERE id='extra' AND room='extra' AND start_at::time='10:00' AND manually_modified AND is_optional").Scan(&count); err != nil || count != 1 {
		t.Fatalf("protected extra lost %d %v", count, err)
	}
	r = draftTestRequest(t, api.listIncompleteScheduleReports, "GET", "/v1/schedule-reports/incomplete", nil, 200)
	if !strings.Contains(r.Body.String(), date) || !strings.Contains(r.Body.String(), `"unscheduledCount":1`) {
		t.Fatalf("missing published marker %s", r.Body.String())
	}
	// After external capacity is restored, ordinary full generation is
	// permitted and must remove the incomplete marker.
	if _, err := db.Exec(ctx, "DELETE FROM appointments WHERE id='block'"); err != nil {
		t.Fatal(err)
	}
	draftTestRequest(t, api.generate, "POST", "/v1/schedules/generate", scheduleRequest{Date: date}, 200)
	r = draftTestRequest(t, api.listIncompleteScheduleReports, "GET", "/v1/schedule-reports/incomplete", nil, 200)
	if strings.TrimSpace(r.Body.String()) != "[]" {
		t.Fatalf("stale published marker %s", r.Body.String())
	}
}

func TestDraftConcurrentMutationsAndSettings(t *testing.T) {
	db := isolatedScheduleDatabase(t)
	api := &server{db: db}
	ctx := context.Background()
	const date = "2099-01-05"
	catalog := []procedure{{ID: "p", Name: "Procedure", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7, DefaultSessionCount: 1, Room: "p"}}
	if r := courseRulesCatalogSave(t, api, catalog); r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	plan := dayPlan{Date: date, Plans: []patientPlan{{PatientNumber: 1, Severity: "medium", StayDays: 5, ProcedureIDs: []string{"p"}, ProcedureCounts: map[string]int{"p": 2}}}}
	draftTestRequest(t, api.saveDayPlan, "PUT", "/v1/day-plans", plan, 200)
	var preview scheduleResponse
	r := draftTestRequest(t, api.generate, "POST", "/v1/schedules/generate", scheduleRequest{Date: date, Preview: true}, 200)
	if err := json.Unmarshal(r.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	seed := scheduleRequest{Date: date, Draft: &draftSeed{Basis: preview.DraftBasis, Placements: []draftPlacement{}}}
	// Both creates target the same course. Exactly one persists.
	race := func(a, b func() int) [2]int {
		var wg sync.WaitGroup
		var results [2]int
		start := make(chan struct{})
		for i, call := range []func() int{a, b} {
			wg.Add(1)
			go func(index int, fn func() int) { defer wg.Done(); <-start; results[index] = fn() }(i, call)
		}
		close(start)
		wg.Wait()
		return results
	}
	assertRace := func(got [2]int, success int) {
		t.Helper()
		if got != [2]int{success, 409} && got != [2]int{409, success} {
			t.Fatalf("concurrent mutation results: %v", got)
		}
	}
	create := func() int {
		return courseRulesRequest(t, api.generate, "POST", "/v1/schedules/generate", "", seed).Code
	}
	assertRace(race(create, create), 201)
	load := func() scheduleDraft {
		return decodeTestDraft(t, draftTestRequest(t, api.getScheduleDraft, "GET", "/v1/schedule-drafts?date="+date, nil, 200))
	}
	draft := load()
	ref := draftReference{Date: date, ID: draft.ID, Revision: draft.Revision}
	edit := func(start string) func() int {
		return func() int {
			return courseRulesRequest(t, api.editScheduleDraft, "POST", "/v1/schedule-drafts/edit", "", draftEdit{draftReference: ref, Action: "place", PatientNumber: 1, ProcedureID: "p", StartAt: start}).Code
		}
	}
	assertRace(race(edit(date+"T09:00"), edit("2099-01-06T09:00")), 200)
	draft = load()
	if draft.Revision != 2 || draft.Result.ScheduledCount != 1 || draft.Result.UnscheduledCount != 1 {
		t.Fatalf("lost update or double place: %+v", draft)
	}
	config, err := loadSettings(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	config.TimeStepMinutes = 15
	draftTestRequest(t, api.saveSettings, "PUT", "/v1/calendar-settings", config, 200)
	draft = load()
	if !draft.Stale {
		t.Fatal("settings change did not invalidate draft")
	}
	ref.Revision = draft.Revision
	draftTestRequest(t, api.publishScheduleDraft, "POST", "/v1/schedule-drafts/publish", draftPublish{draftReference: ref, ConfirmIncomplete: true}, 409)
	draftTestRequest(t, api.discardScheduleDraft, "DELETE", "/v1/schedule-drafts", ref, 204)
	var count int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM appointments").Scan(&count); err != nil || count != 0 {
		t.Fatalf("draft operations changed calendar: %d %v", count, err)
	}
}
