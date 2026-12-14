package main

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type addCourseSessionRequest struct {
	PlanID        string `json:"planId"`
	CourseID      string `json:"courseId"`
	PlanDate      string `json:"planDate"`
	PatientNumber int    `json:"patientNumber"`
	ProcedureID   string `json:"procedureId"`
	Title         string `json:"title"`
	StartAt       string `json:"startAt"`
	EndAt         string `json:"endAt"`
	Description   string `json:"description"`
	Color         string `json:"color"`
	Room          string `json:"room"`
	IsAdditional  bool   `json:"isAdditional,omitempty"`
}

func (s *server) addCourseSession(w http.ResponseWriter, r *http.Request) {
	var input addCourseSessionRequest
	if !decode(w, r, &input) {
		return
	}
	// Calendar timestamps are local wall-clock values stored in TIMESTAMP
	// WITHOUT TIME ZONE. Match saveAppointment's UTC-neutral parsing so the
	// candidate compares consistently with values read back from PostgreSQL.
	start, startErr := time.Parse("2006-01-02T15:04", input.StartAt)
	end, endErr := time.Parse("2006-01-02T15:04", input.EndAt)
	if input.PatientNumber < 1 || strings.TrimSpace(input.ProcedureID) == "" || startErr != nil || endErr != nil || !end.After(start) || !validRoom(input.Room) {
		writeError(w, http.StatusBadRequest, "invalid patient course procedure session")
		return
	}
	if input.PlanDate != "" {
		if _, ok := parseISODate(input.PlanDate); !ok {
			writeError(w, http.StatusBadRequest, "planDate must be YYYY-MM-DD")
			return
		}
	}
	if input.Color == "" {
		input.Color = "blue"
	}
	id, err := randomID()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create course session")
		return
	}
	item := appointment{
		ID: id, Title: strings.TrimSpace(input.Title), StartAt: input.StartAt, EndAt: input.EndAt,
		Description: strings.TrimSpace(input.Description), Color: input.Color, Status: "scheduled",
		GeneratedByPlanner: true, ManuallyModified: true, PatientNumber: &input.PatientNumber,
		ProcedureID: strings.TrimSpace(input.ProcedureID), Room: strings.TrimSpace(input.Room),
		IsAdditional: input.IsAdditional,
	}
	if !validAppointment(item) {
		writeError(w, http.StatusBadRequest, "invalid course session details")
		return
	}
	if start.Format("2006-01-02") != input.StartAt[:10] || end.Format("2006-01-02") != input.EndAt[:10] {
		writeError(w, http.StatusBadRequest, "invalid course session date")
		return
	}

	ctx := r.Context()
	tx, cleanup, err := beginScheduleWriteTx(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not add course session")
		return
	}
	defer cleanup()
	if input.PlanID == "" {
		if input.PlanDate == "" {
			writeError(w, http.StatusBadRequest, "planId is required")
			return
		}
		resolved, resolveErr := planIDForDate(ctx, tx, input.PlanDate)
		if errors.Is(resolveErr, errAmbiguousPlanDate) {
			writeError(w, http.StatusConflict, resolveErr.Error())
			return
		}
		if errors.Is(resolveErr, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "patient course was not found")
			return
		}
		if resolveErr != nil {
			writeError(w, http.StatusInternalServerError, "could not resolve patient course")
			return
		}
		input.PlanID = resolved
	}
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", input.PlanID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not lock patient course")
		return
	}
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", input.StartAt[:10]); err != nil {
		writeError(w, http.StatusInternalServerError, "could not lock appointment day")
		return
	}
	var revision int
	var planDate string
	if err := tx.QueryRow(ctx, `SELECT revision,to_char(schedule_date,'YYYY-MM-DD')
		FROM day_plans WHERE plan_id=$1 FOR UPDATE`, input.PlanID).Scan(&revision, &planDate); err != nil {
		if err == pgx.ErrNoRows {
			writeError(w, http.StatusNotFound, "patient course was not found")
		} else {
			writeError(w, http.StatusInternalServerError, "could not load patient course")
		}
		return
	}
	if input.PlanDate != "" && input.PlanDate != planDate {
		writeError(w, http.StatusConflict, "planDate does not match planId")
		return
	}
	input.PlanDate = planDate
	item.SourcePlanDate = planDate
	item.SourcePlanID = input.PlanID
	plan, err := loadDayPlanByID(ctx, tx, input.PlanID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load patient course")
		return
	}
	patientIndex := -1
	for index := range plan.Plans {
		if plan.Plans[index].PatientNumber == input.PatientNumber &&
			(input.CourseID == "" || plan.Plans[index].CourseID == input.CourseID) {
			patientIndex = index
			break
		}
	}
	if patientIndex < 0 {
		writeError(w, http.StatusNotFound, "patient is not part of the selected course")
		return
	}
	patient := &plan.Plans[patientIndex]
	if patient.CourseID == "" {
		writeError(w, http.StatusConflict, "selected patient course has no stable identity")
		return
	}
	if input.CourseID != "" && input.CourseID != patient.CourseID {
		writeError(w, http.StatusNotFound, "patient course does not belong to the selected plan")
		return
	}
	input.CourseID = patient.CourseID
	item.SourceCourseID = patient.CourseID
	outsideTreatmentPeriod := input.StartAt[:10] < patient.ArrivalDate || input.StartAt[:10] > patient.DepartureDate
	if outsideTreatmentPeriod && !input.IsAdditional {
		writeError(w, http.StatusUnprocessableEntity, "procedure session is outside the patient's treatment period")
		return
	}
	if input.IsAdditional && !outsideTreatmentPeriod {
		writeError(w, http.StatusBadRequest, "additional course sessions must be outside the patient's treatment period")
		return
	}
	var absent bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM patient_absences
		WHERE course_id=$1 AND $2::date BETWEEN from_date AND to_date)`,
		input.CourseID, input.StartAt[:10]).Scan(&absent); err != nil {
		writeError(w, http.StatusInternalServerError, "could not check patient absence")
		return
	}
	if absent {
		writeError(w, http.StatusUnprocessableEntity, "patient is absent on this date")
		return
	}

	var selected procedure
	if err := tx.QueryRow(ctx, `SELECT id,name,duration_minutes,preparation_minutes,is_relaxing,
		min_interval_days,default_weekly_count,default_session_count,room,
		COALESCE(default_prerequisite_id,''),is_optional
		FROM procedures WHERE id=$1 FOR SHARE`, item.ProcedureID).Scan(
		&selected.ID, &selected.Name, &selected.DurationMinutes, &selected.PreparationMinutes,
		&selected.IsRelaxing, &selected.MinIntervalDays, &selected.DefaultWeeklyCount,
		&selected.DefaultSessionCount, &selected.Room, &selected.DefaultPrerequisiteID, &selected.IsOptional); err != nil {
		if err == pgx.ErrNoRows {
			writeError(w, http.StatusConflict, "procedure was removed from catalog")
		} else {
			writeError(w, http.StatusInternalServerError, "could not load procedure")
		}
		return
	}
	if end.Sub(start) != time.Duration(selected.DurationMinutes+selected.PreparationMinutes)*time.Minute {
		writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("procedure duration must be %d minutes including preparation", selected.DurationMinutes+selected.PreparationMinutes))
		return
	}
	if selected.Room != "" {
		if item.Room == "" {
			item.Room = selected.Room
		} else if !sameRoom(item.Room, selected.Room) {
			writeError(w, http.StatusUnprocessableEntity, "procedure must use its assigned room: "+selected.Room)
			return
		}
	}
	item.Room = strings.TrimSpace(item.Room)
	item.Optional = selected.IsOptional

	configuration, err := loadSettings(ctx, tx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load calendar settings")
		return
	}
	if !configuration.allowsAppointment(start, end) {
		writeError(w, http.StatusUnprocessableEntity, "procedure session is outside organization hours or overlaps a break")
		return
	}
	if err := validateManualCourseGrid(ctx, tx, configuration, item, start); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	var occupied bool
	scopePredicate := appointmentCourseScopePredicate("a", 5, 6, 7)
	occupiedQuery := `SELECT EXISTS(SELECT 1 FROM appointments a
			WHERE a.id<>$1 AND a.status<>'cancelled' AND a.start_at<$3 AND a.end_at>$2
			AND (a.patient_number IS NULL
				OR (a.patient_number=$4 AND ` + scopePredicate + `)
				OR ($8::text<>'' AND lower(btrim(a.room))=lower(btrim($8)))))`
	if err := tx.QueryRow(ctx, occupiedQuery,
		item.ID, start, end, input.PatientNumber, input.CourseID, input.PlanID, planDate, item.Room).Scan(&occupied); err != nil {
		writeError(w, http.StatusInternalServerError, "could not check appointment availability")
		return
	}
	if occupied {
		writeError(w, http.StatusConflict, "this time is already occupied for the patient or selected room")
		return
	}

	procedureIndex := -1
	for index, id := range patient.ProcedureIDs {
		if id == selected.ID {
			procedureIndex = index
			break
		}
	}
	if patient.ProcedureCounts == nil {
		patient.ProcedureCounts = map[string]int{}
	}
	if patient.ProcedurePrerequisites == nil {
		patient.ProcedurePrerequisites = map[string]string{}
	}
	if patient.ProcedurePrerequisiteOverrides == nil {
		patient.ProcedurePrerequisiteOverrides = map[string]*string{}
	}
	if patient.ProcedurePrerequisiteAlternatives == nil {
		patient.ProcedurePrerequisiteAlternatives = map[string][]string{}
	}
	changedCourseItems := map[string]bool{}
	if input.IsAdditional {
		if procedureIndex < 0 {
			writeError(w, http.StatusUnprocessableEntity, "an additional session outside the treatment period must use a procedure already included in the course")
			return
		}
	} else {
		changedCourseItems[selected.ID] = true
		if procedureIndex < 0 {
			patient.ProcedureIDs = append(patient.ProcedureIDs, selected.ID)
			procedureIndex = len(patient.ProcedureIDs) - 1
			patient.ProcedureCounts[selected.ID] = 0
		}
		patient.ProcedureCounts[selected.ID]++
		if patient.ProcedureCounts[selected.ID] > patient.StayDays || patient.ProcedureCounts[selected.ID] > 365 {
			writeError(w, http.StatusUnprocessableEntity, "the number of sessions cannot exceed the patient's treatment days")
			return
		}
	}

	// A newly assigned high-severity procedure inherits its catalog prerequisite.
	// The prerequisite course item is added together with the target; the actual
	// earlier session must already exist or the whole transaction is rejected.
	if !input.IsAdditional && patient.Severity == "high" && !selected.IsRelaxing && !selected.IsOptional {
		_, hasOverride := patient.ProcedurePrerequisiteOverrides[selected.ID]
		_, hasAlternatives := patient.ProcedurePrerequisiteAlternatives[selected.ID]
		if !hasOverride && !hasAlternatives && selected.DefaultPrerequisiteID != "" {
			patient.ProcedurePrerequisites[selected.ID] = selected.DefaultPrerequisiteID
			var relaxing bool
			var optional bool
			var defaultCount int
			if err := tx.QueryRow(ctx, `SELECT is_relaxing,is_optional,default_session_count
				FROM procedures WHERE id=$1 FOR SHARE`, selected.DefaultPrerequisiteID).Scan(&relaxing, &optional, &defaultCount); err != nil || !relaxing || optional {
				writeError(w, http.StatusConflict, "the catalog preparation procedure is unavailable")
				return
			}
			if patient.ProcedureCounts[selected.DefaultPrerequisiteID] == 0 {
				patient.ProcedureIDs = append(patient.ProcedureIDs, selected.DefaultPrerequisiteID)
				patient.ProcedureCounts[selected.DefaultPrerequisiteID] = min(patient.StayDays, max(1, defaultCount))
			}
			changedCourseItems[selected.DefaultPrerequisiteID] = true
		}
	}
	// Keep one distinct preparation session assigned for each target session,
	// including when an existing patient-specific prerequisite is extended.
	if !input.IsAdditional {
		requiredPreparation := map[string]int{}
		for targetID, prerequisiteID := range patient.ProcedurePrerequisites {
			if prerequisiteID != "" {
				requiredPreparation[prerequisiteID] += patient.ProcedureCounts[targetID]
			}
		}
		for prerequisiteID, required := range requiredPreparation {
			if patient.ProcedureCounts[prerequisiteID] >= required {
				continue
			}
			var relaxing, optional bool
			if err := tx.QueryRow(ctx, "SELECT is_relaxing,is_optional FROM procedures WHERE id=$1 FOR SHARE", prerequisiteID).Scan(&relaxing, &optional); err != nil || !relaxing || optional {
				writeError(w, http.StatusConflict, "a required preparation procedure is unavailable")
				return
			}
			if patient.ProcedureCounts[prerequisiteID] == 0 {
				patient.ProcedureIDs = append(patient.ProcedureIDs, prerequisiteID)
			}
			patient.ProcedureCounts[prerequisiteID] = required
			changedCourseItems[prerequisiteID] = true
			if required > patient.StayDays || required > 365 {
				writeError(w, http.StatusUnprocessableEntity, "not enough treatment days for the required preparation sessions")
				return
			}
		}
		if _, err := allocatePrerequisiteCounts(*patient); err != nil {
			writeError(w, http.StatusUnprocessableEntity, "not enough prerequisite sessions assigned")
			return
		}
	}
	totalSessions := 0
	for _, coursePatient := range plan.Plans {
		for _, count := range coursePatient.ProcedureCounts {
			totalSessions += count
		}
	}
	if totalSessions > 3000 {
		writeError(w, http.StatusUnprocessableEntity, "too many sessions in one treatment plan (maximum 3000)")
		return
	}

	for index, procedureID := range patient.ProcedureIDs {
		if !changedCourseItems[procedureID] {
			continue
		}
		prerequisiteID := patient.ProcedurePrerequisites[procedureID]
		var prerequisiteValue any
		if prerequisiteID != "" {
			prerequisiteValue = prerequisiteID
		}
		overrideID, overrideSet := patient.ProcedurePrerequisiteOverrides[procedureID]
		var overrideValue any
		if overrideID != nil {
			overrideValue = *overrideID
		}
		if _, err := tx.Exec(ctx, `INSERT INTO day_plan_items
				(course_id,schedule_date,patient_number,procedure_id,position,session_count,prerequisite_procedure_id,prerequisite_override_set,prerequisite_override_id,prerequisite_alternative_ids)
				VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,COALESCE($10::text[],'{}'))
				ON CONFLICT(course_id,procedure_id) DO UPDATE SET
				session_count=EXCLUDED.session_count,
				prerequisite_procedure_id=EXCLUDED.prerequisite_procedure_id,
				prerequisite_override_set=EXCLUDED.prerequisite_override_set,
				prerequisite_override_id=EXCLUDED.prerequisite_override_id,
				prerequisite_alternative_ids=EXCLUDED.prerequisite_alternative_ids`,
			input.CourseID, planDate, input.PatientNumber, procedureID, index, patient.ProcedureCounts[procedureID], prerequisiteValue, overrideSet, overrideValue, patient.ProcedurePrerequisiteAlternatives[procedureID]); err != nil {
			writeError(w, http.StatusInternalServerError, "could not update patient course")
			return
		}
	}
	if err := validateProposedCourseSessions(ctx, tx, input.CourseID, input.PlanID, input.PatientNumber, item.ID,
		&courseSession{id: item.ID, procedureID: selected.ID, start: start, end: end, optional: selected.IsOptional}); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if _, err := tx.Exec(ctx, "UPDATE day_plans SET revision=revision+1,updated_at=now() WHERE plan_id=$1", input.PlanID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not update patient course revision")
		return
	}
	if _, err := tx.Exec(ctx, `INSERT INTO appointments
		(id,title,start_at,end_at,description,color,status,generated_by_planner,manually_modified,patient_number,source_plan_date,source_plan_id,source_course_id,source_procedure_id,room,is_optional,is_additional)
		VALUES($1,$2,$3,$4,$5,$6,'scheduled',true,true,$7,$8,$9,$10,$11,$12,$13,$14)`,
		item.ID, item.Title, item.StartAt, item.EndAt, item.Description, item.Color, input.PatientNumber, planDate, input.PlanID, input.CourseID, selected.ID, item.Room, selected.IsOptional, input.IsAdditional); err != nil {
		writeError(w, http.StatusConflict, "could not save additional procedure session")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeError(w, http.StatusConflict, "patient course changed concurrently; reload and retry")
		return
	}
	item.ProcedureID = selected.ID
	item.SourcePlanDate = planDate
	item.SourcePlanID = input.PlanID
	item.SourceCourseID = input.CourseID
	item.Optional = selected.IsOptional
	writeJSON(w, http.StatusCreated, item)
}
