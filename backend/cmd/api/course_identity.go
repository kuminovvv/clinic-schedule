package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

var errAmbiguousPlanDate = errors.New("more than one treatment plan uses this date; select a plan by ID")

type planReader interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func planIDForDate(ctx context.Context, db planReader, date string) (string, error) {
	rows, err := db.Query(ctx, `SELECT plan_id::text FROM day_plans WHERE schedule_date=$1 ORDER BY created_at DESC NULLS LAST, plan_id LIMIT 2`, date)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	ids := make([]string, 0, 2)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return "", err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if len(ids) > 1 {
		return "", errAmbiguousPlanDate
	}
	if len(ids) == 0 {
		return "", pgx.ErrNoRows
	}
	return ids[0], nil
}

func loadDayPlanByID(ctx context.Context, db planReader, planID string) (dayPlan, error) {
	plan := dayPlan{PlanID: planID, Plans: []patientPlan{}}
	err := db.QueryRow(ctx, `SELECT plan_id::text, name, COALESCE(to_char(created_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS"Z"'),''),
		to_char(schedule_date,'YYYY-MM-DD'), revision, selected_patient_number
		FROM day_plans WHERE plan_id=$1`, planID).Scan(&plan.PlanID, &plan.Name, &plan.CreatedAt, &plan.Date, &plan.Revision, &plan.SelectedPatientNumber)
	if err != nil {
		return plan, err
	}
	rows, err := db.Query(ctx, `SELECT p.course_id::text,p.patient_number,p.severity,p.stay_days,
		COALESCE(to_char(p.arrival_date,'YYYY-MM-DD'),to_char(p.schedule_date,'YYYY-MM-DD')),
		COALESCE(to_char(p.discharge_date,'YYYY-MM-DD'),to_char(p.schedule_date + p.stay_days - 1,'YYYY-MM-DD')),
		i.procedure_id,i.session_count,i.prerequisite_procedure_id,i.prerequisite_override_set,i.prerequisite_override_id,i.prerequisite_alternative_ids
		FROM day_plan_patients p
		LEFT JOIN day_plan_items i ON i.course_id=p.course_id
		WHERE p.plan_id=$1 ORDER BY p.patient_number,i.position`, planID)
	if err != nil {
		return plan, err
	}
	defer rows.Close()
	byPatient := map[int]int{}
	for rows.Next() {
		var courseID string
		var patientNumber int
		var severity string
		var stayDays int
		var arrivalDate, departureDate string
		var procedureID *string
		var sessionCount *int
		var prerequisiteID *string
		var overrideSet *bool
		var overrideID *string
		var alternatives []string
		if err := rows.Scan(&courseID, &patientNumber, &severity, &stayDays, &arrivalDate, &departureDate, &procedureID, &sessionCount, &prerequisiteID, &overrideSet, &overrideID, &alternatives); err != nil {
			return plan, err
		}
		index, exists := byPatient[patientNumber]
		if !exists {
			index = len(plan.Plans)
			byPatient[patientNumber] = index
			plan.Plans = append(plan.Plans, patientPlan{
				CourseID: courseID, PatientNumber: patientNumber, Severity: severity, StayDays: stayDays,
				ArrivalDate: arrivalDate, DepartureDate: departureDate, CourseKey: planID,
				ProcedureIDs: []string{}, ProcedureCounts: map[string]int{},
				ProcedurePrerequisites: map[string]string{}, ProcedurePrerequisiteOverrides: map[string]*string{},
				ProcedurePrerequisiteAlternatives: map[string][]string{},
			})
		}
		if procedureID != nil {
			patient := &plan.Plans[index]
			patient.ProcedureIDs = append(patient.ProcedureIDs, *procedureID)
			patient.ProcedureCounts[*procedureID] = *sessionCount
			if prerequisiteID != nil {
				patient.ProcedurePrerequisites[*procedureID] = *prerequisiteID
			}
			if overrideSet != nil && *overrideSet {
				patient.ProcedurePrerequisiteOverrides[*procedureID] = overrideID
			}
			if len(alternatives) > 0 {
				patient.ProcedurePrerequisiteAlternatives[*procedureID] = alternatives
			}
		}
	}
	return plan, rows.Err()
}

type createDayPlanRequest struct {
	Date string `json:"date"`
	Name string `json:"name"`
}

func (s *server) createDayPlan(w http.ResponseWriter, r *http.Request) {
	var input createDayPlanRequest
	if !decode(w, r, &input) {
		return
	}
	if _, ok := parseISODate(input.Date); !ok {
		writeError(w, http.StatusBadRequest, "date must be YYYY-MM-DD")
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" {
		writeError(w, http.StatusBadRequest, "plan name is required")
		return
	}
	if len([]rune(input.Name)) > 160 {
		writeError(w, http.StatusBadRequest, "plan name is too long")
		return
	}
	ctx := r.Context()
	tx, err := s.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start treatment plan transaction")
		return
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext('clinic-schedule-room-appointments'))"); err != nil {
		writeError(w, http.StatusInternalServerError, "could not lock schedule changes")
		return
	}
	var planID string
	err = tx.QueryRow(ctx, `INSERT INTO day_plans(schedule_date,revision,selected_patient_number,name)
		VALUES($1,0,NULL,$2) RETURNING plan_id::text`, input.Date, input.Name).Scan(&planID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create treatment plan")
		return
	}
	if err = tx.Commit(ctx); err != nil {
		writeError(w, http.StatusConflict, "treatment plan changed concurrently; retry creation")
		return
	}
	plan, err := loadDayPlanByID(ctx, s.db, planID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the created treatment plan")
		return
	}
	writeJSON(w, http.StatusCreated, plan)
}

func (s *server) getDayPlanByID(w http.ResponseWriter, r *http.Request) {
	planID := strings.TrimSpace(r.PathValue("id"))
	if planID == "" {
		writeError(w, http.StatusBadRequest, "plan ID is required")
		return
	}
	plan, err := loadDayPlanByID(r.Context(), s.db, planID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "treatment plan was not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("could not load treatment plan: %v", err))
		return
	}
	writeJSON(w, http.StatusOK, plan)
}
