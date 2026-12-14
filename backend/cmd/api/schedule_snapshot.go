package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

type scheduleSnapshotAppointment struct {
	Appointment appointment `json:"appointment"`
	UpdatedAt   time.Time   `json:"updatedAt"`
}

// scheduleSnapshotToken binds a preview to every input that can change the
// resulting schedule: the selected plan revision, catalog, settings, absences
// and all calendar rows in the occupancy horizon. Apply must present the same
// token, otherwise the preview is stale and no appointment is changed.
func scheduleSnapshotToken(
	ctx context.Context,
	tx pgx.Tx,
	plan dayPlan,
	operation string,
	legacyDateIsUnique bool,
	planAppointments []appointment,
	preserveAppointmentIDs []string,
	windowStart, windowEnd time.Time,
	procedures map[string]procedure,
	configuration settings,
	absences map[int]map[string]bool,
) (string, error) {
	rows, err := tx.Query(ctx, `SELECT id,title,
		to_char(start_at,'YYYY-MM-DD"T"HH24:MI'),to_char(end_at,'YYYY-MM-DD"T"HH24:MI'),
		description,color,status,generated_by_planner,manually_modified,patient_number,
		COALESCE(source_procedure_id,''),COALESCE(to_char(source_plan_date,'YYYY-MM-DD'),''),
		COALESCE(source_plan_id::text,''),COALESCE(source_course_id::text,''),room,is_optional,is_additional,updated_at
		FROM appointments WHERE start_at >= $1 AND start_at < $2 ORDER BY id`,
		windowStart.AddDate(0, 0, -365), windowEnd)
	if err != nil {
		return "", fmt.Errorf("load calendar snapshot: %w", err)
	}
	appointments := make([]scheduleSnapshotAppointment, 0)
	for rows.Next() {
		var item scheduleSnapshotAppointment
		if err := rows.Scan(
			&item.Appointment.ID, &item.Appointment.Title,
			&item.Appointment.StartAt, &item.Appointment.EndAt,
			&item.Appointment.Description, &item.Appointment.Color,
			&item.Appointment.Status, &item.Appointment.GeneratedByPlanner,
			&item.Appointment.ManuallyModified, &item.Appointment.PatientNumber,
			&item.Appointment.ProcedureID, &item.Appointment.SourcePlanDate,
			&item.Appointment.SourcePlanID, &item.Appointment.SourceCourseID,
			&item.Appointment.Room, &item.Appointment.Optional, &item.Appointment.IsAdditional, &item.UpdatedAt,
		); err != nil {
			rows.Close()
			return "", fmt.Errorf("read calendar snapshot: %w", err)
		}
		appointments = append(appointments, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return "", fmt.Errorf("read calendar snapshot: %w", err)
	}
	rows.Close()

	input := struct {
		Plan                   dayPlan                       `json:"plan"`
		Operation              string                        `json:"operation"`
		LegacyDateIsUnique     bool                          `json:"legacyDateIsUnique"`
		PlanAppointments       []appointment                 `json:"planAppointments"`
		PreserveAppointmentIDs []string                      `json:"preserveAppointmentIds"`
		WindowStart            string                        `json:"windowStart"`
		WindowEnd              string                        `json:"windowEnd"`
		Appointments           []scheduleSnapshotAppointment `json:"appointments"`
		Procedures             map[string]procedure          `json:"procedures"`
		Settings               settings                      `json:"settings"`
		Absences               map[int]map[string]bool       `json:"absences"`
	}{
		Plan: plan, Operation: operation, LegacyDateIsUnique: legacyDateIsUnique,
		PlanAppointments: planAppointments, PreserveAppointmentIDs: preserveAppointmentIDs,
		WindowStart:  windowStart.Format("2006-01-02"),
		WindowEnd:    windowEnd.Format("2006-01-02"),
		Appointments: appointments, Procedures: procedures,
		Settings: configuration, Absences: absences,
	}
	encoded, err := json.Marshal(input)
	if err != nil {
		return "", fmt.Errorf("encode schedule snapshot: %w", err)
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

// planAppointmentScope only falls back to source_plan_date when that date
// uniquely identifies a plan. A legacy row on an ambiguous date must remain
// unrelated to every plan until it receives an explicit UUID.
func planAppointmentScope(alias string, legacyDateIsUnique bool) string {
	prefix := ""
	if alias != "" {
		prefix = alias + "."
	}
	scope := fmt.Sprintf(`%[1]ssource_plan_id=$1 OR EXISTS (
		SELECT 1 FROM day_plan_patients course_scope
		WHERE course_scope.plan_id=$1 AND course_scope.course_id=%[1]ssource_course_id
	)`, prefix)
	if legacyDateIsUnique {
		scope += fmt.Sprintf(` OR (%[1]ssource_plan_id IS NULL AND %[1]ssource_course_id IS NULL AND %[1]ssource_plan_date=$2)`, prefix)
	}
	return "(" + scope + ")"
}

func planDateHasSinglePlan(ctx context.Context, tx pgx.Tx, date time.Time) (bool, error) {
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM day_plans WHERE schedule_date=$1`, date).Scan(&count); err != nil {
		return false, err
	}
	return count == 1, nil
}

func loadPlanAppointments(ctx context.Context, tx pgx.Tx, planID string, date time.Time, legacyDateIsUnique bool) ([]appointment, error) {
	scope := planAppointmentScope("appointments", legacyDateIsUnique)
	args := []any{planID}
	if legacyDateIsUnique {
		args = append(args, date)
	}
	rows, err := tx.Query(ctx, `SELECT id,title,
		to_char(start_at,'YYYY-MM-DD"T"HH24:MI'),to_char(end_at,'YYYY-MM-DD"T"HH24:MI'),
		description,color,status,generated_by_planner,manually_modified,patient_number,
		COALESCE(source_procedure_id,''),COALESCE(to_char(source_plan_date,'YYYY-MM-DD'),''),
			COALESCE(source_plan_id::text,''),COALESCE(source_course_id::text,''),room,is_optional,is_additional
		FROM appointments WHERE `+scope+` ORDER BY start_at,id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]appointment, 0)
	for rows.Next() {
		var item appointment
		if err := rows.Scan(&item.ID, &item.Title, &item.StartAt, &item.EndAt,
			&item.Description, &item.Color, &item.Status, &item.GeneratedByPlanner,
			&item.ManuallyModified, &item.PatientNumber, &item.ProcedureID,
			&item.SourcePlanDate, &item.SourcePlanID, &item.SourceCourseID,
			&item.Room, &item.Optional, &item.IsAdditional); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
