package main

import (
	"encoding/json"
	"net/http"
)

type dayPlanSummary struct {
	PlanID         string  `json:"planId"`
	Name           string  `json:"name"`
	Date           string  `json:"date"`
	CreatedAt      string  `json:"createdAt,omitempty"`
	PatientNumbers []int32 `json:"patientNumbers"`
	ArrivalDate    string  `json:"arrivalDate"`
	DepartureDate  string  `json:"departureDate"`
	ScheduledCount int     `json:"scheduledCount"`
}

func (s *server) listDayPlans(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.Query(r.Context(), `
		SELECT d.plan_id::text,d.name,to_char(d.schedule_date,'YYYY-MM-DD'),
		       COALESCE(to_char(d.created_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"'),''),
		       COALESCE(array_agg(p.patient_number ORDER BY p.patient_number)
		           FILTER (WHERE p.patient_number IS NOT NULL), '{}'),
		       COALESCE(to_char(min(p.arrival_date),'YYYY-MM-DD'),''),
		       COALESCE(to_char(max(p.discharge_date),'YYYY-MM-DD'),''),
		       (SELECT count(*) FROM appointments a
		        WHERE a.source_plan_id=d.plan_id AND a.status='scheduled')
		FROM day_plans d
		LEFT JOIN day_plan_patients p ON p.plan_id=d.plan_id
		WHERE d.is_active=TRUE
		GROUP BY d.plan_id,d.name,d.schedule_date,d.created_at,d.updated_at
		ORDER BY d.created_at DESC NULLS LAST,d.updated_at DESC,d.schedule_date DESC,d.plan_id`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load patient plan index")
		return
	}
	defer rows.Close()
	items := []dayPlanSummary{}
	for rows.Next() {
		var item dayPlanSummary
		if err := rows.Scan(&item.PlanID, &item.Name, &item.Date, &item.CreatedAt, &item.PatientNumbers, &item.ArrivalDate, &item.DepartureDate, &item.ScheduledCount); err != nil {
			writeError(w, http.StatusInternalServerError, "could not load patient plan index")
			return
		}
		items = append(items, item)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not load patient plan index")
		return
	}
	writeJSON(w, http.StatusOK, items)
}

type patientCourseSummary struct {
	PlanID                            string              `json:"planId"`
	CourseID                          string              `json:"courseId"`
	PlanName                          string              `json:"planName"`
	PlanDate                          string              `json:"planDate"`
	CreatedAt                         string              `json:"createdAt,omitempty"`
	PatientNumber                     int                 `json:"patientNumber"`
	ArrivalDate                       string              `json:"arrivalDate"`
	DepartureDate                     string              `json:"departureDate"`
	Severity                          string              `json:"severity"`
	ProcedureIDs                      []string            `json:"procedureIds"`
	StayDays                          int                 `json:"stayDays"`
	ProcedureCounts                   map[string]int      `json:"procedureCounts"`
	ProcedurePrerequisites            map[string]string   `json:"procedurePrerequisites,omitempty"`
	ProcedurePrerequisiteOverrides    map[string]*string  `json:"procedurePrerequisiteOverrides,omitempty"`
	ProcedurePrerequisiteAlternatives map[string][]string `json:"procedurePrerequisiteAlternatives,omitempty"`
}

// listPatientCourses returns one option per patient admission. A patient
// number alone is not a stable course reference because it may be reused.
func (s *server) listPatientCourses(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.Query(r.Context(), `
		SELECT p.plan_id::text,p.course_id::text,d.name,to_char(p.schedule_date,'YYYY-MM-DD'),
		       COALESCE(to_char(d.created_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"'),''),p.patient_number,
		       COALESCE(to_char(p.arrival_date,'YYYY-MM-DD'),to_char(p.schedule_date,'YYYY-MM-DD')),
		       COALESCE(to_char(p.discharge_date,'YYYY-MM-DD'),to_char(p.schedule_date + p.stay_days - 1,'YYYY-MM-DD')),
		       severity,p.stay_days,
		       COALESCE((SELECT array_agg(i.procedure_id ORDER BY i.position) FROM day_plan_items i WHERE i.course_id=p.course_id), '{}'),
		       COALESCE((SELECT jsonb_object_agg(i.procedure_id,i.session_count) FROM day_plan_items i WHERE i.course_id=p.course_id), '{}'::jsonb),
		       COALESCE((SELECT jsonb_object_agg(i.procedure_id,i.prerequisite_procedure_id) FROM day_plan_items i WHERE i.course_id=p.course_id AND i.prerequisite_procedure_id IS NOT NULL), '{}'::jsonb),
		       COALESCE((SELECT jsonb_object_agg(i.procedure_id,to_jsonb(i.prerequisite_override_id)) FROM day_plan_items i WHERE i.course_id=p.course_id AND i.prerequisite_override_set), '{}'::jsonb),
		       COALESCE((SELECT jsonb_object_agg(i.procedure_id,i.prerequisite_alternative_ids) FROM day_plan_items i WHERE i.course_id=p.course_id AND cardinality(i.prerequisite_alternative_ids)>0), '{}'::jsonb)
		FROM day_plan_patients p JOIN day_plans d ON d.plan_id=p.plan_id
		WHERE d.is_active=TRUE
		ORDER BY p.arrival_date DESC NULLS LAST,d.created_at DESC NULLS LAST,p.schedule_date DESC,p.patient_number`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load patient courses")
		return
	}
	defer rows.Close()
	items := []patientCourseSummary{}
	for rows.Next() {
		var item patientCourseSummary
		var countsJSON, prerequisitesJSON, overridesJSON, alternativesJSON []byte
		if err := rows.Scan(&item.PlanID, &item.CourseID, &item.PlanName, &item.PlanDate, &item.CreatedAt, &item.PatientNumber, &item.ArrivalDate, &item.DepartureDate, &item.Severity, &item.StayDays, &item.ProcedureIDs, &countsJSON, &prerequisitesJSON, &overridesJSON, &alternativesJSON); err != nil {
			writeError(w, http.StatusInternalServerError, "could not load patient courses")
			return
		}
		if err := json.Unmarshal(countsJSON, &item.ProcedureCounts); err != nil {
			writeError(w, http.StatusInternalServerError, "could not decode patient course procedure counts")
			return
		}
		if err := json.Unmarshal(prerequisitesJSON, &item.ProcedurePrerequisites); err != nil {
			writeError(w, http.StatusInternalServerError, "could not decode patient course prerequisites")
			return
		}
		if err := json.Unmarshal(overridesJSON, &item.ProcedurePrerequisiteOverrides); err != nil {
			writeError(w, http.StatusInternalServerError, "could not decode patient course prerequisite overrides")
			return
		}
		if err := json.Unmarshal(alternativesJSON, &item.ProcedurePrerequisiteAlternatives); err != nil {
			writeError(w, http.StatusInternalServerError, "could not decode patient course prerequisite alternatives")
			return
		}
		if item.ProcedureCounts == nil {
			item.ProcedureCounts = map[string]int{}
		}
		items = append(items, item)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not load patient courses")
		return
	}
	writeJSON(w, http.StatusOK, items)
}
