package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func courseSessionRequest(t *testing.T, api *server, input addCourseSessionRequest) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/course-sessions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	api.addCourseSession(rec, req)
	return rec
}

func courseAppointmentUpdateRequest(t *testing.T, api *server, item appointment) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPut, "/v1/appointments/"+item.ID, bytes.NewReader(body))
	req.SetPathValue("id", item.ID)
	rec := httptest.NewRecorder()
	api.saveAppointment(rec, req)
	return rec
}

func TestAddCourseSessionUpdatesCourseAndPreservesEditableTitle(t *testing.T) {
	db := isolatedScheduleDatabase(t)
	api := &server{db: db}
	ctx := context.Background()
	for _, query := range []string{
		`INSERT INTO procedures(id,position,name,duration_minutes,preparation_minutes,is_relaxing,min_interval_days,default_weekly_count,default_session_count,room,is_optional)
		 VALUES('extra-massage',0,'Лечебный массаж',30,10,false,1,7,1,'101',false)`,
		`INSERT INTO day_plans(schedule_date,revision) VALUES('2099-06-01',0)`,
		`INSERT INTO day_plan_patients(schedule_date,patient_number,severity,stay_days,arrival_date,discharge_date)
		 VALUES('2099-06-01',42,'medium',5,'2099-06-01','2099-06-05')`,
	} {
		if _, err := db.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	response := courseSessionRequest(t, api, addCourseSessionRequest{
		PlanDate: "2099-06-01", PatientNumber: 42, ProcedureID: "extra-massage",
		Title: "Пациент 42 · Массаж (дополнительный)", StartAt: "2099-06-01T10:00", EndAt: "2099-06-01T10:40",
		Description: "Дополнительный сеанс", Color: "teal", Room: "101",
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("add course session: %d %s", response.Code, response.Body.String())
	}
	var saved appointment
	if err := json.Unmarshal(response.Body.Bytes(), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Title != "Пациент 42 · Массаж (дополнительный)" || saved.PatientNumber == nil || *saved.PatientNumber != 42 || saved.ProcedureID != "extra-massage" || saved.SourcePlanDate != "2099-06-01" || !saved.GeneratedByPlanner || !saved.ManuallyModified {
		t.Fatalf("saved course appointment lost its editable title or course link: %+v", saved)
	}
	var count, revision, appointmentCount int
	if err := db.QueryRow(ctx, `SELECT session_count FROM day_plan_items WHERE schedule_date='2099-06-01' AND patient_number=42 AND procedure_id='extra-massage'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT revision FROM day_plans WHERE schedule_date='2099-06-01'`).Scan(&revision); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM appointments WHERE id=$1 AND title=$2 AND source_plan_date='2099-06-01' AND source_procedure_id='extra-massage'`, saved.ID, saved.Title).Scan(&appointmentCount); err != nil {
		t.Fatal(err)
	}
	if count != 1 || revision != 1 || appointmentCount != 1 {
		t.Fatalf("course and appointment were not committed together: sessions=%d revision=%d appointments=%d", count, revision, appointmentCount)
	}

	// A rejected second booking must not increment the course count.
	conflict := courseSessionRequest(t, api, addCourseSessionRequest{
		PlanDate: "2099-06-01", PatientNumber: 42, ProcedureID: "extra-massage",
		Title: "Повтор", StartAt: "2099-06-01T10:20", EndAt: "2099-06-01T11:00",
		Color: "teal", Room: "101",
	})
	if conflict.Code != http.StatusConflict {
		t.Fatalf("overlapping patient session should be rejected: %d %s", conflict.Code, conflict.Body.String())
	}
	if err := db.QueryRow(ctx, `SELECT session_count FROM day_plan_items WHERE schedule_date='2099-06-01' AND patient_number=42 AND procedure_id='extra-massage'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("rejected appointment changed course count: %d", count)
	}
}

func TestAdditionalCourseSessionOutsideTreatmentPeriodStaysSeparateFromPlan(t *testing.T) {
	db := isolatedScheduleDatabase(t)
	api := &server{db: db}
	ctx := context.Background()
	for _, query := range []string{
		`INSERT INTO procedures(id,position,name,duration_minutes,preparation_minutes,is_relaxing,min_interval_days,default_weekly_count,default_session_count,room,is_optional)
		 VALUES('outside-massage',0,'Лечебный массаж',30,0,false,1,7,1,'101',false)`,
		`INSERT INTO day_plans(schedule_date,revision) VALUES('2099-06-01',0)`,
		`INSERT INTO day_plan_patients(schedule_date,patient_number,severity,stay_days,arrival_date,discharge_date)
		 VALUES('2099-06-01',52,'medium',5,'2099-06-01','2099-06-05')`,
	} {
		if _, err := db.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	var planID, courseID string
	if err := db.QueryRow(ctx, `SELECT plan_id::text,course_id::text FROM day_plan_patients WHERE schedule_date='2099-06-01' AND patient_number=52`).Scan(&planID, &courseID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO day_plan_items(course_id,schedule_date,patient_number,procedure_id,position,session_count)
		VALUES($1,'2099-06-01',52,'outside-massage',0,1)`, courseID); err != nil {
		t.Fatal(err)
	}

	input := addCourseSessionRequest{
		PlanID: planID, CourseID: courseID, PlanDate: "2099-06-01", PatientNumber: 52, ProcedureID: "outside-massage",
		Title: "Пациент 52 · Массаж (дополнительный)", StartAt: "2099-06-08T10:00", EndAt: "2099-06-08T10:30",
		Description: "Дополнительный сеанс вне периода лечения", Color: "teal", Room: "101",
	}
	rejected := courseSessionRequest(t, api, input)
	if rejected.Code != http.StatusUnprocessableEntity {
		t.Fatalf("outside-period session without explicit confirmation must be rejected: %d %s", rejected.Code, rejected.Body.String())
	}
	input.IsAdditional = true
	response := courseSessionRequest(t, api, input)
	if response.Code != http.StatusCreated {
		t.Fatalf("explicit additional session should be accepted: %d %s", response.Code, response.Body.String())
	}
	var saved appointment
	if err := json.Unmarshal(response.Body.Bytes(), &saved); err != nil {
		t.Fatal(err)
	}
	if !saved.IsAdditional || saved.SourcePlanID != planID || saved.SourceCourseID != courseID || saved.SourcePlanDate != "2099-06-01" {
		t.Fatalf("additional appointment lost its marker or course identity: %+v", saved)
	}
	var plannedCount int
	var arrivalDate, departureDate string
	if err := db.QueryRow(ctx, `SELECT i.session_count,p.arrival_date::text,p.discharge_date::text
		FROM day_plan_items i JOIN day_plan_patients p ON p.course_id=i.course_id
		WHERE i.course_id=$1 AND i.procedure_id='outside-massage'`, courseID).Scan(&plannedCount, &arrivalDate, &departureDate); err != nil {
		t.Fatal(err)
	}
	if plannedCount != 1 || arrivalDate != "2099-06-01" || departureDate != "2099-06-05" {
		t.Fatalf("additional session must not change planned count or treatment dates: count=%d arrival=%s departure=%s", plannedCount, arrivalDate, departureDate)
	}

	preview := scheduleAPIRequest(t, http.MethodPost, "/v1/schedules/generate", scheduleRequest{PlanID: planID, Preview: true}, api.generate)
	if preview.Code != http.StatusOK {
		t.Fatalf("schedule preview must preserve the out-of-period additional session: %d %s", preview.Code, preview.Body.String())
	}
	var previewResult scheduleResponse
	if err := json.Unmarshal(preview.Body.Bytes(), &previewResult); err != nil {
		t.Fatal(err)
	}
	if previewResult.ScheduledCount != 1 || previewResult.UnscheduledCount != 0 || len(previewResult.PreservedAppointments) != 1 || previewResult.PreservedAppointments[0].ID != saved.ID || len(previewResult.Appointments) != 1 {
		t.Fatalf("additional session must remain separate from planned demand during generation: %+v", previewResult)
	}

	// The additional marker is server-owned and survives edits of the appointment.
	saved.StartAt, saved.EndAt = "2099-06-10T10:00", "2099-06-10T10:30"
	updated := courseAppointmentUpdateRequest(t, api, saved)
	if updated.Code != http.StatusOK {
		t.Fatalf("additional appointment should remain editable outside the treatment period: %d %s", updated.Code, updated.Body.String())
	}
	var updatedAppointment appointment
	if err := json.Unmarshal(updated.Body.Bytes(), &updatedAppointment); err != nil || !updatedAppointment.IsAdditional {
		t.Fatalf("editing must preserve the additional marker: appointment=%+v err=%v", updatedAppointment, err)
	}
	insideAttempt := updatedAppointment
	insideAttempt.StartAt, insideAttempt.EndAt = "2099-06-03T10:00", "2099-06-03T10:30"
	insideMoveRejected := courseAppointmentUpdateRequest(t, api, insideAttempt)
	if insideMoveRejected.Code != http.StatusUnprocessableEntity {
		t.Fatalf("an additional appointment must not be moved inside the treatment period while retaining its marker: %d %s", insideMoveRejected.Code, insideMoveRejected.Body.String())
	}
	var preservedStart string
	if err := db.QueryRow(ctx, `SELECT to_char(start_at,'YYYY-MM-DD"T"HH24:MI') FROM appointments WHERE id=$1`, saved.ID).Scan(&preservedStart); err != nil || preservedStart != "2099-06-10T10:00" {
		t.Fatalf("rejected in-period move must leave the additional appointment unchanged: start=%s err=%v", preservedStart, err)
	}

	// An ordinary course session must not gain the same exception when moved out of range.
	input.IsAdditional = false
	input.StartAt, input.EndAt = "2099-06-02T10:00", "2099-06-02T10:30"
	input.Title = "Пациент 52 · Массаж"
	normalResponse := courseSessionRequest(t, api, input)
	if normalResponse.Code != http.StatusCreated {
		t.Fatalf("normal in-period course session: %d %s", normalResponse.Code, normalResponse.Body.String())
	}
	var normal appointment
	if err := json.Unmarshal(normalResponse.Body.Bytes(), &normal); err != nil {
		t.Fatal(err)
	}
	normal.StartAt, normal.EndAt = "2099-06-08T10:00", "2099-06-08T10:30"
	moveRejected := courseAppointmentUpdateRequest(t, api, normal)
	if moveRejected.Code != http.StatusUnprocessableEntity {
		t.Fatalf("ordinary course appointment must not be moved outside the treatment period: %d %s", moveRejected.Code, moveRejected.Body.String())
	}
}

func TestAdditionalOptionalSessionRemainsOccupiedDuringRegeneration(t *testing.T) {
	db := isolatedScheduleDatabase(t)
	api := &server{db: db}
	ctx := context.Background()
	for _, query := range []string{
		`INSERT INTO procedures(id,position,name,duration_minutes,preparation_minutes,is_relaxing,min_interval_days,default_weekly_count,default_session_count,room,is_optional)
		 VALUES
		 ('additional-before',0,'Основная до',30,0,false,1,7,1,'101',false),
		 ('additional-after',1,'Основная после',30,0,false,1,7,1,'101',false),
		 ('additional-optional',2,'Дополнительная',30,0,false,1,7,1,'101',true),
		 ('other-patient-procedure',3,'Процедура другого пациента',30,0,false,1,7,1,'101',false)`,
		`INSERT INTO day_plans(schedule_date,revision) VALUES('2099-06-01',0)`,
		`INSERT INTO day_plan_patients(schedule_date,patient_number,severity,stay_days,arrival_date,discharge_date)
		 VALUES
		 ('2099-06-01',52,'medium',5,'2099-06-01','2099-06-05'),
		 ('2099-06-01',53,'medium',1,'2099-06-08','2099-06-08')`,
	} {
		if _, err := db.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	var planID, firstCourseID, secondCourseID string
	if err := db.QueryRow(ctx, `SELECT plan_id::text FROM day_plans WHERE schedule_date='2099-06-01'`).Scan(&planID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT course_id::text FROM day_plan_patients WHERE schedule_date='2099-06-01' AND patient_number=52`).Scan(&firstCourseID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT course_id::text FROM day_plan_patients WHERE schedule_date='2099-06-01' AND patient_number=53`).Scan(&secondCourseID); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		courseID  string
		patient   int
		procedure string
		position  int
	}{
		{firstCourseID, 52, "additional-before", 0},
		{firstCourseID, 52, "additional-after", 1},
		{firstCourseID, 52, "additional-optional", 2},
		{secondCourseID, 53, "other-patient-procedure", 0},
	} {
		if _, err := db.Exec(ctx, `INSERT INTO day_plan_items(course_id,schedule_date,patient_number,procedure_id,position,session_count)
			VALUES($1,'2099-06-01',$2,$3,$4,1)`, item.courseID, item.patient, item.procedure, item.position); err != nil {
			t.Fatal(err)
		}
	}
	for _, booking := range []struct {
		procedure string
		start     string
		end       string
	}{
		{"additional-before", "2099-06-08T09:00", "2099-06-08T09:30"},
		{"additional-after", "2099-06-08T10:00", "2099-06-08T10:30"},
		{"additional-optional", "2099-06-08T09:30", "2099-06-08T10:00"},
	} {
		response := courseSessionRequest(t, api, addCourseSessionRequest{
			PlanID: planID, CourseID: firstCourseID, PlanDate: "2099-06-01", PatientNumber: 52,
			ProcedureID: booking.procedure, Title: booking.procedure,
			StartAt: booking.start, EndAt: booking.end, Color: "teal", Room: "101", IsAdditional: true,
		})
		if response.Code != http.StatusCreated {
			t.Fatalf("add protected additional session %s: %d %s", booking.procedure, response.Code, response.Body.String())
		}
	}

	preview := scheduleAPIRequest(t, http.MethodPost, "/v1/schedules/generate", scheduleRequest{PlanID: planID, Preview: true}, api.generate)
	if preview.Code != http.StatusOK {
		t.Fatalf("preview with additional optional occupancy: %d %s", preview.Code, preview.Body.String())
	}
	var result scheduleResponse
	if err := json.Unmarshal(preview.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.UnscheduledCount != 0 {
		t.Fatalf("the other patient should fit outside the protected additional slot: %+v", result)
	}
	otherPatientAppointments := []appointment{}
	for _, item := range result.Appointments {
		if item.PatientNumber != nil && *item.PatientNumber == 53 {
			otherPatientAppointments = append(otherPatientAppointments, item)
		}
	}
	if len(otherPatientAppointments) != 1 {
		t.Fatalf("expected one generated appointment for the other patient: %+v", otherPatientAppointments)
	}
	otherSlot, err := appointmentSlot(otherPatientAppointments[0], planID)
	if err != nil {
		t.Fatal(err)
	}
	additionalStart, _ := time.ParseInLocation("2006-01-02T15:04", "2099-06-08T09:30", time.Local)
	additionalEnd := additionalStart.Add(30 * time.Minute)
	if otherSlot.start.Before(additionalEnd) && otherSlot.end.After(additionalStart) {
		t.Fatalf("generated appointment overlapped a protected additional optional session: %+v", otherPatientAppointments[0])
	}
}

func TestSavingCourseCannotRemoveProcedureUsedByAdditionalSession(t *testing.T) {
	db := isolatedScheduleDatabase(t)
	api := &server{db: db}
	ctx := context.Background()
	for _, query := range []string{
		`INSERT INTO procedures(id,position,name,duration_minutes,preparation_minutes,is_relaxing,min_interval_days,default_weekly_count,default_session_count,room,is_optional)
		 VALUES('additional-kept',0,'Массаж с доп. сеансом',30,0,false,1,7,1,'101',false),
	       ('additional-remaining',1,'Оставшаяся процедура',30,0,false,1,7,1,'102',false)`,
		`INSERT INTO day_plans(schedule_date,revision) VALUES('2099-06-01',0)`,
		`INSERT INTO day_plan_patients(schedule_date,patient_number,severity,stay_days,arrival_date,discharge_date)
		 VALUES('2099-06-01',54,'medium',5,'2099-06-01','2099-06-05')`,
	} {
		if _, err := db.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	var planID, courseID string
	if err := db.QueryRow(ctx, `SELECT plan_id::text,course_id::text FROM day_plan_patients WHERE schedule_date='2099-06-01' AND patient_number=54`).Scan(&planID, &courseID); err != nil {
		t.Fatal(err)
	}
	for index, procedureID := range []string{"additional-kept", "additional-remaining"} {
		if _, err := db.Exec(ctx, `INSERT INTO day_plan_items(course_id,schedule_date,patient_number,procedure_id,position,session_count)
			VALUES($1,'2099-06-01',54,$2,$3,1)`, courseID, procedureID, index); err != nil {
			t.Fatal(err)
		}
	}
	created := courseSessionRequest(t, api, addCourseSessionRequest{
		PlanID: planID, CourseID: courseID, PlanDate: "2099-06-01", PatientNumber: 54, ProcedureID: "additional-kept",
		Title: "Дополнительный массаж", StartAt: "2099-06-08T10:00", EndAt: "2099-06-08T10:30", Color: "teal", Room: "101", IsAdditional: true,
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create additional course session: %d %s", created.Code, created.Body.String())
	}
	plan, err := loadDayPlanByID(ctx, db, planID)
	if err != nil || len(plan.Plans) != 1 {
		t.Fatalf("load plan before procedure removal: %+v err=%v", plan, err)
	}
	plan.Plans[0].ProcedureIDs = []string{"additional-remaining"}
	plan.Plans[0].ProcedureCounts = map[string]int{"additional-remaining": 1}
	plan.Plans[0].ProcedurePrerequisites = map[string]string{}
	plan.Plans[0].ProcedurePrerequisiteOverrides = map[string]*string{}
	plan.Plans[0].ProcedurePrerequisiteAlternatives = map[string][]string{}
	response := identityAPIRequest(t, api, http.MethodPut, "/v1/day-plans/"+planID, plan, api.saveDayPlan, planID)
	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("removing a procedure referenced by an active additional session must fail: %d %s", response.Code, response.Body.String())
	}
	var plannedItems, activeAdditional int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM day_plan_items WHERE course_id=$1`, courseID).Scan(&plannedItems); err != nil || plannedItems != 2 {
		t.Fatalf("rejected plan edit must retain both planned procedures: count=%d err=%v", plannedItems, err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM appointments WHERE source_course_id=$1 AND source_procedure_id='additional-kept' AND status='scheduled' AND is_additional`, courseID).Scan(&activeAdditional); err != nil || activeAdditional != 1 {
		t.Fatalf("rejected plan edit must retain the linked additional appointment: count=%d err=%v", activeAdditional, err)
	}
}

func TestAddHighSeverityCourseSessionKeepsCatalogPrerequisite(t *testing.T) {
	db := isolatedScheduleDatabase(t)
	api := &server{db: db}
	ctx := context.Background()
	for _, query := range []string{
		`INSERT INTO procedures(id,position,name,duration_minutes,preparation_minutes,is_relaxing,min_interval_days,default_weekly_count,default_session_count,room,is_optional)
		 VALUES('extra-prep',0,'Подготовка',20,0,true,1,7,1,'101',false)`,
		`INSERT INTO procedures(id,position,name,duration_minutes,preparation_minutes,is_relaxing,min_interval_days,default_weekly_count,default_session_count,room,default_prerequisite_id,is_optional)
		 VALUES('extra-target',1,'Основная процедура',30,10,false,1,7,1,'101','extra-prep',false)`,
		`INSERT INTO day_plans(schedule_date,revision) VALUES('2099-06-01',0)`,
		`INSERT INTO day_plan_patients(schedule_date,patient_number,severity,stay_days,arrival_date,discharge_date)
		 VALUES('2099-06-01',43,'high',5,'2099-06-01','2099-06-05')`,
	} {
		if _, err := db.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	prep := courseSessionRequest(t, api, addCourseSessionRequest{
		PlanDate: "2099-06-01", PatientNumber: 43, ProcedureID: "extra-prep",
		Title: "Подготовка", StartAt: "2099-06-01T09:00", EndAt: "2099-06-01T09:20", Color: "teal", Room: "101",
	})
	if prep.Code != http.StatusCreated {
		t.Fatalf("add prerequisite session: %d %s", prep.Code, prep.Body.String())
	}
	var prepRows int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM appointments WHERE source_plan_date='2099-06-01' AND patient_number=43 AND source_procedure_id='extra-prep' AND status='scheduled'`).Scan(&prepRows); err != nil {
		t.Fatal(err)
	}
	if prepRows != 1 {
		t.Fatalf("prerequisite session was not linked to the course: %d", prepRows)
	}
	var courseItems int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM day_plan_items WHERE schedule_date='2099-06-01' AND patient_number=43 AND procedure_id='extra-prep'`).Scan(&courseItems); err != nil {
		t.Fatal(err)
	}
	if courseItems != 1 {
		t.Fatalf("prerequisite procedure was not added to course: %d", courseItems)
	}
	target := courseSessionRequest(t, api, addCourseSessionRequest{
		PlanDate: "2099-06-01", PatientNumber: 43, ProcedureID: "extra-target",
		Title: "Пациент 43 · Основная процедура", StartAt: "2099-06-01T10:00", EndAt: "2099-06-01T10:40", Color: "teal", Room: "101",
	})
	if target.Code != http.StatusCreated {
		t.Fatalf("add target session with earlier prerequisite: %d %s", target.Code, target.Body.String())
	}
	var prerequisite string
	var prepCount, targetCount int
	if err := db.QueryRow(ctx, `SELECT prerequisite_procedure_id FROM day_plan_items WHERE schedule_date='2099-06-01' AND patient_number=43 AND procedure_id='extra-target'`).Scan(&prerequisite); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT session_count FROM day_plan_items WHERE schedule_date='2099-06-01' AND patient_number=43 AND procedure_id='extra-prep'`).Scan(&prepCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT session_count FROM day_plan_items WHERE schedule_date='2099-06-01' AND patient_number=43 AND procedure_id='extra-target'`).Scan(&targetCount); err != nil {
		t.Fatal(err)
	}
	if prerequisite != "extra-prep" || prepCount != 1 || targetCount != 1 {
		t.Fatalf("catalog prerequisite was not retained in course: prerequisite=%q prep=%d target=%d", prerequisite, prepCount, targetCount)
	}
}
