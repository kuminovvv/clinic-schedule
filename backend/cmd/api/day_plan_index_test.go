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
		severity  string
		arrival   string
		departure string
	}{
		{number: 1, severity: "high", arrival: "2099-02-01", departure: "2099-02-05"},
		{number: 3, severity: "medium", arrival: "2099-02-03", departure: "2099-02-07"},
	} {
		if _, err := db.Exec(ctx, `INSERT INTO day_plan_patients(plan_id,schedule_date,patient_number,severity,stay_days,arrival_date,discharge_date)
			VALUES($1,$2,$3,$4,5,$5,$6)`, active.PlanID, activeDate, patient.number, patient.severity, patient.arrival, patient.departure); err != nil {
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
	if _, err := db.Exec(ctx, `INSERT INTO procedures(id,name,duration_minutes,preparation_minutes,is_relaxing,min_interval_days,default_weekly_count,default_session_count,is_optional)
		 VALUES('index-relax','Relax',30,0,true,1,7,2,false),
	       ('index-relax-alt','Relax alternative',30,0,true,1,7,2,false),
	       ('index-target','Target',30,0,false,2,3,1,false),
	       ('index-target-alt','Target alternative',30,0,false,2,3,1,false)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO day_plan_items(course_id,schedule_date,patient_number,procedure_id,position,session_count,prerequisite_procedure_id,prerequisite_override_set,prerequisite_override_id,prerequisite_alternative_ids)
		 VALUES
		 ($1,$2,1,'index-relax',0,2,NULL,false,NULL,'{}'),
		 ($1,$2,1,'index-relax-alt',1,1,NULL,false,NULL,'{}'),
		 ($1,$2,1,'index-target',2,1,'index-relax',true,'index-relax','{}'),
		 ($1,$2,1,'index-target-alt',3,1,NULL,false,NULL,ARRAY['index-relax','index-relax-alt'])`, courseID, activeDate); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO appointments(id,title,start_at,end_at,color,status,patient_number,source_plan_date,source_plan_id,source_course_id,source_procedure_id)
		VALUES('active-index-appointment','Active course','2099-02-01 09:00','2099-02-01 09:30','blue','scheduled',1,$1,$2,$3,'index-relax'),
		('active-index-late','Active course later','2099-02-20 09:00','2099-02-20 09:30','blue','scheduled',1,$1,$2,$3,'index-relax')`, activeDate, active.PlanID, courseID); err != nil {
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
		index[0].ArrivalDate != "2099-02-01" || index[0].DepartureDate != "2099-02-07" || index[0].ScheduledCount != 2 {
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
	var detailedCourse *patientCourseSummary
	for index := range courses {
		if courses[index].PatientNumber == 1 {
			detailedCourse = &courses[index]
		}
	}
	if detailedCourse == nil || detailedCourse.StayDays != 5 || detailedCourse.ProcedureCounts["index-relax"] != 2 ||
		detailedCourse.ProcedureCounts["index-target"] != 1 || detailedCourse.ProcedureCounts["index-target-alt"] != 1 || detailedCourse.ProcedurePrerequisites["index-target"] != "index-relax" ||
		detailedCourse.ProcedurePrerequisiteOverrides["index-target"] == nil || *detailedCourse.ProcedurePrerequisiteOverrides["index-target"] != "index-relax" ||
		len(detailedCourse.ProcedurePrerequisiteAlternatives["index-target-alt"]) != 2 {
		t.Fatalf("availability course summary must expose the complete set of manual scheduling rules: %+v", detailedCourse)
	}

	historyResponse := httptest.NewRecorder()
	api.routes().ServeHTTP(historyResponse, httptest.NewRequest(http.MethodGet,
		"/v1/appointments?planId="+active.PlanID+"&courseId="+courseID, nil))
	if historyResponse.Code != http.StatusOK {
		t.Fatalf("course appointment history status %d: %s", historyResponse.Code, historyResponse.Body.String())
	}
	var history []appointment
	if err := json.Unmarshal(historyResponse.Body.Bytes(), &history); err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 || history[0].ID != "active-index-appointment" || history[1].ID != "active-index-late" {
		t.Fatalf("course appointment history must include all dates for exactly one admission: %+v", history)
	}
}
