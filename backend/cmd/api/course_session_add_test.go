package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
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
