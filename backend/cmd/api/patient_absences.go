package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
)

type patientAbsence struct {
	PlanID        string `json:"planId,omitempty"`
	CourseID      string `json:"courseId,omitempty"`
	Date          string `json:"date"`
	PatientNumber int    `json:"patientNumber"`
	From          string `json:"from"`
	To            string `json:"to"`
	Reason        string `json:"reason"`
	SnapshotToken string `json:"snapshotToken,omitempty"`
	Preview       bool   `json:"preview,omitempty"`
}

type absenceResult struct {
	patientAbsence
	AffectedCount          int           `json:"affectedCount"`
	RescheduledCount       int           `json:"rescheduledCount"`
	ScheduledCount         int           `json:"scheduledCount"`
	UnscheduledCount       int           `json:"unscheduledCount"`
	UnavailableCount       int           `json:"unavailableCount"`
	OptionalCancelledCount int           `json:"optionalCancelledCount"`
	Appointments           []appointment `json:"appointments"`
	Warnings               []string      `json:"warnings"`
}

type storedTreatment struct {
	id          string
	start       time.Time
	end         time.Time
	procedureID string
	manual      bool
	generated   bool
	patient     *int
	planDate    string
	room        string
	optional    bool
}

func parseISODate(value string) (time.Time, bool) {
	day, err := time.Parse("2006-01-02", value)
	return day, err == nil && day.Format("2006-01-02") == value
}

type absenceQuerier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

// loadAbsenceDays excludes unavailable calendar days from ordinary regeneration.
// Absences belong to a particular admission; temporary patient numbers can be reused.
func loadAbsenceDays(ctx context.Context, db absenceQuerier, planID string) (map[int]map[string]bool, error) {
	rows, err := db.Query(ctx, `SELECT p.patient_number,a.from_date,a.to_date
		FROM patient_absences a JOIN day_plan_patients p ON p.course_id=a.course_id
		WHERE p.plan_id=$1`, planID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	absences := map[int]map[string]bool{}
	for rows.Next() {
		var patient int
		var from, to time.Time
		if err := rows.Scan(&patient, &from, &to); err != nil {
			return nil, err
		}
		if absences[patient] == nil {
			absences[patient] = map[string]bool{}
		}
		for day := from; !day.After(to); day = day.AddDate(0, 0, 1) {
			absences[patient][day.Format("2006-01-02")] = true
		}
	}
	return absences, rows.Err()
}

func cloneAbsenceDays(source map[int]map[string]bool) map[int]map[string]bool {
	cloned := make(map[int]map[string]bool, len(source))
	for patient, days := range source {
		clonedDays := make(map[string]bool, len(days))
		for day, absent := range days {
			clonedDays[day] = absent
		}
		cloned[patient] = clonedDays
	}
	return cloned
}

func (s *server) listPatientAbsences(w http.ResponseWriter, r *http.Request) {
	date := r.URL.Query().Get("date")
	planID := r.URL.Query().Get("planId")
	if planID == "" {
		if _, ok := parseISODate(date); !ok {
			writeError(w, http.StatusBadRequest, "date or planId is required")
			return
		}
		resolved, err := planIDForDate(r.Context(), s.db, date)
		if errors.Is(err, errAmbiguousPlanDate) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		if errors.Is(err, pgx.ErrNoRows) {
			writeJSON(w, http.StatusOK, []patientAbsence{})
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not resolve patient plan")
			return
		}
		planID = resolved
	}
	var planDate string
	if err := s.db.QueryRow(r.Context(), `SELECT to_char(schedule_date,'YYYY-MM-DD') FROM day_plans WHERE plan_id=$1`, planID).Scan(&planDate); errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "treatment plan was not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load treatment plan")
		return
	}
	if date != "" {
		if _, ok := parseISODate(date); !ok {
			writeError(w, http.StatusBadRequest, "invalid date")
			return
		}
		if date != planDate {
			writeError(w, http.StatusConflict, "date does not match planId")
			return
		}
	}
	patient := 0
	if value := r.URL.Query().Get("patientNumber"); value != "" {
		if _, err := fmt.Sscanf(value, "%d", &patient); err != nil || patient < 1 || fmt.Sprintf("%d", patient) != value {
			writeError(w, http.StatusBadRequest, "invalid patientNumber")
			return
		}
	}
	rows, err := s.db.Query(r.Context(), `SELECT p.patient_number,to_char(a.from_date,'YYYY-MM-DD'),to_char(a.to_date,'YYYY-MM-DD'),a.reason,p.course_id::text
		FROM patient_absences a JOIN day_plan_patients p ON p.course_id=a.course_id
		WHERE p.plan_id=$1 AND ($2::int=0 OR p.patient_number=$2)
		ORDER BY p.patient_number,a.from_date,a.to_date`, planID, patient)
	if err != nil {
		writeError(w, 500, "could not load patient absences")
		return
	}
	defer rows.Close()
	items := []patientAbsence{}
	for rows.Next() {
		item := patientAbsence{Date: planDate, PlanID: planID}
		if err := rows.Scan(&item.PatientNumber, &item.From, &item.To, &item.Reason, &item.CourseID); err != nil {
			writeError(w, 500, "could not load patient absences")
			return
		}
		items = append(items, item)
	}
	if rows.Err() != nil {
		writeError(w, 500, "could not load patient absences")
		return
	}
	writeJSON(w, 200, items)
}

func (s *server) savePatientAbsence(w http.ResponseWriter, r *http.Request) {
	var input patientAbsence
	if !decode(w, r, &input) {
		return
	}
	_, validDate := parseISODate(input.Date)
	from, validFrom := parseISODate(input.From)
	to, validTo := parseISODate(input.To)
	if (input.PlanID == "" && !validDate) || (input.Date != "" && !validDate) || !validFrom || !validTo || input.PatientNumber < 1 || to.Before(from) || to.Sub(from) > 365*24*time.Hour {
		writeError(w, 400, "invalid absence period")
		return
	}
	if input.Reason == "" {
		input.Reason = "illness"
	}
	if input.Reason != "illness" && input.Reason != "other" {
		writeError(w, 400, "reason must be illness or other")
		return
	}
	if to.Format("2006-01-02") < time.Now().In(time.Local).Format("2006-01-02") {
		writeError(w, 422, "absence period is entirely in the past")
		return
	}
	ctx := r.Context()
	tx, cleanup, err := beginScheduleWriteTx(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		writeError(w, 500, "could not start absence transaction")
		return
	}
	defer cleanup()
	if input.PlanID == "" {
		planID, resolveErr := planIDForDate(ctx, tx, input.Date)
		if errors.Is(resolveErr, errAmbiguousPlanDate) {
			writeError(w, http.StatusConflict, resolveErr.Error())
			return
		}
		if errors.Is(resolveErr, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "patient is not in this treatment plan")
			return
		}
		if resolveErr != nil {
			writeError(w, http.StatusInternalServerError, "could not resolve patient plan")
			return
		}
		input.PlanID = planID
	}
	var planDate string
	if err := tx.QueryRow(ctx, `SELECT to_char(schedule_date,'YYYY-MM-DD') FROM day_plans WHERE plan_id=$1`, input.PlanID).Scan(&planDate); errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "treatment plan was not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load treatment plan")
		return
	}
	if input.Date != "" && input.Date != planDate {
		writeError(w, http.StatusConflict, "date does not match planId")
		return
	}
	input.Date = planDate
	// Use the same stable plan lock as full regeneration and plan editing.
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", input.PlanID); err != nil {
		writeError(w, 500, "could not lock patient plan")
		return
	}
	var courseID, arrivalKey, departureKey string
	err = tx.QueryRow(ctx, `SELECT course_id::text,COALESCE(to_char(arrival_date,'YYYY-MM-DD'),to_char(schedule_date,'YYYY-MM-DD')),
		COALESCE(to_char(discharge_date,'YYYY-MM-DD'),to_char(schedule_date + stay_days - 1,'YYYY-MM-DD'))
			FROM day_plan_patients WHERE plan_id=$1 AND patient_number=$2`, input.PlanID, input.PatientNumber).Scan(&courseID, &arrivalKey, &departureKey)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "patient is not in this treatment plan")
		return
	}
	if err != nil {
		writeError(w, 500, "could not load treatment period")
		return
	}
	if input.CourseID != "" && input.CourseID != courseID {
		writeError(w, http.StatusNotFound, "patient course does not belong to the selected plan")
		return
	}
	input.CourseID = courseID
	arrival, _ := parseISODate(arrivalKey)
	departure, _ := parseISODate(departureKey)
	dischargeExclusive := departure.AddDate(0, 0, 1)
	if from.Before(arrival) || to.After(departure) {
		writeError(w, 422, "absence must be within the patient's treatment period")
		return
	}
	result := absenceResult{patientAbsence: input, Appointments: []appointment{}, Warnings: []string{}}
	var existingReason string
	err = tx.QueryRow(ctx, `SELECT reason FROM patient_absences WHERE course_id=$1 AND from_date=$2 AND to_date=$3`, input.CourseID, from, to).Scan(&existingReason)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 500, "could not check existing absence")
		return
	}
	if err == nil {
		result.Reason = existingReason
		result.Warnings = append(result.Warnings, "Период отсутствия уже сохранён; повторных переносов нет.")
		writeJSON(w, 200, result)
		return
	}
	if !input.Preview && input.SnapshotToken == "" {
		writeError(w, http.StatusPreconditionRequired, "absence preview snapshotToken is required before apply")
		return
	}
	dayAbsences, err := loadAbsenceDays(ctx, tx, input.PlanID)
	if err != nil {
		writeError(w, 500, "could not load patient absences")
		return
	}
	snapshotAbsences := cloneAbsenceDays(dayAbsences)
	if dayAbsences[input.PatientNumber] == nil {
		dayAbsences[input.PatientNumber] = map[string]bool{}
	}
	for day := from; !day.After(to); day = day.AddDate(0, 0, 1) {
		dayAbsences[input.PatientNumber][day.Format("2006-01-02")] = true
	}

	// Read all scheduled sessions of this admission before modifying anything.
	// Locking them also makes optimistic manual moves conflict with this transaction.
	rows, err := tx.Query(ctx, `SELECT id,start_at,end_at,COALESCE(source_procedure_id,''),manually_modified,generated_by_planner,room,is_optional
		FROM appointments WHERE source_course_id=$1 AND patient_number=$2 AND status='scheduled'
		ORDER BY start_at,id FOR UPDATE`, input.CourseID, input.PatientNumber)
	if err != nil {
		writeError(w, 500, "could not load patient appointments")
		return
	}
	treatments := []storedTreatment{}
	for rows.Next() {
		var item storedTreatment
		if err := rows.Scan(&item.id, &item.start, &item.end, &item.procedureID, &item.manual, &item.generated, &item.room, &item.optional); err != nil {
			rows.Close()
			writeError(w, 500, "could not load patient appointments")
			return
		}
		// PostgreSQL timestamps have no zone. Interpret their clock fields in
		// the clinic zone, just like occupied slots, so removal compares the
		// same instants and does not count the relocated session twice.
		item.start = time.Date(item.start.Year(), item.start.Month(), item.start.Day(), item.start.Hour(), item.start.Minute(), 0, 0, time.Local)
		item.end = time.Date(item.end.Year(), item.end.Month(), item.end.Day(), item.end.Hour(), item.end.Minute(), 0, 0, time.Local)
		treatments = append(treatments, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		writeError(w, 500, "could not load patient appointments")
		return
	}
	rows.Close()

	now := time.Now().In(time.Local)
	dayToday := now.Format("2006-01-02")
	move := []storedTreatment{}
	for _, item := range treatments {
		startDay := item.start.Format("2006-01-02")
		localStart := time.Date(item.start.Year(), item.start.Month(), item.start.Day(), item.start.Hour(), item.start.Minute(), 0, 0, time.Local)
		if !dayAbsences[input.PatientNumber][startDay] || localStart.Before(now) {
			continue
		}
		if item.manual || !item.generated {
			writeError(w, http.StatusConflict, "manually edited session falls within the absence; move or cancel it explicitly first")
			return
		}
		move = append(move, item)
	}
	result.AffectedCount = len(move)

	rows, err = tx.Query(ctx, "SELECT id,name,duration_minutes,preparation_minutes,is_relaxing,min_interval_days,default_weekly_count,default_session_count,room,COALESCE(default_prerequisite_id,''),is_optional FROM procedures")
	if err != nil {
		writeError(w, 500, "could not load procedures")
		return
	}
	procedureMap := map[string]procedure{}
	for rows.Next() {
		var p procedure
		if err := rows.Scan(&p.ID, &p.Name, &p.DurationMinutes, &p.PreparationMinutes, &p.IsRelaxing, &p.MinIntervalDays, &p.DefaultWeeklyCount, &p.DefaultSessionCount, &p.Room, &p.DefaultPrerequisiteID, &p.IsOptional); err != nil {
			rows.Close()
			writeError(w, 500, "could not load procedures")
			return
		}
		procedureMap[p.ID] = p
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		writeError(w, 500, "could not load procedures")
		return
	}
	rows.Close()
	courseRules, err := loadCourseRules(ctx, tx, courseID)
	if err != nil {
		writeError(w, 500, "could not load patient course rules")
		return
	}
	workHours, err := loadSettings(ctx, tx)
	if err != nil {
		writeError(w, 500, "could not load organization hours")
		return
	}
	plan, err := loadDayPlanByID(ctx, tx, input.PlanID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load treatment plan snapshot")
		return
	}
	planDay, validPlanDay := parseISODate(input.Date)
	if !validPlanDay {
		writeError(w, http.StatusBadRequest, "invalid treatment plan date")
		return
	}
	legacyDateIsUnique, err := planDateHasSinglePlan(ctx, tx, planDay)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not verify treatment plan identity")
		return
	}
	planAppointments, err := loadPlanAppointments(ctx, tx, input.PlanID, planDay, legacyDateIsUnique)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load treatment plan appointments")
		return
	}
	operation := fmt.Sprintf("patient-absence:%s:%s:%d:%s:%s:%s:%s", input.PlanID, input.CourseID, input.PatientNumber, input.Date, input.From, input.To, input.Reason)
	snapshotToken, err := scheduleSnapshotToken(ctx, tx, plan, operation, legacyDateIsUnique, planAppointments, nil, arrival, dischargeExclusive, procedureMap, workHours, snapshotAbsences)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create absence preview snapshot")
		return
	}
	if input.Preview {
		result.SnapshotToken = snapshotToken
	} else if input.SnapshotToken != snapshotToken {
		writeError(w, http.StatusConflict, "schedule changed since absence preview; preview again")
		return
	}

	// Extra appointments without a patient number block everybody; manually
	// created appointments for this patient must also remain as they are.
	occupied := []timeSlot{}
	rows, err = tx.Query(ctx, `SELECT start_at,end_at,patient_number,COALESCE(source_procedure_id,''),COALESCE(source_plan_id::text, to_char(source_plan_date,'YYYY-MM-DD'),''),room
		FROM appointments WHERE status='scheduled' AND start_at >= $1 AND start_at < $2
		AND (patient_number IS NULL OR (patient_number=$3 AND (source_course_id=$4 OR (source_course_id IS NULL AND source_plan_id=$5))) OR room<>'')`, arrival, dischargeExclusive, input.PatientNumber, input.CourseID, input.PlanID)
	if err != nil {
		writeError(w, 500, "could not load occupied slots")
		return
	}
	for rows.Next() {
		var slot timeSlot
		if err := rows.Scan(&slot.start, &slot.end, &slot.patient, &slot.procedureID, &slot.sourcePlanDate, &slot.room); err != nil {
			rows.Close()
			writeError(w, 500, "could not read occupied slots")
			return
		}
		slot.start = time.Date(slot.start.Year(), slot.start.Month(), slot.start.Day(), slot.start.Hour(), slot.start.Minute(), 0, 0, time.Local)
		slot.end = time.Date(slot.end.Year(), slot.end.Month(), slot.end.Day(), slot.end.Hour(), slot.end.Minute(), 0, 0, time.Local)
		if slot.patient != nil && *slot.patient == input.PatientNumber && slot.sourcePlanDate != "" && slot.sourcePlanDate != input.PlanID {
			// Another admission can use the same temporary patient number;
			// keep only its room reservation, not a patient-level block.
			other := 0
			slot.patient = &other
		}
		occupied = append(occupied, slot)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		writeError(w, 500, "could not read occupied slots")
		return
	}
	rows.Close()
	// Remove only the sessions we're relocating from the in-memory occupancy.
	for _, removed := range move {
		for i := 0; i < len(occupied); i++ {
			if occupied[i].start.Equal(removed.start) && occupied[i].end.Equal(removed.end) && occupied[i].patient != nil && *occupied[i].patient == input.PatientNumber && occupied[i].sourcePlanDate == input.PlanID && occupied[i].procedureID == removed.procedureID {
				occupied = append(occupied[:i], occupied[i+1:]...)
				break
			}
		}
	}

	// The assigned procedures are ordered by their original session date.
	// Prioritize a relaxing treatment when multiple sessions must move together.
	sort.SliceStable(move, func(i, j int) bool {
		if !move[i].start.Equal(move[j].start) {
			return move[i].start.Before(move[j].start)
		}
		return procedureMap[move[i].procedureID].IsRelaxing && !procedureMap[move[j].procedureID].IsRelaxing
	})
	for _, previous := range move {
		// An optional appointment on an absent day may be dropped. It must
		// never consume a replacement slot needed by a mandatory session.
		if previous.optional {
			result.OptionalCancelledCount++
			continue
		}
		p, ok := procedureMap[previous.procedureID]
		if !ok {
			result.UnscheduledCount++
			result.Warnings = append(result.Warnings, fmt.Sprintf("Сеанс %s не связан с существующей процедурой.", previous.id))
			continue
		}
		// A previously booked room is a snapshot, even if the catalog has
		// since been changed. Keep that resource on rescheduled sessions.
		p.Room = previous.room
		procedureForMove := map[string]procedure{p.ID: p}
		first := previous.start
		if previous.start.Format("2006-01-02") < dayToday {
			first = now
		}
		placed := false
		for day := time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, time.Local); !day.After(departure); day = day.AddDate(0, 0, 1) {
			if dayAbsences[input.PatientNumber][day.Format("2006-01-02")] {
				continue
			}
			validInterval := true
			previousDays := []time.Time{}
			for _, slot := range occupied {
				if slot.patient != nil && *slot.patient == input.PatientNumber && slot.sourcePlanDate == input.PlanID && slot.procedureID == previous.procedureID {
					previousDays = append(previousDays, slot.start)
					delta := calendarDayNumber(day) - calendarDayNumber(slot.start)
					if delta < int64(p.MinIntervalDays) && delta > -int64(p.MinIntervalDays) {
						validInterval = false
						break
					}
				}
			}
			if !validInterval || !courseWeeklyAllowed(day, previousDays, p.DefaultWeeklyCount) {
				continue
			}
			dayOccupied := []timeSlot{}
			if day.Format("2006-01-02") == dayToday {
				// Prevent a future session being moved into already elapsed hours.
				dayOccupied = append(dayOccupied, timeSlot{start: day, end: now})
			}
			for _, slot := range occupied {
				if slot.start.Format("2006-01-02") == day.Format("2006-01-02") {
					dayOccupied = append(dayOccupied, slot)
				}
			}
			daily, err := createSchedule(day, []scheduleTask{{PatientNumber: input.PatientNumber, Severity: "high", ProcedureID: p.ID}}, procedureForMove, workHours, dayOccupied)
			if err != nil {
				writeError(w, 500, "could not calculate rescheduling")
				return
			}
			if len(daily.Appointments) == 0 {
				continue
			}
			item := daily.Appointments[0]
			// Retain the original appointment identity so calendar clients can update it.
			item.ID = previous.id
			item.SourcePlanDate = input.Date
			item.SourcePlanID = input.PlanID
			item.SourceCourseID = input.CourseID
			start, _ := time.ParseInLocation("2006-01-02T15:04", item.StartAt, time.Local)
			end, _ := time.ParseInLocation("2006-01-02T15:04", item.EndAt, time.Local)
			patient := input.PatientNumber
			occupied = append(occupied, timeSlot{start: start, end: end, patient: &patient, procedureID: p.ID, sourcePlanDate: input.PlanID, room: p.Room})
			result.Appointments = append(result.Appointments, item)
			placed = true
			break
		}
		if !placed {
			result.UnscheduledCount++
			result.Warnings = append(result.Warnings, fmt.Sprintf("Не удалось перенести процедуру «%s» до окончания курса.", p.Name))
		}
	}
	// Relocating sessions separately can split a required relaxation/therapy
	// pair. Validate the final preview before saving either appointment.
	finalSessions := []courseSession{}
	movedIDs := map[string]bool{}
	for _, original := range move {
		movedIDs[original.id] = true
	}
	for _, existing := range treatments {
		if !movedIDs[existing.id] {
			finalSessions = append(finalSessions, courseSession{id: existing.id, procedureID: existing.procedureID, start: existing.start, end: existing.end, optional: existing.optional})
		}
	}
	for _, scheduled := range result.Appointments {
		begin, _ := time.ParseInLocation("2006-01-02T15:04", scheduled.StartAt, time.Local)
		finish, _ := time.ParseInLocation("2006-01-02T15:04", scheduled.EndAt, time.Local)
		finalSessions = append(finalSessions, courseSession{id: scheduled.ID, procedureID: scheduled.ProcedureID, start: begin, end: finish})
	}
	if err := validateCourseSessions(input.PatientNumber, courseRules, finalSessions); err != nil {
		result.UnscheduledCount++
		result.Warnings = append(result.Warnings, err.Error())
	}
	if err := validateOptionalGaps(input.PatientNumber, finalSessions); err != nil {
		result.UnscheduledCount++
		result.Warnings = append(result.Warnings, "После переноса дополнительный сеанс останется без обязательных процедур до и после него. Перенесите или отмените его в календаре.")
	}
	result.RescheduledCount = len(result.Appointments)
	result.ScheduledCount = result.RescheduledCount
	result.UnavailableCount = result.UnscheduledCount
	if result.UnscheduledCount > 0 && !input.Preview {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error":            "some procedures cannot be rescheduled safely; nothing was changed",
			"affectedCount":    result.AffectedCount,
			"rescheduledCount": result.RescheduledCount,
			"scheduledCount":   result.ScheduledCount,
			"unscheduledCount": result.UnscheduledCount,
			"unavailableCount": result.UnavailableCount,
			"appointments":     result.Appointments,
			"warnings":         result.Warnings,
		})
		return
	}
	if input.Preview {
		writeJSON(w, 200, result)
		return
	}
	for _, previous := range move {
		if !previous.optional {
			continue
		}
		command, err := tx.Exec(ctx, `UPDATE appointments SET status='cancelled',updated_at=now()
				WHERE id=$1 AND source_course_id=$2 AND patient_number=$3 AND is_optional AND generated_by_planner AND NOT manually_modified AND status='scheduled'`, previous.id, input.CourseID, input.PatientNumber)
		if err != nil || command.RowsAffected() != 1 {
			writeError(w, 409, "optional session changed concurrently; retry rescheduling")
			return
		}
	}
	for _, item := range result.Appointments {
		command, err := tx.Exec(ctx, `UPDATE appointments SET start_at=$1,end_at=$2,title=$3,description=$4,color=$5,updated_at=now()
				WHERE id=$6 AND source_course_id=$7 AND patient_number=$8 AND generated_by_planner AND NOT manually_modified AND status='scheduled'`,
			item.StartAt, item.EndAt, item.Title, item.Description, item.Color, item.ID, input.CourseID, input.PatientNumber)
		if err != nil || command.RowsAffected() != 1 {
			writeError(w, 409, "session changed concurrently; retry rescheduling")
			return
		}
	}
	if _, err = tx.Exec(ctx, `INSERT INTO patient_absences(course_id,schedule_date,patient_number,from_date,to_date,reason)
		VALUES ($1,$2,$3,$4,$5,$6)`, input.CourseID, input.Date, input.PatientNumber, from, to, input.Reason); err != nil {
		writeError(w, 409, "absence changed concurrently; retry rescheduling")
		return
	}
	if err = tx.Commit(ctx); err != nil {
		writeError(w, 409, "schedule changed concurrently; retry rescheduling")
		return
	}
	writeJSON(w, 200, result)
}
