package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestOptionalCoursePersistenceIntegration(t *testing.T) {
	dsn := os.Getenv("CLINIC_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set CLINIC_TEST_DATABASE_URL to run PostgreSQL integration")
	}
	ctx := context.Background()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	const date = "2099-02-02"
	ids := make([]string, 6)
	for i := range ids {
		ids[i], err = randomID()
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		defer db.Close()
		for _, stmt := range []string{"DELETE FROM appointments WHERE source_plan_date=$1", "DELETE FROM schedule_reports WHERE schedule_date=$1", "DELETE FROM day_plans WHERE schedule_date=$1"} {
			if _, err := db.Exec(ctx, stmt, date); err != nil {
				t.Errorf("cleanup: %v", err)
			}
		}
		if _, err := db.Exec(ctx, "DELETE FROM appointments WHERE id=ANY($1)", ids[3:]); err != nil {
			t.Errorf("cleanup: %v", err)
		}
		if _, err := db.Exec(ctx, "DELETE FROM procedures WHERE id=ANY($1)", ids[:3]); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	})
	api := &server{db: db}
	call := func(method, path string, body any, handle func(http.ResponseWriter, *http.Request)) *httptest.ResponseRecorder {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, bytes.NewReader(encoded))
		if path == "/v1/procedures" {
			req = catalogMutationRequest(t, api, method, path, bytes.NewReader(encoded))
		}
		handle(r, req)
		if r.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", method, path, r.Code, r.Body.String())
		}
		return r
	}
	procedures := []procedure{}
	for i, id := range ids[:3] {
		procedures = append(procedures, procedure{ID: id, Name: "Test " + id, Position: i, DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7, DefaultSessionCount: 1, Room: id, IsOptional: i == 2})
	}
	call(http.MethodPut, "/v1/procedures", procedures, api.saveProcedures)
	// Force first mandatory room to be available at 09:00 only and second
	// mandatory room to become available at 11:00. Other patients occupy rooms.
	for _, block := range []struct{ id, room, start, end string }{{ids[3], ids[0], "09:30", "16:00"}, {ids[4], ids[1], "09:00", "11:00"}} {
		if _, err := db.Exec(ctx, `INSERT INTO appointments(id,title,start_at,end_at,color,patient_number,room) VALUES($1,'Test block',$2::timestamp,$3::timestamp,'blue',999,$4)`, block.id, date+"T"+block.start, date+"T"+block.end, block.room); err != nil {
			t.Fatal(err)
		}
	}
	plan := dayPlan{Date: date, Plans: []patientPlan{{PatientNumber: 1, Severity: "medium", StayDays: 1, ProcedureIDs: ids[:2], ProcedureCounts: map[string]int{ids[0]: 1, ids[1]: 1}}}}
	call(http.MethodPut, "/v1/day-plans", plan, api.saveDayPlan)
	preview := func() scheduleResponse {
		r := call(http.MethodPost, "/v1/schedules/generate", scheduleRequest{Date: date, Preview: true}, api.generate)
		var out scheduleResponse
		if err := json.Unmarshal(r.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	baseline := preview()
	if baseline.ScheduledCount != 2 || baseline.UnscheduledCount != 0 || baseline.SearchStatus != "complete" {
		t.Fatalf("baseline %+v", baseline)
	}
	loaded, err := loadDayPlan(ctx, db, date)
	if err != nil {
		t.Fatal(err)
	}
	loaded.Plans[0].ProcedureIDs = append(loaded.Plans[0].ProcedureIDs, ids[2])
	loaded.Plans[0].ProcedureCounts[ids[2]] = 1
	call(http.MethodPut, "/v1/day-plans", loaded, api.saveDayPlan)
	loaded, err = loadDayPlan(ctx, db, date)
	if err != nil {
		t.Fatal(err)
	}
	var optional bool
	if err := db.QueryRow(ctx, "SELECT is_optional FROM procedures WHERE id=$1", ids[2]).Scan(&optional); err != nil || !optional {
		t.Fatalf("catalog flag lost: %v %v", optional, err)
	}
	withOptional := preview()
	if withOptional.ScheduledCount != 2 || withOptional.UnscheduledCount != 0 || withOptional.OptionalScheduledCount != 1 || withOptional.OptionalSkippedCount != 0 {
		t.Fatalf("optional preview %+v", withOptional)
	}
	if len(withOptional.UnscheduledDetails) != 0 {
		t.Fatalf("complete mandatory course must not report optional remainder: %+v", withOptional.UnscheduledDetails)
	}
	for _, a := range baseline.Appointments {
		for _, b := range withOptional.Appointments {
			if a.ProcedureID == b.ProcedureID && (a.StartAt != b.StartAt || a.EndAt != b.EndAt || a.Room != b.Room) {
				t.Fatal("mandatory appointment changed")
			}
		}
	}
	var count int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM appointments WHERE source_plan_date=$1", date).Scan(&count); err != nil || count != 0 {
		t.Fatalf("preview persisted rows: %d %v", count, err)
	}
	call(http.MethodPost, "/v1/schedules/generate", scheduleRequest{Date: date}, api.generate)
	if err := db.QueryRow(ctx, "SELECT count(*) FROM appointments WHERE source_plan_date=$1 AND is_optional", date).Scan(&count); err != nil || count != 1 {
		t.Fatalf("optional flag lost: %d %v", count, err)
	}
	// Re-generation must remove the old automatic extras, not count them as
	// obligatory or let them block the new mandatory calculation.
	call(http.MethodPost, "/v1/schedules/generate", scheduleRequest{Date: date}, api.generate)
	if err := db.QueryRow(ctx, "SELECT count(*) FROM appointments WHERE source_plan_date=$1 AND status='scheduled'", date).Scan(&count); err != nil || count != 3 {
		t.Fatalf("regeneration rows: %d %v", count, err)
	}
	// When no free window exists, skipping the optional session must not
	// make the mandatory result incomplete or block saving it.
	if _, err := db.Exec(ctx, `INSERT INTO appointments(id,title,start_at,end_at,color,patient_number,room) VALUES($1,'Test block',$2::timestamp,$3::timestamp,'blue',999,$4)`, ids[5], date+"T09:00", date+"T16:00", ids[2]); err != nil {
		t.Fatal(err)
	}
	skipped := preview()
	if skipped.ScheduledCount != 2 || skipped.UnscheduledCount != 0 || skipped.OptionalSkippedCount != 1 || skipped.OptionalScheduledCount != 0 {
		t.Fatalf("optional skip must not fail course: %+v", skipped)
	}
	if len(skipped.UnscheduledDetails) != 0 {
		t.Fatalf("skipped optional sessions must not enter mandatory details: %+v", skipped.UnscheduledDetails)
	}
	call(http.MethodPost, "/v1/schedules/generate", scheduleRequest{Date: date}, api.generate)
	if err := db.QueryRow(ctx, "SELECT count(*) FROM appointments WHERE source_plan_date=$1 AND status='scheduled'", date).Scan(&count); err != nil || count != 2 {
		t.Fatalf("optional skip persisted wrong number: %d %v", count, err)
	}
	// No additional session may be inserted during an incomplete mandatory pass.
	if _, err := db.Exec(ctx, `UPDATE appointments SET start_at=$1::timestamp WHERE id=$2`, date+"T09:00", ids[3]); err != nil {
		t.Fatal(err)
	}
	incomplete := preview()
	if incomplete.UnscheduledCount == 0 || incomplete.OptionalScheduledCount != 0 || incomplete.SearchStatus != "search_exhausted" || incomplete.InfeasibilityProof != "" {
		t.Fatalf("incomplete course unexpectedly adds optional sessions: %+v", incomplete)
	}
	missing := 0
	for _, detail := range incomplete.UnscheduledDetails {
		if detail.ProcedureID == ids[2] {
			t.Fatalf("optional procedure included in mandatory remainder: %+v", detail)
		}
		missing += detail.Missing
	}
	if missing != incomplete.UnscheduledCount {
		t.Fatalf("mandatory remainder %d does not match count %d", missing, incomplete.UnscheduledCount)
	}
	var before, after string
	const snapshot = `SELECT COALESCE(string_agg(id || ':' || start_at::text || ':' || end_at::text, ',' ORDER BY id), '') FROM appointments WHERE source_plan_date=$1`
	if err := db.QueryRow(ctx, snapshot, date).Scan(&before); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(scheduleRequest{Date: date})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRecorder()
	api.generate(r, httptest.NewRequest(http.MethodPost, "/v1/schedules/generate", bytes.NewReader(encoded)))
	var refused scheduleResponse
	if r.Code != http.StatusUnprocessableEntity || json.Unmarshal(r.Body.Bytes(), &refused) != nil {
		t.Fatalf("incomplete save must be rejected: %d %s", r.Code, r.Body.String())
	}
	if refused.UnscheduledCount != incomplete.UnscheduledCount || refused.OptionalRequestedCount != 1 || refused.OptionalScheduledCount != 0 || refused.OptionalSkippedCount != 1 {
		t.Fatalf("incomplete save report lost counts: %+v", refused)
	}
	missing = 0
	for _, detail := range refused.UnscheduledDetails {
		if detail.ProcedureID == ids[2] {
			t.Fatalf("optional procedure included in rejected save: %+v", detail)
		}
		missing += detail.Missing
	}
	if missing != refused.UnscheduledCount {
		t.Fatalf("rejected save details mismatch: %d != %d", missing, refused.UnscheduledCount)
	}
	if err := db.QueryRow(ctx, snapshot, date).Scan(&after); err != nil || before != after || before == "" {
		t.Fatalf("incomplete save changed the existing calendar: %v", err)
	}
	// An explicit draft must preserve the exact preview coordinates, while
	// still revalidating them and leaving the previously saved calendar intact.
	if len(incomplete.DraftBasis) != 64 || len(incomplete.Appointments) == 0 {
		t.Fatalf("expected a usable incomplete preview: %+v", incomplete)
	}
	seed := draftSeed{Basis: incomplete.DraftBasis, Placements: []draftPlacement{}}
	for _, a := range incomplete.Appointments {
		seed.Placements = append(seed.Placements, draftPlacement{PatientNumber: *a.PatientNumber, ProcedureID: a.ProcedureID, StartAt: a.StartAt})
	}
	createDraft := func(seed draftSeed) *httptest.ResponseRecorder {
		body, err := json.Marshal(scheduleRequest{Date: date, Draft: &seed})
		if err != nil {
			t.Fatal(err)
		}
		recorder := httptest.NewRecorder()
		api.generate(recorder, httptest.NewRequest(http.MethodPost, "/v1/schedules/generate", bytes.NewReader(body)))
		return recorder
	}
	invalid := draftSeed{Basis: seed.Basis, Placements: append([]draftPlacement(nil), seed.Placements...)}
	invalid.Placements[0].StartAt = date + "T03:00"
	if r := createDraft(invalid); r.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid draft placement accepted: %d %s", r.Code, r.Body.String())
	}
	invalid.Placements[0] = draftPlacement{PatientNumber: 1, ProcedureID: ids[2], StartAt: date + "T10:00"}
	if r := createDraft(invalid); r.Code != http.StatusUnprocessableEntity {
		t.Fatalf("optional seed accepted: %d %s", r.Code, r.Body.String())
	}
	// Even if an external change leaves the same mandatory count, the old
	// preview is no longer a valid concurrency precondition.
	if _, err := db.Exec(ctx, "UPDATE appointments SET description='changed' WHERE id=$1", ids[3]); err != nil {
		t.Fatal(err)
	}
	if r := createDraft(seed); r.Code != http.StatusConflict {
		t.Fatalf("stale draft accepted: %d %s", r.Code, r.Body.String())
	}
	fresh := preview()
	seed.Basis = fresh.DraftBasis
	seed.Placements = []draftPlacement{}
	for _, a := range fresh.Appointments {
		seed.Placements = append(seed.Placements, draftPlacement{PatientNumber: *a.PatientNumber, ProcedureID: a.ProcedureID, StartAt: a.StartAt})
	}
	r = createDraft(seed)
	var draft scheduleDraft
	if r.Code != http.StatusCreated || json.Unmarshal(r.Body.Bytes(), &draft) != nil || draft.ID == "" || draft.Revision != 1 {
		t.Fatalf("draft not created: %d %s", r.Code, r.Body.String())
	}
	if draft.Result.ScheduledCount != fresh.ScheduledCount || draft.Result.UnscheduledCount != fresh.UnscheduledCount || draft.Result.OptionalScheduledCount != 0 {
		t.Fatalf("draft totals differ from preview: %+v", draft.Result)
	}
	for i, a := range draft.Result.Appointments {
		if a.StartAt != fresh.Appointments[i].StartAt || a.EndAt != fresh.Appointments[i].EndAt || a.ProcedureID != fresh.Appointments[i].ProcedureID || a.Room != fresh.Appointments[i].Room || a.SourcePlanDate != date {
			t.Fatalf("draft placement differs from preview: %+v", a)
		}
	}
	if r := createDraft(seed); r.Code != http.StatusConflict {
		t.Fatalf("existing draft overwritten: %d %s", r.Code, r.Body.String())
	}
	r = call(http.MethodGet, "/v1/schedule-drafts?date="+date, nil, api.getScheduleDraft)
	var restored scheduleDraft
	if json.Unmarshal(r.Body.Bytes(), &restored) != nil || restored.ID != draft.ID || restored.Revision != draft.Revision || len(restored.Result.Appointments) != len(draft.Result.Appointments) {
		t.Fatalf("draft not restored: %s", r.Body.String())
	}
	if err := db.QueryRow(ctx, snapshot, date).Scan(&after); err != nil || before != after {
		t.Fatalf("draft creation modified the existing calendar: %v", err)
	}
	if restored.Stale {
		t.Fatal("fresh draft is stale")
	}
	invoke := func(method, path string, body any, handler func(http.ResponseWriter, *http.Request)) *httptest.ResponseRecorder {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		recorder := httptest.NewRecorder()
		handler(recorder, httptest.NewRequest(method, path, bytes.NewReader(raw)))
		return recorder
	}
	edit := func(action draftEdit, status int) scheduleDraft {
		r := invoke(http.MethodPost, "/v1/schedule-drafts/edit", action, api.editScheduleDraft)
		if r.Code != status {
			t.Fatalf("draft edit %s: %d %s", action.Action, r.Code, r.Body.String())
		}
		var result scheduleDraft
		if status == 200 && json.Unmarshal(r.Body.Bytes(), &result) != nil {
			t.Fatal("invalid draft edit response")
		}
		return result
	}
	ref := draftReference{Date: date, ID: draft.ID, Revision: draft.Revision}
	appointmentID := draft.Result.Appointments[0].ID
	edit(draftEdit{draftReference: ref, Action: "move", AppointmentID: appointmentID, StartAt: date + "T03:00"}, 422)
	edit(draftEdit{draftReference: ref, Action: "place", PatientNumber: 1, ProcedureID: ids[2], StartAt: date + "T10:00"}, 422)
	edit(draftEdit{draftReference: ref, Action: "place", PatientNumber: 1, ProcedureID: ids[0], StartAt: date + "T09:00"}, 422)
	if r := invoke(http.MethodPost, "/v1/schedules/generate", scheduleRequest{Date: date}, api.generate); r.Code != 409 {
		t.Fatalf("ordinary generation overwrote draft: %d %s", r.Code, r.Body.String())
	}
	moved := edit(draftEdit{draftReference: ref, Action: "move", AppointmentID: appointmentID, StartAt: date + "T11:10"}, 200)
	if moved.Revision != ref.Revision+1 || moved.Result.Appointments[0].ID != appointmentID || moved.Result.Appointments[0].StartAt != date+"T11:10" || !moved.Result.Appointments[0].ManuallyModified {
		t.Fatalf("move was not saved correctly: %+v", moved)
	}
	edit(draftEdit{draftReference: ref, Action: "remove", AppointmentID: appointmentID}, 409)
	ref.Revision = moved.Revision
	removed := edit(draftEdit{draftReference: ref, Action: "remove", AppointmentID: appointmentID}, 200)
	if removed.Result.ScheduledCount != 0 || removed.Result.UnscheduledCount != 2 {
		t.Fatalf("removed session not returned to remainder: %+v", removed)
	}
	ref.Revision = removed.Revision
	placed := edit(draftEdit{draftReference: ref, Action: "place", PatientNumber: 1, ProcedureID: ids[1], StartAt: date + "T11:10"}, 200)
	ref.Revision = placed.Revision
	if placed.Result.ScheduledCount != 1 || placed.Result.UnscheduledCount != 1 || !placed.Result.Appointments[0].ManuallyModified {
		t.Fatalf("placement totals invalid: %+v", placed)
	}
	if err := db.QueryRow(ctx, snapshot, date).Scan(&after); err != nil || before != after {
		t.Fatalf("draft edits modified the calendar: %v", err)
	}
	if r := invoke(http.MethodPost, "/v1/schedule-drafts/publish", draftPublish{draftReference: ref}, api.publishScheduleDraft); r.Code != 409 {
		t.Fatalf("unconfirmed incomplete publication accepted: %d %s", r.Code, r.Body.String())
	}
	if r := invoke(http.MethodPost, "/v1/schedule-drafts/publish", draftPublish{draftReference: ref, ConfirmIncomplete: true}, api.publishScheduleDraft); r.Code != 200 {
		t.Fatalf("confirmed incomplete publication refused: %d %s", r.Code, r.Body.String())
	}
	var manualID, manualStart string
	if err := db.QueryRow(ctx, "SELECT id,to_char(start_at,'YYYY-MM-DD\"T\"HH24:MI') FROM appointments WHERE source_plan_date=$1 AND manually_modified", date).Scan(&manualID, &manualStart); err != nil || manualID != placed.Result.Appointments[0].ID || manualStart != date+"T11:10" {
		t.Fatalf("published manual appointment mismatch: %s %s %v", manualID, manualStart, err)
	}
	if err := db.QueryRow(ctx, "SELECT count(*) FROM appointments WHERE source_plan_date=$1", date).Scan(&count); err != nil || count != 1 {
		t.Fatalf("incomplete calendar count: %d %v", count, err)
	}
	if err := db.QueryRow(ctx, "SELECT count(*) FROM schedule_drafts WHERE schedule_date=$1", date).Scan(&count); err != nil || count != 0 {
		t.Fatalf("published draft was not cleared: %d %v", count, err)
	}
	// Restore available time. Create another draft containing only the protected
	// session, add the missing mandatory one and calculate extras without moving it.
	if _, err := db.Exec(ctx, "UPDATE appointments SET start_at=$1::timestamp WHERE id=$2", date+"T09:30", ids[3]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, "DELETE FROM appointments WHERE id=$1", ids[5]); err != nil {
		t.Fatal(err)
	}
	fullPreview := preview()
	if fullPreview.UnscheduledCount != 0 || fullPreview.OptionalScheduledCount != 1 {
		t.Fatalf("expected available full graph: %+v", fullPreview)
	}
	r = createDraft(draftSeed{Basis: fullPreview.DraftBasis, Placements: []draftPlacement{}})
	if r.Code != 201 || json.Unmarshal(r.Body.Bytes(), &draft) != nil || draft.Result.ScheduledCount != 1 || draft.Result.UnscheduledCount != 1 {
		t.Fatalf("second draft not created: %d %s", r.Code, r.Body.String())
	}
	ref = draftReference{Date: date, ID: draft.ID, Revision: draft.Revision}
	edit(draftEdit{draftReference: ref, Action: "move", AppointmentID: manualID, StartAt: date + "T11:20"}, 422)
	completed := edit(draftEdit{draftReference: ref, Action: "place", PatientNumber: 1, ProcedureID: ids[0], StartAt: date + "T09:00"}, 200)
	if completed.Result.UnscheduledCount != 0 || completed.Result.ScheduledCount != 2 || completed.Result.OptionalScheduledCount != 1 || completed.Result.Appointments[0].StartAt != date+"T09:00" {
		t.Fatalf("completion did not preserve mandatory slots and calculate extras: %+v", completed)
	}
	ref.Revision = completed.Revision
	if _, err := db.Exec(ctx, "UPDATE appointments SET description='external edit' WHERE id=$1", ids[3]); err != nil {
		t.Fatal(err)
	}
	r = call(http.MethodGet, "/v1/schedule-drafts?date="+date, nil, api.getScheduleDraft)
	if json.Unmarshal(r.Body.Bytes(), &restored) != nil || !restored.Stale {
		t.Fatal("external change did not invalidate draft")
	}
	if r := invoke(http.MethodPost, "/v1/schedule-drafts/publish", draftPublish{draftReference: ref}, api.publishScheduleDraft); r.Code != 409 {
		t.Fatalf("stale draft publication accepted: %d %s", r.Code, r.Body.String())
	}
	if r := invoke(http.MethodDelete, "/v1/schedule-drafts", ref, api.discardScheduleDraft); r.Code != 204 {
		t.Fatalf("discard failed: %d %s", r.Code, r.Body.String())
	}
	if err := db.QueryRow(ctx, "SELECT count(*) FROM appointments WHERE source_plan_date=$1", date).Scan(&count); err != nil || count != 1 {
		t.Fatalf("discard changed published graph: %d %v", count, err)
	}
	// A complete draft can be published without incomplete confirmation, with
	// the earlier protected manual session preserved and no duplicate bookings.
	fullPreview = preview()
	seed = draftSeed{Basis: fullPreview.DraftBasis, Placements: []draftPlacement{}}
	for _, a := range fullPreview.Appointments {
		if !a.Optional {
			seed.Placements = append(seed.Placements, draftPlacement{PatientNumber: *a.PatientNumber, ProcedureID: a.ProcedureID, StartAt: a.StartAt})
		}
	}
	r = createDraft(seed)
	if r.Code != 201 || json.Unmarshal(r.Body.Bytes(), &draft) != nil || draft.Result.UnscheduledCount != 0 {
		t.Fatalf("full draft not created: %d %s", r.Code, r.Body.String())
	}
	r = call(http.MethodGet, "/v1/schedule-drafts", nil, api.getScheduleDraft)
	var summaries []struct {
		Date             string `json:"date"`
		ScheduledCount   int    `json:"scheduledCount"`
		UnscheduledCount int    `json:"unscheduledCount"`
	}
	if json.Unmarshal(r.Body.Bytes(), &summaries) != nil {
		t.Fatalf("invalid draft summaries: %s", r.Body.String())
	}
	foundSummary := false
	for _, item := range summaries {
		if item.Date == date && item.ScheduledCount == 2 && item.UnscheduledCount == 0 {
			foundSummary = true
		}
	}
	if !foundSummary {
		t.Fatal("draft missing from resume list")
	}
	ref = draftReference{Date: date, ID: draft.ID, Revision: draft.Revision}
	r = invoke(http.MethodPost, "/v1/schedule-drafts/publish", draftPublish{draftReference: ref}, api.publishScheduleDraft)
	var published scheduleResponse
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &published) != nil || published.ScheduledCount != 2 || published.UnscheduledCount != 0 || published.OptionalScheduledCount != 1 {
		t.Fatalf("complete draft publication failed: %d %s", r.Code, r.Body.String())
	}
	if err := db.QueryRow(ctx, "SELECT count(*) FROM appointments WHERE source_plan_date=$1 AND status='scheduled'", date).Scan(&count); err != nil || count != 3 {
		t.Fatalf("published full calendar has wrong count: %d %v", count, err)
	}
	if err := db.QueryRow(ctx, "SELECT count(*) FROM appointments WHERE id=$1 AND manually_modified AND start_at=$2::timestamp", manualID, manualStart).Scan(&count); err != nil || count != 1 {
		t.Fatalf("publication modified a protected appointment: %d %v", count, err)
	}
}
