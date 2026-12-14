package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

type scheduleSupplementFixture struct {
	api  *server
	plan dayPlan
}

func newScheduleSupplementFixture(t *testing.T, sessions int) *scheduleSupplementFixture {
	t.Helper()
	db := isolatedScheduleDatabase(t)
	api := &server{db: db}
	ctx := context.Background()
	const date = "2099-08-03"
	if _, err := db.Exec(ctx, `INSERT INTO procedures(id,name,duration_minutes,preparation_minutes,is_relaxing,min_interval_days,default_weekly_count,default_session_count,room,is_optional)
		VALUES('supplement-treatment','Treatment',30,0,false,1,7,2,'room-a',false)`); err != nil {
		t.Fatal(err)
	}
	created := identityAPIRequest(t, api, http.MethodPost, "/v1/day-plans", createDayPlanRequest{Date: date, Name: "Supplement test"}, api.createDayPlan, "")
	if created.Code != http.StatusCreated {
		t.Fatalf("create plan: HTTP %d %s", created.Code, created.Body.String())
	}
	var plan dayPlan
	if err := json.Unmarshal(created.Body.Bytes(), &plan); err != nil {
		t.Fatal(err)
	}
	plan.Plans = []patientPlan{{
		PatientNumber: 71, Severity: "medium", StayDays: 5,
		ArrivalDate: date, DepartureDate: "2099-08-07",
		ProcedureIDs:    []string{"supplement-treatment"},
		ProcedureCounts: map[string]int{"supplement-treatment": sessions},
	}}
	saved := identityAPIRequest(t, api, http.MethodPut, "/v1/day-plans/"+plan.PlanID, plan, api.saveDayPlan, plan.PlanID)
	if saved.Code != http.StatusOK {
		t.Fatalf("save plan: HTTP %d %s", saved.Code, saved.Body.String())
	}
	if err := json.Unmarshal(saved.Body.Bytes(), &plan); err != nil {
		t.Fatal(err)
	}
	return &scheduleSupplementFixture{api: api, plan: plan}
}

func (f *scheduleSupplementFixture) generateInitial(t *testing.T) []appointment {
	t.Helper()
	preview := f.preview(t, "generate")
	response := f.apply(t, "generate", preview)
	if response.Code != http.StatusOK {
		t.Fatalf("initial generate: HTTP %d %s", response.Code, response.Body)
	}
	rows, err := f.api.db.Query(context.Background(), `SELECT id,title,to_char(start_at,'YYYY-MM-DD"T"HH24:MI'),to_char(end_at,'YYYY-MM-DD"T"HH24:MI'),description,color,status,generated_by_planner,manually_modified,patient_number,COALESCE(source_procedure_id,''),COALESCE(to_char(source_plan_date,'YYYY-MM-DD'),''),COALESCE(source_plan_id::text,''),COALESCE(source_course_id::text,''),room,is_optional
		FROM appointments WHERE source_plan_id=$1 ORDER BY start_at,id`, f.plan.PlanID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	items := []appointment{}
	for rows.Next() {
		var item appointment
		if err := rows.Scan(&item.ID, &item.Title, &item.StartAt, &item.EndAt, &item.Description, &item.Color,
			&item.Status, &item.GeneratedByPlanner, &item.ManuallyModified, &item.PatientNumber,
			&item.ProcedureID, &item.SourcePlanDate, &item.SourcePlanID, &item.SourceCourseID, &item.Room, &item.Optional); err != nil {
			t.Fatal(err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return items
}

func TestSchedulePreviewJSONIncludesZeroDiffCounts(t *testing.T) {
	f := newScheduleSupplementFixture(t, 1)
	check := func(operation string, added, preserved, removed int) {
		t.Helper()
		response := scheduleAPIRawRequest(t, http.MethodPost, "/v1/schedules/"+operation, scheduleRequest{PlanID: f.plan.PlanID, Preview: true}, f.api.routes().ServeHTTP)
		if response.Code != http.StatusOK {
			t.Fatalf("%s: HTTP %d %s", operation, response.Code, response.Body.String())
		}
		var wire map[string]json.RawMessage
		if err := json.Unmarshal(response.Body.Bytes(), &wire); err != nil {
			t.Fatal(err)
		}
		for key, want := range map[string]int{"addedCount": added, "preservedCount": preserved, "removedCount": removed} {
			var got int
			if raw, present := wire[key]; !present || json.Unmarshal(raw, &got) != nil || string(raw) == "null" || got != want {
				t.Fatalf("%s: required JSON field %s=%d, got %s", operation, key, want, raw)
			}
		}
	}
	check("generate", 1, 0, 0)
	check("supplement", 1, 0, 0)
	f.generateInitial(t)
	check("supplement", 0, 1, 0)
}

func TestScheduleApplyRequiresSnapshotTokenForBothOperations(t *testing.T) {
	f := newScheduleSupplementFixture(t, 1)
	original := f.generateInitial(t)
	for _, operation := range []string{"generate", "supplement"} {
		handler := f.api.generate
		if operation == "supplement" {
			handler = f.api.supplement
		}
		response := scheduleAPIRawRequest(t, http.MethodPost, "/v1/schedules/"+operation, scheduleRequest{PlanID: f.plan.PlanID}, handler)
		if response.Code != http.StatusPreconditionRequired {
			t.Fatalf("%s apply without snapshotToken must fail: HTTP %d %s", operation, response.Code, response.Body.String())
		}
	}
	var count int
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE source_plan_id=$1", f.plan.PlanID).Scan(&count); err != nil || count != len(original) {
		t.Fatalf("missing-token request changed calendar: count=%d err=%v", count, err)
	}
}

func TestReplaceWaitsForCalendarWriterBeforeTakingSnapshot(t *testing.T) {
	f := newScheduleSupplementFixture(t, 1)
	original := f.generateInitial(t)
	preview := f.preview(t, "generate")
	ctx := context.Background()
	writer, err := f.api.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Rollback(ctx)
	if _, err := writer.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext('clinic-schedule-room-appointments'))"); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Exec(ctx, "UPDATE appointments SET title=title || ' concurrent',updated_at=now() WHERE id=$1", original[0].ID); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(scheduleRequest{PlanID: f.plan.PlanID, SnapshotToken: preview.SnapshotToken})
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		f.api.generate(response, httptest.NewRequest(http.MethodPost, "/v1/schedules/generate", bytes.NewReader(body)))
		close(done)
	}()
	select {
	case <-done:
		t.Fatal("apply did not wait for active calendar writer")
	case <-time.After(100 * time.Millisecond):
	}
	if err := writer.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("apply remained blocked after writer commit")
	}
	if response.Code != http.StatusConflict {
		t.Fatalf("expected stale snapshot conflict, got HTTP %d %s", response.Code, response.Body.String())
	}
}

func TestReplaceRejectsStaleCalendarSnapshot(t *testing.T) {
	f := newScheduleSupplementFixture(t, 1)
	original := f.generateInitial(t)
	preview := f.preview(t, "generate")
	if _, err := f.api.db.Exec(context.Background(), "UPDATE appointments SET title=title || ' changed',updated_at=now() WHERE id=$1", original[0].ID); err != nil {
		t.Fatal(err)
	}
	result := f.apply(t, "generate", preview)
	if result.Code != http.StatusConflict {
		t.Fatalf("stale replace preview must be rejected: HTTP %d %s", result.Code, result.Body)
	}
	var count int
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE source_plan_id=$1", f.plan.PlanID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("stale replace changed the calendar: count=%d err=%v", count, err)
	}
}

func TestAppointmentWriterTakesSnapshotAfterWaitingForScheduleLock(t *testing.T) {
	f := newScheduleSupplementFixture(t, 1)
	original := f.generateInitial(t)
	if len(original) != 1 {
		t.Fatalf("expected one initial appointment, got %d", len(original))
	}
	ctx := context.Background()
	conn, err := f.api.db.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock(hashtext($1))", scheduleWriteLockKey); err != nil {
		conn.Release()
		t.Fatal(err)
	}
	writer, err := conn.Begin(ctx)
	if err != nil {
		_, _ = conn.Exec(ctx, "SELECT pg_advisory_unlock(hashtext($1))", scheduleWriteLockKey)
		conn.Release()
		t.Fatal(err)
	}
	if _, err := writer.Exec(ctx, `UPDATE appointments SET start_at='2099-08-03 10:00',end_at='2099-08-03 10:30',updated_at=now() WHERE id=$1`, original[0].ID); err != nil {
		_ = writer.Rollback(ctx)
		_, _ = conn.Exec(ctx, "SELECT pg_advisory_unlock(hashtext($1))", scheduleWriteLockKey)
		conn.Release()
		t.Fatal(err)
	}
	if err := writer.Commit(ctx); err != nil {
		_, _ = conn.Exec(ctx, "SELECT pg_advisory_unlock(hashtext($1))", scheduleWriteLockKey)
		conn.Release()
		t.Fatal(err)
	}

	patient := 99
	item := appointment{ID: "concurrent-manual", Title: "Concurrent booking", StartAt: "2099-08-03T10:00", EndAt: "2099-08-03T10:30", Color: "teal", Status: "scheduled", PatientNumber: &patient, Room: "room-a"}
	body, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		req := httptest.NewRequest(http.MethodPut, "/v1/appointments/concurrent-manual", bytes.NewReader(body))
		req.SetPathValue("id", "concurrent-manual")
		f.api.saveAppointment(response, req)
		close(done)
	}()
	select {
	case <-done:
		_, _ = conn.Exec(ctx, "SELECT pg_advisory_unlock(hashtext($1))", scheduleWriteLockKey)
		conn.Release()
		t.Fatal("appointment writer did not wait for the active schedule lock")
	case <-time.After(100 * time.Millisecond):
	}
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_unlock(hashtext($1))", scheduleWriteLockKey); err != nil {
		_ = conn.Hijack().Close(context.Background())
		t.Fatal(err)
	}
	conn.Release()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("appointment writer remained blocked after schedule lock release")
	}
	if response.Code != http.StatusConflict {
		t.Fatalf("writer must see the updated room occupancy after waiting: HTTP %d %s", response.Code, response.Body.String())
	}
	var count int
	if err := f.api.db.QueryRow(ctx, "SELECT count(*) FROM appointments WHERE id='concurrent-manual'").Scan(&count); err != nil || count != 0 {
		t.Fatalf("conflicting concurrent appointment was persisted: count=%d err=%v", count, err)
	}
}

func (f *scheduleSupplementFixture) updateSessionCount(t *testing.T, count int) {
	t.Helper()
	loaded, err := loadDayPlanByID(context.Background(), f.api.db, f.plan.PlanID)
	if err != nil {
		t.Fatal(err)
	}
	loaded.Plans[0].ProcedureCounts["supplement-treatment"] = count
	response := identityAPIRequest(t, f.api, http.MethodPut, "/v1/day-plans/"+loaded.PlanID, loaded, f.api.saveDayPlan, loaded.PlanID)
	if response.Code != http.StatusOK {
		t.Fatalf("update plan session count: HTTP %d %s", response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &f.plan); err != nil {
		t.Fatal(err)
	}
}

func (f *scheduleSupplementFixture) preview(t *testing.T, operation string) scheduleResponse {
	t.Helper()
	request := scheduleRequest{PlanID: f.plan.PlanID, Preview: true}
	response := identityAPIRequest(t, f.api, http.MethodPost, "/v1/schedules/"+operation, request,
		func(w http.ResponseWriter, r *http.Request) {
			if operation == "supplement" {
				f.api.supplement(w, r)
			} else {
				f.api.generate(w, r)
			}
		}, "")
	if response.Code != http.StatusOK {
		t.Fatalf("%s preview: HTTP %d %s", operation, response.Code, response.Body.String())
	}
	var result scheduleResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func (f *scheduleSupplementFixture) apply(t *testing.T, operation string, preview scheduleResponse) *httptestResponse {
	t.Helper()
	request := scheduleRequest{PlanID: f.plan.PlanID, SnapshotToken: preview.SnapshotToken, PreserveAppointmentIDs: preview.PreserveAppointmentIDs}
	response := identityAPIRequest(t, f.api, http.MethodPost, "/v1/schedules/"+operation, request,
		func(w http.ResponseWriter, r *http.Request) {
			if operation == "supplement" {
				f.api.supplement(w, r)
			} else {
				f.api.generate(w, r)
			}
		}, "")
	return &httptestResponse{Code: response.Code, Body: response.Body.String()}
}

type httptestResponse struct {
	Code int
	Body string
}

func TestSupplementPreservesExistingAppointmentsAndIsIdempotent(t *testing.T) {
	f := newScheduleSupplementFixture(t, 1)
	original := f.generateInitial(t)
	if len(original) != 1 {
		t.Fatalf("expected one initial appointment, got %d", len(original))
	}
	var originalUpdatedAt time.Time
	if err := f.api.db.QueryRow(context.Background(), "SELECT updated_at FROM appointments WHERE id=$1", original[0].ID).Scan(&originalUpdatedAt); err != nil {
		t.Fatal(err)
	}
	f.updateSessionCount(t, 2)
	preview := f.preview(t, "supplement")
	if preview.Operation != "supplement" || preview.SnapshotToken == "" || preview.ScheduledCount != 2 || preview.UnscheduledCount != 0 ||
		preview.AddedCount != 1 || preview.PreservedCount != 1 || preview.RemovedCount != 0 || len(preview.Appointments) != 1 ||
		len(preview.PreservedAppointments) != 1 || preview.PreservedAppointments[0].ID != original[0].ID {
		t.Fatalf("unexpected supplement preview: %+v", preview)
	}
	var beforeCount int
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE source_plan_id=$1", f.plan.PlanID).Scan(&beforeCount); err != nil || beforeCount != 1 {
		t.Fatalf("preview changed the calendar: count=%d err=%v", beforeCount, err)
	}

	result := f.apply(t, "supplement", preview)
	if result.Code != http.StatusOK {
		t.Fatalf("apply supplement: HTTP %d %s", result.Code, result.Body)
	}
	var afterCount int
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE source_plan_id=$1", f.plan.PlanID).Scan(&afterCount); err != nil || afterCount != 2 {
		t.Fatalf("supplement did not add exactly one appointment: count=%d err=%v", afterCount, err)
	}
	var originalAfter appointment
	var originalAfterUpdatedAt time.Time
	if err := f.api.db.QueryRow(context.Background(), `SELECT id,title,to_char(start_at,'YYYY-MM-DD"T"HH24:MI'),to_char(end_at,'YYYY-MM-DD"T"HH24:MI'),description,color,status,generated_by_planner,manually_modified,patient_number,COALESCE(source_procedure_id,''),COALESCE(to_char(source_plan_date,'YYYY-MM-DD'),''),COALESCE(source_plan_id::text,''),COALESCE(source_course_id::text,''),room,is_optional,updated_at
			FROM appointments WHERE id=$1`, original[0].ID).Scan(&originalAfter.ID, &originalAfter.Title, &originalAfter.StartAt, &originalAfter.EndAt, &originalAfter.Description, &originalAfter.Color, &originalAfter.Status, &originalAfter.GeneratedByPlanner, &originalAfter.ManuallyModified, &originalAfter.PatientNumber, &originalAfter.ProcedureID, &originalAfter.SourcePlanDate, &originalAfter.SourcePlanID, &originalAfter.SourceCourseID, &originalAfter.Room, &originalAfter.Optional, &originalAfterUpdatedAt); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(originalAfter, original[0]) || !originalAfterUpdatedAt.Equal(originalUpdatedAt) {
		t.Fatalf("existing appointment was changed by supplement: before=%+v after=%+v", original[0], originalAfter)
	}
	secondPreview := f.preview(t, "supplement")
	if secondPreview.AddedCount != 0 || secondPreview.PreservedCount != 2 || secondPreview.RemovedCount != 0 || secondPreview.UnscheduledCount != 0 {
		t.Fatalf("repeating supplement must be idempotent: %+v", secondPreview)
	}
	secondApply := f.apply(t, "supplement", secondPreview)
	if secondApply.Code != http.StatusOK {
		t.Fatalf("reapplying an idempotent supplement preview: HTTP %d %s", secondApply.Code, secondApply.Body)
	}
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE source_plan_id=$1", f.plan.PlanID).Scan(&afterCount); err != nil || afterCount != 2 {
		t.Fatalf("repeated supplement created duplicate appointments: count=%d err=%v", afterCount, err)
	}
}

func TestSupplementRejectsStaleCalendarSnapshot(t *testing.T) {
	f := newScheduleSupplementFixture(t, 1)
	original := f.generateInitial(t)
	if len(original) != 1 {
		t.Fatalf("expected one initial appointment, got %d", len(original))
	}
	f.updateSessionCount(t, 2)
	preview := f.preview(t, "supplement")
	if _, err := f.api.db.Exec(context.Background(), "UPDATE appointments SET title=title || ' updated',updated_at=now() WHERE id=$1", original[0].ID); err != nil {
		t.Fatal(err)
	}
	result := f.apply(t, "supplement", preview)
	if result.Code != http.StatusConflict {
		t.Fatalf("stale preview must be rejected: HTTP %d %s", result.Code, result.Body)
	}
	var count int
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE source_plan_id=$1", f.plan.PlanID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("stale apply inserted appointments: count=%d err=%v", count, err)
	}
}

func TestReplacePreviewShowsRemovedAndPreservedAppointments(t *testing.T) {
	f := newScheduleSupplementFixture(t, 2)
	original := f.generateInitial(t)
	if len(original) != 2 {
		t.Fatalf("expected two initial appointments, got %d", len(original))
	}
	protectedID := original[0].ID
	if _, err := f.api.db.Exec(context.Background(), "UPDATE appointments SET manually_modified=true,title=title || ' manual',updated_at=now() WHERE id=$1", protectedID); err != nil {
		t.Fatal(err)
	}
	preview := f.preview(t, "generate")
	if preview.Operation != "replace" || preview.SnapshotToken == "" || preview.AddedCount != 1 || preview.PreservedCount != 1 || preview.RemovedCount != 1 ||
		len(preview.PreservedAppointments) != 1 || preview.PreservedAppointments[0].ID != protectedID ||
		len(preview.RemovedAppointments) != 1 || preview.RemovedAppointments[0].ID == protectedID ||
		len(preview.SelectableAppointments) != 1 || preview.SelectableAppointments[0].ID != protectedID ||
		len(preview.PreserveAppointmentIDs) != 1 || preview.PreserveAppointmentIDs[0] != protectedID {
		t.Fatalf("unexpected replace preview diff: %+v", preview)
	}
	var beforeCount int
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE source_plan_id=$1", f.plan.PlanID).Scan(&beforeCount); err != nil || beforeCount != 2 {
		t.Fatalf("replace preview changed calendar: count=%d err=%v", beforeCount, err)
	}
	result := f.apply(t, "generate", preview)
	if result.Code != http.StatusOK {
		t.Fatalf("apply replace: HTTP %d %s", result.Code, result.Body)
	}
	var preserved int
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE id=$1 AND manually_modified=true", protectedID).Scan(&preserved); err != nil || preserved != 1 {
		t.Fatalf("protected appointment was not preserved: count=%d err=%v", preserved, err)
	}
	var count int
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE source_plan_id=$1", f.plan.PlanID).Scan(&count); err != nil || count != 2 {
		t.Fatalf("replace should leave protected plus one new appointment: count=%d err=%v", count, err)
	}
}

func TestReplaceCanReplanAnUnselectedManualAppointment(t *testing.T) {
	f := newScheduleSupplementFixture(t, 2)
	original := f.generateInitial(t)
	if len(original) != 2 {
		t.Fatalf("expected two initial appointments, got %d", len(original))
	}
	manualID := original[0].ID
	if _, err := f.api.db.Exec(context.Background(), "UPDATE appointments SET manually_modified=true,title=title || ' manual',updated_at=now() WHERE id=$1", manualID); err != nil {
		t.Fatal(err)
	}

	previewRequest := scheduleRequest{PlanID: f.plan.PlanID, Preview: true, PreserveAppointmentIDs: []string{}}
	previewResponse := identityAPIRequest(t, f.api, http.MethodPost, "/v1/schedules/generate", previewRequest, f.api.generate, "")
	if previewResponse.Code != http.StatusOK {
		t.Fatalf("preview with no preserved manual sessions: HTTP %d %s", previewResponse.Code, previewResponse.Body.String())
	}
	var preview scheduleResponse
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if preview.AddedCount != 2 || preview.PreservedCount != 0 || preview.RemovedCount != 2 ||
		len(preview.SelectableAppointments) != 1 || preview.SelectableAppointments[0].ID != manualID ||
		preview.PreserveAppointmentIDs == nil || len(preview.PreserveAppointmentIDs) != 0 {
		t.Fatalf("unselected manual session must be previewed for deletion and re-planning: %+v", preview)
	}
	var beforeCount int
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE source_plan_id=$1", f.plan.PlanID).Scan(&beforeCount); err != nil || beforeCount != 2 {
		t.Fatalf("selection preview changed the calendar: count=%d err=%v", beforeCount, err)
	}

	result := f.apply(t, "generate", preview)
	if result.Code != http.StatusOK {
		t.Fatalf("apply with no preserved manual sessions: HTTP %d %s", result.Code, result.Body)
	}
	var oldCount, newCount int
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE id=ANY($1::text[])", []string{original[0].ID, original[1].ID}).Scan(&oldCount); err != nil || oldCount != 0 {
		t.Fatalf("unselected manual/automatic rows should be replaced: count=%d err=%v", oldCount, err)
	}
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE source_plan_id=$1 AND status='scheduled'", f.plan.PlanID).Scan(&newCount); err != nil || newCount != 2 {
		t.Fatalf("planner should recreate both course sessions: count=%d err=%v", newCount, err)
	}
}

func TestReplacePreviewReturnsConflictingManualSessionForUserSelection(t *testing.T) {
	f := newScheduleSupplementFixture(t, 2)
	if _, err := f.api.db.Exec(context.Background(), `INSERT INTO procedures(id,name,duration_minutes,preparation_minutes,is_relaxing,min_interval_days,default_weekly_count,default_session_count,room,is_optional)
		VALUES('supplement-optional','Optional',30,0,false,1,7,1,'room-a',true)`); err != nil {
		t.Fatal(err)
	}
	f.plan.Plans[0].ProcedureIDs = append(f.plan.Plans[0].ProcedureIDs, "supplement-optional")
	f.plan.Plans[0].ProcedureCounts["supplement-optional"] = 1
	saved := identityAPIRequest(t, f.api, http.MethodPut, "/v1/day-plans/"+f.plan.PlanID, f.plan, f.api.saveDayPlan, f.plan.PlanID)
	if saved.Code != http.StatusOK {
		t.Fatalf("save optional course requirement: HTTP %d %s", saved.Code, saved.Body.String())
	}
	if err := json.Unmarshal(saved.Body.Bytes(), &f.plan); err != nil {
		t.Fatal(err)
	}
	original := f.generateInitial(t)
	if len(original) != 2 {
		t.Fatalf("expected two mandatory appointments: %+v", original)
	}
	optionalID := "manual-optional-conflict"
	if _, err := f.api.db.Exec(context.Background(), `INSERT INTO appointments(id,title,start_at,end_at,color,status,generated_by_planner,manually_modified,patient_number,source_plan_date,source_plan_id,source_course_id,source_procedure_id,room,is_optional)
		VALUES($1,'Пациент 71 · Optional',$2::timestamp,$3::timestamp,'blue','scheduled',false,true,71,$4,$5,$6,'supplement-optional','room-a',true)`,
		optionalID, original[0].StartAt, original[0].EndAt, f.plan.Date, f.plan.PlanID, f.plan.Plans[0].CourseID); err != nil {
		t.Fatal(err)
	}

	conflictPreview := f.preview(t, "generate")
	if !conflictPreview.SelectionRequired || conflictPreview.SelectionConflict == "" || conflictPreview.UnscheduledCount != 0 ||
		len(conflictPreview.SelectableAppointments) != 1 || conflictPreview.SelectableAppointments[0].ID != optionalID ||
		len(conflictPreview.PreserveAppointmentIDs) != 1 || conflictPreview.PreserveAppointmentIDs[0] != optionalID {
		t.Fatalf("conflicting manual session must be exposed as a selectable preview, not a hard error: %+v", conflictPreview)
	}
	var beforeCount int
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE source_plan_id=$1", f.plan.PlanID).Scan(&beforeCount); err != nil || beforeCount != len(original)+1 {
		t.Fatalf("selection-required preview changed the calendar: count=%d err=%v", beforeCount, err)
	}

	request := scheduleRequest{PlanID: f.plan.PlanID, Preview: true, PreserveAppointmentIDs: []string{}}
	response := identityAPIRequest(t, f.api, http.MethodPost, "/v1/schedules/generate", request, f.api.generate, "")
	if response.Code != http.StatusOK {
		t.Fatalf("preview after deselecting the conflicting manual session: HTTP %d %s", response.Code, response.Body.String())
	}
	var revised scheduleResponse
	if err := json.Unmarshal(response.Body.Bytes(), &revised); err != nil {
		t.Fatal(err)
	}
	if revised.SelectionRequired || revised.UnscheduledCount != 0 || revised.AddedCount < 2 || revised.RemovedCount != len(original)+1 ||
		revised.PreserveAppointmentIDs == nil || len(revised.PreserveAppointmentIDs) != 0 {
		t.Fatalf("deselecting the conflicting session should produce a complete replacement preview: %+v", revised)
	}
	result := f.apply(t, "generate", revised)
	if result.Code != http.StatusOK {
		t.Fatalf("apply revised manual selection: HTTP %d %s", result.Code, result.Body)
	}
	var oldCount, newCount int
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE id=ANY($1::text[])", []string{original[0].ID, original[1].ID, optionalID}).Scan(&oldCount); err != nil || oldCount != 0 {
		t.Fatalf("deselected manual session and old automatic session should be replaced: count=%d err=%v", oldCount, err)
	}
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE source_plan_id=$1 AND status='scheduled'", f.plan.PlanID).Scan(&newCount); err != nil {
		t.Fatal(err)
	}
	if newCount < 2 {
		t.Fatalf("expected both mandatory sessions to be regenerated: count=%d", newCount)
	}
}

func TestReplaceSnapshotTokenBindsManualSelection(t *testing.T) {
	f := newScheduleSupplementFixture(t, 1)
	original := f.generateInitial(t)
	if len(original) != 1 {
		t.Fatalf("expected one initial appointment, got %d", len(original))
	}
	if _, err := f.api.db.Exec(context.Background(), "UPDATE appointments SET manually_modified=true,updated_at=now() WHERE id=$1", original[0].ID); err != nil {
		t.Fatal(err)
	}
	preview := f.preview(t, "generate") // Defaults to preserving every selectable manual session.
	if len(preview.PreserveAppointmentIDs) != 1 || preview.PreserveAppointmentIDs[0] != original[0].ID {
		t.Fatalf("expected default manual selection to preserve the session: %+v", preview)
	}
	changedSelection := scheduleRequest{PlanID: f.plan.PlanID, SnapshotToken: preview.SnapshotToken, PreserveAppointmentIDs: []string{}}
	response := identityAPIRequest(t, f.api, http.MethodPost, "/v1/schedules/generate", changedSelection, f.api.generate, "")
	if response.Code != http.StatusConflict {
		t.Fatalf("apply with a changed manual selection must reject the old token: HTTP %d %s", response.Code, response.Body.String())
	}
	var count int
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE id=$1 AND status='scheduled' AND manually_modified", original[0].ID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("stale selection apply changed the manual appointment: count=%d err=%v", count, err)
	}
}

func TestSupplementPreservesHighSeverityPrerequisitePairs(t *testing.T) {
	db := isolatedScheduleDatabase(t)
	api := &server{db: db}
	ctx := context.Background()
	const date = "2099-08-03"
	for _, statement := range []string{
		`INSERT INTO procedures(id,name,duration_minutes,preparation_minutes,is_relaxing,min_interval_days,default_weekly_count,default_session_count,room,is_optional)
		 VALUES('supplement-prep','Relaxation',20,0,true,1,7,1,'room-prep',false)`,
		`INSERT INTO procedures(id,name,duration_minutes,preparation_minutes,is_relaxing,min_interval_days,default_weekly_count,default_session_count,room,default_prerequisite_id,is_optional)
		 VALUES('supplement-target','Treatment',30,0,false,1,7,1,'room-target','supplement-prep',false)`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	created := identityAPIRequest(t, api, http.MethodPost, "/v1/day-plans", createDayPlanRequest{Date: date, Name: "Prerequisite supplement"}, api.createDayPlan, "")
	if created.Code != http.StatusCreated {
		t.Fatalf("create plan: HTTP %d %s", created.Code, created.Body.String())
	}
	var plan dayPlan
	if err := json.Unmarshal(created.Body.Bytes(), &plan); err != nil {
		t.Fatal(err)
	}
	plan.Plans = []patientPlan{{
		PatientNumber: 72, Severity: "high", StayDays: 5,
		ArrivalDate: date, DepartureDate: "2099-08-07",
		ProcedureIDs:           []string{"supplement-prep", "supplement-target"},
		ProcedureCounts:        map[string]int{"supplement-prep": 1, "supplement-target": 1},
		ProcedurePrerequisites: map[string]string{"supplement-target": "supplement-prep"},
	}}
	saved := identityAPIRequest(t, api, http.MethodPut, "/v1/day-plans/"+plan.PlanID, plan, api.saveDayPlan, plan.PlanID)
	if saved.Code != http.StatusOK {
		t.Fatalf("save plan: HTTP %d %s", saved.Code, saved.Body.String())
	}
	if err := json.Unmarshal(saved.Body.Bytes(), &plan); err != nil {
		t.Fatal(err)
	}
	fixture := &scheduleSupplementFixture{api: api, plan: plan}
	original := fixture.generateInitial(t)
	if len(original) != 2 {
		t.Fatalf("expected one protected prerequisite pair, got %d appointments", len(original))
	}
	loaded, err := loadDayPlanByID(ctx, db, plan.PlanID)
	if err != nil {
		t.Fatal(err)
	}
	loaded.Plans[0].ProcedureCounts["supplement-prep"] = 2
	loaded.Plans[0].ProcedureCounts["supplement-target"] = 2
	updated := identityAPIRequest(t, api, http.MethodPut, "/v1/day-plans/"+plan.PlanID, loaded, api.saveDayPlan, plan.PlanID)
	if updated.Code != http.StatusOK {
		t.Fatalf("update high severity course: HTTP %d %s", updated.Code, updated.Body.String())
	}
	if err := json.Unmarshal(updated.Body.Bytes(), &fixture.plan); err != nil {
		t.Fatal(err)
	}
	preview := fixture.preview(t, "supplement")
	if preview.UnscheduledCount != 0 || preview.AddedCount != 2 || preview.PreservedCount != 2 || preview.RemovedCount != 0 {
		t.Fatalf("supplement did not preserve and complete the prerequisite pair: %+v", preview)
	}
	result := fixture.apply(t, "supplement", preview)
	if result.Code != http.StatusOK {
		t.Fatalf("apply prerequisite supplement: HTTP %d %s", result.Code, result.Body)
	}
	var total, prepCount, targetCount int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM appointments WHERE source_plan_id=$1", plan.PlanID).Scan(&total); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, "SELECT count(*) FROM appointments WHERE source_plan_id=$1 AND source_procedure_id='supplement-prep'", plan.PlanID).Scan(&prepCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, "SELECT count(*) FROM appointments WHERE source_plan_id=$1 AND source_procedure_id='supplement-target'", plan.PlanID).Scan(&targetCount); err != nil {
		t.Fatal(err)
	}
	if total != 4 || prepCount != 2 || targetCount != 2 {
		t.Fatalf("expected two complete prerequisite pairs, total=%d prep=%d target=%d", total, prepCount, targetCount)
	}
}

func TestSupplementRejectsExistingSessionOnPatientAbsence(t *testing.T) {
	f := newScheduleSupplementFixture(t, 1)
	original := f.generateInitial(t)
	if len(original) != 1 || original[0].PatientNumber == nil {
		t.Fatalf("expected one patient appointment, got %+v", original)
	}
	f.updateSessionCount(t, 2)
	absenceDate := original[0].StartAt[:10]
	if _, err := f.api.db.Exec(context.Background(), `INSERT INTO patient_absences(schedule_date,patient_number,from_date,to_date,reason,course_id)
		VALUES($1,$2,$3,$3,'illness',$4)`, f.plan.Date, *original[0].PatientNumber, absenceDate, original[0].SourceCourseID); err != nil {
		t.Fatal(err)
	}
	request := scheduleRequest{PlanID: f.plan.PlanID, Preview: true}
	response := identityAPIRequest(t, f.api, http.MethodPost, "/v1/schedules/supplement", request, f.api.supplement, "")
	if response.Code != http.StatusConflict {
		t.Fatalf("supplement must reject a protected session that now falls on an absence: HTTP %d %s", response.Code, response.Body.String())
	}
	var count int
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE source_plan_id=$1", f.plan.PlanID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("rejected supplement changed existing appointments: count=%d err=%v", count, err)
	}
}

func TestReplaceDoesNotClaimAmbiguousDateOnlyLegacyAppointments(t *testing.T) {
	f := newScheduleSupplementFixture(t, 1)
	original := f.generateInitial(t)
	if len(original) != 1 {
		t.Fatalf("expected one initial appointment, got %d", len(original))
	}
	second := identityAPIRequest(t, f.api, http.MethodPost, "/v1/day-plans", createDayPlanRequest{Date: f.plan.Date, Name: "Second same-date plan"}, f.api.createDayPlan, "")
	if second.Code != http.StatusCreated {
		t.Fatalf("create second same-date plan: HTTP %d %s", second.Code, second.Body.String())
	}
	if _, err := f.api.db.Exec(context.Background(), "ALTER TABLE appointments DISABLE TRIGGER appointments_course_identity_sync"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.api.db.Exec(context.Background(), `INSERT INTO appointments(id,title,start_at,end_at,description,color,status,generated_by_planner,manually_modified,patient_number,source_plan_date,room,is_optional)
		VALUES('legacy-date-only','Legacy date-only', $1::date + time '12:00', $1::date + time '12:30', '', 'teal', 'scheduled', true, false, 71, $1, 'legacy-room', false)`, f.plan.Date); err != nil {
		_, _ = f.api.db.Exec(context.Background(), "ALTER TABLE appointments ENABLE TRIGGER appointments_course_identity_sync")
		t.Fatal(err)
	}
	if _, err := f.api.db.Exec(context.Background(), "ALTER TABLE appointments ENABLE TRIGGER appointments_course_identity_sync"); err != nil {
		t.Fatal(err)
	}
	preview := f.preview(t, "generate")
	if preview.RemovedCount != 1 || len(preview.RemovedAppointments) != 1 || preview.RemovedAppointments[0].ID != original[0].ID {
		t.Fatalf("ambiguous legacy appointment was claimed by a plan preview: %+v", preview)
	}
	result := f.apply(t, "generate", preview)
	if result.Code != http.StatusOK {
		t.Fatalf("apply replacement: HTTP %d %s", result.Code, result.Body)
	}
	var legacyCount, planCount int
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE id='legacy-date-only'").Scan(&legacyCount); err != nil {
		t.Fatal(err)
	}
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE source_plan_id=$1", f.plan.PlanID).Scan(&planCount); err != nil {
		t.Fatal(err)
	}
	if legacyCount != 1 || planCount != 1 {
		t.Fatalf("replacement must leave ambiguous legacy row untouched: legacy=%d selectedPlan=%d", legacyCount, planCount)
	}
}

func TestRemovingPatientDeletesAutomaticAppointmentsAndDoesNotAdoptThemWhenReAdded(t *testing.T) {
	f := newScheduleSupplementFixture(t, 1)
	original := f.generateInitial(t)
	if len(original) != 1 {
		t.Fatalf("expected one initial appointment, got %d", len(original))
	}
	oldCourseID := f.plan.Plans[0].CourseID

	removed := f.plan
	removed.Plans = []patientPlan{}
	removed.SelectedPatientNumber = nil
	response := identityAPIRequest(t, f.api, http.MethodPut, "/v1/day-plans/"+removed.PlanID, removed, f.api.saveDayPlan, removed.PlanID)
	if response.Code != http.StatusOK {
		t.Fatalf("remove patient: HTTP %d %s", response.Code, response.Body.String())
	}
	var count int
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE source_plan_id=$1", f.plan.PlanID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("removing a patient must remove its untouched automatic appointments: count=%d err=%v", count, err)
	}
	if err := json.Unmarshal(response.Body.Bytes(), &f.plan); err != nil {
		t.Fatal(err)
	}

	f.plan.Plans = []patientPlan{{
		PatientNumber: 71, Severity: "medium", StayDays: 5,
		ArrivalDate: f.plan.Date, DepartureDate: "2099-08-07",
		ProcedureIDs: []string{"supplement-treatment"}, ProcedureCounts: map[string]int{"supplement-treatment": 1},
	}}
	response = identityAPIRequest(t, f.api, http.MethodPut, "/v1/day-plans/"+f.plan.PlanID, f.plan, f.api.saveDayPlan, f.plan.PlanID)
	if response.Code != http.StatusOK {
		t.Fatalf("re-add patient with same number: HTTP %d %s", response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &f.plan); err != nil {
		t.Fatal(err)
	}
	newCourseID := f.plan.Plans[0].CourseID
	if newCourseID == "" || newCourseID == oldCourseID {
		t.Fatalf("re-added patient must receive a new course identity: old=%s new=%s", oldCourseID, newCourseID)
	}
	preview := f.preview(t, "supplement")
	if preview.AddedCount != 1 || preview.PreservedCount != 0 || preview.RemovedCount != 0 || preview.UnscheduledCount != 0 {
		t.Fatalf("old appointments must not be adopted into the new course: %+v", preview)
	}
	result := f.apply(t, "supplement", preview)
	if result.Code != http.StatusOK {
		t.Fatalf("apply supplement for re-added patient: HTTP %d %s", result.Code, result.Body)
	}
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE source_course_id=$1 AND status='scheduled'", newCourseID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("new course must receive exactly one new appointment: count=%d err=%v", count, err)
	}
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE id=$1", original[0].ID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("removed course appointment was unexpectedly retained: count=%d err=%v", count, err)
	}
}

func TestRemovingPatientRejectsActiveProtectedAppointments(t *testing.T) {
	f := newScheduleSupplementFixture(t, 1)
	original := f.generateInitial(t)
	if len(original) != 1 {
		t.Fatalf("expected one initial appointment, got %d", len(original))
	}
	if _, err := f.api.db.Exec(context.Background(), "UPDATE appointments SET manually_modified=true,updated_at=now() WHERE id=$1", original[0].ID); err != nil {
		t.Fatal(err)
	}
	removed := f.plan
	removed.Plans = []patientPlan{}
	removed.SelectedPatientNumber = nil
	response := identityAPIRequest(t, f.api, http.MethodPut, "/v1/day-plans/"+removed.PlanID, removed, f.api.saveDayPlan, removed.PlanID)
	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("removing a patient with an active protected appointment must fail: HTTP %d %s", response.Code, response.Body.String())
	}
	var patients, appointments int
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM day_plan_patients WHERE plan_id=$1", f.plan.PlanID).Scan(&patients); err != nil || patients != 1 {
		t.Fatalf("rejected removal changed the patient plan: count=%d err=%v", patients, err)
	}
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE id=$1 AND status='scheduled' AND manually_modified", original[0].ID).Scan(&appointments); err != nil || appointments != 1 {
		t.Fatalf("rejected removal changed the protected appointment: count=%d err=%v", appointments, err)
	}
}

func TestPutCancellationProtectsGeneratedAppointmentFromReplacement(t *testing.T) {
	f := newScheduleSupplementFixture(t, 1)
	original := f.generateInitial(t)
	if len(original) != 1 {
		t.Fatalf("expected one initial appointment, got %d", len(original))
	}
	cancelled := original[0]
	cancelled.Status = "cancelled"
	cancelled.GeneratedByPlanner = true
	cancelled.ManuallyModified = false
	response := identityAPIRequest(t, f.api, http.MethodPut, "/v1/appointments/"+cancelled.ID, cancelled, f.api.saveAppointment, cancelled.ID)
	if response.Code != http.StatusOK {
		t.Fatalf("cancel appointment via PUT: HTTP %d %s", response.Code, response.Body.String())
	}
	var responseAppointment appointment
	if err := json.Unmarshal(response.Body.Bytes(), &responseAppointment); err != nil || !responseAppointment.ManuallyModified {
		t.Fatalf("PUT cancellation response must reflect the persisted manual-protection flag: appointment=%+v err=%v", responseAppointment, err)
	}
	var manuallyModified bool
	if err := f.api.db.QueryRow(context.Background(), "SELECT manually_modified FROM appointments WHERE id=$1", cancelled.ID).Scan(&manuallyModified); err != nil || !manuallyModified {
		t.Fatalf("status change must protect the generated appointment: manuallyModified=%v err=%v", manuallyModified, err)
	}
	preview := f.preview(t, "generate")
	if preview.RemovedCount != 0 {
		t.Fatalf("replacement must not delete a manually cancelled generated appointment: %+v", preview)
	}
	result := f.apply(t, "generate", preview)
	if result.Code != http.StatusOK {
		t.Fatalf("apply replacement after manual cancellation: HTTP %d %s", result.Code, result.Body)
	}
	var cancelledCount, scheduledCount int
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE id=$1 AND status='cancelled' AND manually_modified", cancelled.ID).Scan(&cancelledCount); err != nil || cancelledCount != 1 {
		t.Fatalf("cancelled appointment was reactivated or removed: count=%d err=%v", cancelledCount, err)
	}
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE source_plan_id=$1 AND status='scheduled'", f.plan.PlanID).Scan(&scheduledCount); err != nil || scheduledCount != 1 {
		t.Fatalf("replacement must generate one active replacement for the cancelled session: count=%d err=%v", scheduledCount, err)
	}
}

func TestScheduleReportPersistsOptionalCountsAndRejectsMismatchedDate(t *testing.T) {
	f := newScheduleSupplementFixture(t, 1)
	if _, err := f.api.db.Exec(context.Background(), `INSERT INTO procedures(id,name,duration_minutes,preparation_minutes,is_relaxing,min_interval_days,default_weekly_count,default_session_count,room,is_optional)
		VALUES('supplement-optional-report','Optional report session',20,0,false,1,7,1,'room-b',true)`); err != nil {
		t.Fatal(err)
	}
	plan, err := loadDayPlanByID(context.Background(), f.api.db, f.plan.PlanID)
	if err != nil {
		t.Fatal(err)
	}
	plan.Plans[0].ProcedureIDs = append(plan.Plans[0].ProcedureIDs, "supplement-optional-report")
	plan.Plans[0].ProcedureCounts["supplement-optional-report"] = 1
	response := identityAPIRequest(t, f.api, http.MethodPut, "/v1/day-plans/"+plan.PlanID, plan, f.api.saveDayPlan, plan.PlanID)
	if response.Code != http.StatusOK {
		t.Fatalf("save optional course session: HTTP %d %s", response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &f.plan); err != nil {
		t.Fatal(err)
	}
	preview := f.preview(t, "generate")
	if preview.OptionalRequestedCount != 1 {
		t.Fatalf("expected one requested optional session in preview: %+v", preview)
	}
	result := f.apply(t, "generate", preview)
	if result.Code != http.StatusOK {
		t.Fatalf("apply schedule with optional session: HTTP %d %s", result.Code, result.Body)
	}
	correct := httptest.NewRecorder()
	correctRequest := httptest.NewRequest(http.MethodGet, "/v1/schedule-report?planId="+f.plan.PlanID+"&date="+f.plan.Date, nil)
	f.api.getScheduleReport(correct, correctRequest)
	if correct.Code != http.StatusOK {
		t.Fatalf("load schedule report: HTTP %d %s", correct.Code, correct.Body.String())
	}
	var report scheduleReport
	if err := json.Unmarshal(correct.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.OptionalRequestedCount == nil || *report.OptionalRequestedCount != preview.OptionalRequestedCount ||
		report.OptionalScheduledCount == nil || *report.OptionalScheduledCount != preview.OptionalScheduledCount ||
		report.OptionalSkippedCount == nil || *report.OptionalSkippedCount != preview.OptionalSkippedCount {
		t.Fatalf("persisted report lost optional metrics: %+v; preview=%+v", report, preview)
	}

	wrongDate := httptest.NewRecorder()
	wrongRequest := httptest.NewRequest(http.MethodGet, "/v1/schedule-report?planId="+f.plan.PlanID+"&date=2099-08-04", nil)
	f.api.getScheduleReport(wrongDate, wrongRequest)
	if wrongDate.Code != http.StatusConflict {
		t.Fatalf("existing report must still reject a date that does not match planId: HTTP %d %s", wrongDate.Code, wrongDate.Body.String())
	}
}

func TestReplacePreservesCancelledAutomaticAppointmentHistory(t *testing.T) {
	f := newScheduleSupplementFixture(t, 1)
	original := f.generateInitial(t)
	if len(original) != 1 {
		t.Fatalf("expected one initial appointment, got %d", len(original))
	}
	if _, err := f.api.db.Exec(context.Background(), "UPDATE appointments SET status='cancelled',manually_modified=false WHERE id=$1", original[0].ID); err != nil {
		t.Fatal(err)
	}

	preview := f.preview(t, "generate")
	if preview.RemovedCount != 0 || preview.PreservedCount != 1 {
		t.Fatalf("replace must preserve cancelled generated history: %+v", preview)
	}
	result := f.apply(t, "generate", preview)
	if result.Code != http.StatusOK {
		t.Fatalf("apply replacement: HTTP %d %s", result.Code, result.Body)
	}
	var cancelledCount, scheduledCount int
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE id=$1 AND status='cancelled' AND generated_by_planner AND NOT manually_modified", original[0].ID).Scan(&cancelledCount); err != nil || cancelledCount != 1 {
		t.Fatalf("replacement removed cancelled appointment history: count=%d err=%v", cancelledCount, err)
	}
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE source_plan_id=$1 AND status='scheduled'", f.plan.PlanID).Scan(&scheduledCount); err != nil || scheduledCount != 1 {
		t.Fatalf("replacement must create a new active appointment for the required session: count=%d err=%v", scheduledCount, err)
	}
}

func TestRemovingPatientDetachesCancelledAutomaticAppointmentHistory(t *testing.T) {
	f := newScheduleSupplementFixture(t, 1)
	original := f.generateInitial(t)
	if len(original) != 1 {
		t.Fatalf("expected one initial appointment, got %d", len(original))
	}
	oldCourseID := f.plan.Plans[0].CourseID
	if _, err := f.api.db.Exec(context.Background(), "UPDATE appointments SET status='cancelled',manually_modified=false WHERE id=$1", original[0].ID); err != nil {
		t.Fatal(err)
	}

	removed := f.plan
	removed.Plans = []patientPlan{}
	removed.SelectedPatientNumber = nil
	response := identityAPIRequest(t, f.api, http.MethodPut, "/v1/day-plans/"+removed.PlanID, removed, f.api.saveDayPlan, removed.PlanID)
	if response.Code != http.StatusOK {
		t.Fatalf("remove patient: HTTP %d %s", response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &f.plan); err != nil {
		t.Fatal(err)
	}
	var status string
	var detached bool
	if err := f.api.db.QueryRow(context.Background(), "SELECT status,source_plan_id IS NULL AND source_course_id IS NULL AND source_plan_date IS NULL FROM appointments WHERE id=$1", original[0].ID).Scan(&status, &detached); err != nil || status != "cancelled" || !detached {
		t.Fatalf("cancelled history must remain but detach from the removed course: status=%q detached=%v err=%v", status, detached, err)
	}

	f.plan.Plans = []patientPlan{{
		PatientNumber: 71, Severity: "medium", StayDays: 5,
		ArrivalDate: f.plan.Date, DepartureDate: "2099-08-07",
		ProcedureIDs: []string{"supplement-treatment"}, ProcedureCounts: map[string]int{"supplement-treatment": 1},
	}}
	response = identityAPIRequest(t, f.api, http.MethodPut, "/v1/day-plans/"+f.plan.PlanID, f.plan, f.api.saveDayPlan, f.plan.PlanID)
	if response.Code != http.StatusOK {
		t.Fatalf("re-add patient: HTTP %d %s", response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &f.plan); err != nil {
		t.Fatal(err)
	}
	newCourseID := f.plan.Plans[0].CourseID
	if newCourseID == "" || newCourseID == oldCourseID {
		t.Fatalf("re-added patient must receive a new course identity: old=%s new=%s", oldCourseID, newCourseID)
	}
	preview := f.preview(t, "supplement")
	if preview.AddedCount != 1 || preview.PreservedCount != 0 || preview.RemovedCount != 0 {
		t.Fatalf("detached cancelled history must not be adopted into the new course: %+v", preview)
	}
	result := f.apply(t, "supplement", preview)
	if result.Code != http.StatusOK {
		t.Fatalf("apply supplement: HTTP %d %s", result.Code, result.Body)
	}
	var historyCount, newCourseCount int
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE id=$1 AND status='cancelled' AND source_plan_id IS NULL AND source_course_id IS NULL", original[0].ID).Scan(&historyCount); err != nil || historyCount != 1 {
		t.Fatalf("cancelled history disappeared or was relinked: count=%d err=%v", historyCount, err)
	}
	if err := f.api.db.QueryRow(context.Background(), "SELECT count(*) FROM appointments WHERE source_course_id=$1 AND status='scheduled'", newCourseID).Scan(&newCourseCount); err != nil || newCourseCount != 1 {
		t.Fatalf("new course must receive exactly one new appointment: count=%d err=%v", newCourseCount, err)
	}
}

func TestScheduleReportReadsLegacyDateOnlyReportWithoutPlan(t *testing.T) {
	f := newScheduleSupplementFixture(t, 1)
	const legacyDate = "2099-09-01"
	if _, err := f.api.db.Exec(context.Background(), `INSERT INTO schedule_reports(schedule_date,scheduled_count,unscheduled_count,unscheduled_patient_numbers)
		VALUES ($1,12,3,ARRAY[71,72,73])`, legacyDate); err != nil {
		t.Fatal(err)
	}

	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/v1/schedule-report?date="+legacyDate, nil)
	f.api.getScheduleReport(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("read legacy date-only report: HTTP %d %s", response.Code, response.Body.String())
	}
	var report scheduleReport
	if err := json.Unmarshal(response.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.PlanID != "" || report.Date != legacyDate || report.ScheduledCount != 12 || report.UnscheduledCount != 3 ||
		!reflect.DeepEqual(report.UnscheduledPatients, []int{71, 72, 73}) {
		t.Fatalf("legacy report was not returned intact: %+v", report)
	}
}
