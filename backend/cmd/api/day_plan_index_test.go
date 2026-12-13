package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDayPlanAndCourseIndexesExposeOnlyTheActiveWorkspace(t *testing.T) {
	db := isolatedScheduleDatabase(t)
	ctx := context.Background()
	api := &server{db: db}
	active, err := loadActiveDayPlan(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	activeDate, ok := parseISODate(active.Date)
	if !ok {
		t.Fatalf("active workspace is missing its internal compatibility date: %+v", active)
	}
	for _, patient := range []struct {
		number    int
		arrival   string
		departure string
	}{
		{number: 1, arrival: "2099-02-01", departure: "2099-02-05"},
		{number: 3, arrival: "2099-02-03", departure: "2099-02-07"},
	} {
		if _, err := db.Exec(ctx, `INSERT INTO day_plan_patients(plan_id,schedule_date,patient_number,severity,stay_days,arrival_date,discharge_date)
			VALUES($1,$2,$3,'medium',5,$4,$5)`, active.PlanID, activeDate, patient.number, patient.arrival, patient.departure); err != nil {
			t.Fatal(err)
		}
	}
	var inactivePlanID string
	if err := db.QueryRow(ctx, `INSERT INTO day_plans(schedule_date,name) VALUES('2099-01-02','Inactive legacy plan') RETURNING plan_id::text`).Scan(&inactivePlanID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO day_plan_patients(plan_id,schedule_date,patient_number,severity,stay_days,arrival_date,discharge_date)
		VALUES($1,'2099-01-02',1,'low',3,'2099-03-01','2099-03-03')`, inactivePlanID); err != nil {
		t.Fatal(err)
	}
	var courseID string
	if err := db.QueryRow(ctx, `SELECT course_id::text FROM day_plan_patients WHERE plan_id=$1 AND patient_number=1`, active.PlanID).Scan(&courseID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO appointments(id,title,start_at,end_at,color,status,patient_number,source_plan_date,source_plan_id,source_course_id)
		VALUES('active-index-appointment','Active course','2099-02-01 09:00','2099-02-01 09:30','blue','scheduled',1,$1,$2,$3)`, activeDate, active.PlanID, courseID); err != nil {
		t.Fatal(err)
	}

	indexResponse := httptest.NewRecorder()
	api.routes().ServeHTTP(indexResponse, httptest.NewRequest(http.MethodGet, "/v1/day-plans/index", nil))
	if indexResponse.Code != http.StatusOK {
		t.Fatalf("plan index status %d: %s", indexResponse.Code, indexResponse.Body.String())
	}
	var index []dayPlanSummary
	if err := json.Unmarshal(indexResponse.Body.Bytes(), &index); err != nil {
		t.Fatal(err)
	}
	if len(index) != 1 || index[0].PlanID != active.PlanID || len(index[0].PatientNumbers) != 2 ||
		index[0].PatientNumbers[0] != 1 || index[0].PatientNumbers[1] != 3 ||
		index[0].ArrivalDate != "2099-02-01" || index[0].DepartureDate != "2099-02-07" || index[0].ScheduledCount != 1 {
		t.Fatalf("plan index must expose only the active workspace: %+v", index)
	}

	coursesResponse := httptest.NewRecorder()
	api.routes().ServeHTTP(coursesResponse, httptest.NewRequest(http.MethodGet, "/v1/day-plans/courses", nil))
	if coursesResponse.Code != http.StatusOK {
		t.Fatalf("course index status %d: %s", coursesResponse.Code, coursesResponse.Body.String())
	}
	var courses []patientCourseSummary
	if err := json.Unmarshal(coursesResponse.Body.Bytes(), &courses); err != nil {
		t.Fatal(err)
	}
	if len(courses) != 2 || courses[0].PlanID != active.PlanID || courses[1].PlanID != active.PlanID ||
		courses[0].CourseID == "" || courses[1].CourseID == "" || courses[0].CourseID == courses[1].CourseID {
		t.Fatalf("calendar course lookup must return only stable UUID courses from the active workspace: %+v", courses)
	}
}
