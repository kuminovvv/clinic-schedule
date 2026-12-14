package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type appointment struct {
	ID                 string `json:"id"`
	Title              string `json:"title"`
	StartAt            string `json:"startAt"`
	EndAt              string `json:"endAt"`
	Description        string `json:"description"`
	Color              string `json:"color"`
	Status             string `json:"status,omitempty"`
	GeneratedByPlanner bool   `json:"generatedByPlanner,omitempty"`
	ManuallyModified   bool   `json:"manuallyModified,omitempty"`
	PatientNumber      *int   `json:"patientNumber,omitempty"`
	ProcedureID        string `json:"procedureId,omitempty"`
	SourcePlanDate     string `json:"sourcePlanDate,omitempty"`
	SourcePlanID       string `json:"sourcePlanId,omitempty"`
	SourceCourseID     string `json:"sourceCourseId,omitempty"`
	Room               string `json:"room,omitempty"`
	Optional           bool   `json:"optional,omitempty"`
	IsAdditional       bool   `json:"isAdditional,omitempty"`
}

type procedure struct {
	ID                    string `json:"id"`
	Position              int    `json:"position,omitempty"`
	Name                  string `json:"name"`
	DurationMinutes       int    `json:"durationMinutes"`
	PreparationMinutes    int    `json:"preparationMinutes"`
	IsRelaxing            bool   `json:"isRelaxing"`
	MinIntervalDays       int    `json:"minIntervalDays"`
	DefaultWeeklyCount    int    `json:"defaultWeeklyCount"`
	DefaultSessionCount   int    `json:"defaultSessionCount,omitempty"`
	DefaultPrerequisiteID string `json:"defaultPrerequisiteId"`
	IsOptional            bool   `json:"isOptional"`
	Room                  string `json:"room,omitempty"`
}

type settings struct {
	TimeStepMinutes  int          `json:"timeStepMinutes"`
	DisplayStartHour int          `json:"displayStartHour"`
	DisplayEndHour   int          `json:"displayEndHour"`
	WorkWeek         []workingDay `json:"workWeek"`
}

type scheduleTask struct {
	PatientNumber int    `json:"patientNumber"`
	Severity      string `json:"severity"`
	ProcedureID   string `json:"procedureId"`
}

type patientPlan struct {
	PatientNumber                     int                 `json:"patientNumber"`
	CourseID                          string              `json:"courseId,omitempty"`
	Severity                          string              `json:"severity"`
	ProcedureIDs                      []string            `json:"procedureIds"`
	ArrivalDate                       string              `json:"arrivalDate,omitempty"`
	DepartureDate                     string              `json:"departureDate,omitempty"`
	StayDays                          int                 `json:"stayDays"`
	StartOffset                       int                 `json:"startOffset,omitempty"`
	CourseKey                         string              `json:"-"`
	ProcedureCounts                   map[string]int      `json:"procedureCounts"`
	OptionalProcedureCounts           map[string]int      `json:"-"` // Derived only for the optional placement pass.
	ProcedurePrerequisites            map[string]string   `json:"procedurePrerequisites,omitempty"`
	ProcedurePrerequisiteOverrides    map[string]*string  `json:"procedurePrerequisiteOverrides,omitempty"`
	ProcedurePrerequisiteAlternatives map[string][]string `json:"procedurePrerequisiteAlternatives,omitempty"`
}

type dayPlan struct {
	PlanID                string        `json:"planId,omitempty"`
	Name                  string        `json:"name,omitempty"`
	CreatedAt             string        `json:"createdAt,omitempty"`
	Date                  string        `json:"date"`
	Revision              int           `json:"revision"`
	SelectedPatientNumber *int          `json:"selectedPatientNumber"`
	Plans                 []patientPlan `json:"plans"`
}

type scheduleRequest struct {
	PlanID                 string   `json:"planId,omitempty"`
	Date                   string   `json:"date,omitempty"`
	Preview                bool     `json:"preview,omitempty"`
	SnapshotToken          string   `json:"snapshotToken,omitempty"`
	PreserveAppointmentIDs []string `json:"preserveAppointmentIds"`
}

type scheduleResponse struct {
	applyRejection         string                 // Server-side only; rejected previews cannot be applied.
	Operation              string                 `json:"operation,omitempty"`
	SnapshotToken          string                 `json:"snapshotToken,omitempty"`
	OptimizerMode          string                 `json:"optimizerMode,omitempty"`
	OptimizerOutcome       string                 `json:"optimizerOutcome,omitempty"`
	AddedCount             int                    `json:"addedCount"`
	PreservedCount         int                    `json:"preservedCount"`
	RemovedCount           int                    `json:"removedCount"`
	PreservedAppointments  []appointment          `json:"preservedAppointments,omitempty"`
	RemovedAppointments    []appointment          `json:"removedAppointments,omitempty"`
	SelectableAppointments []appointment          `json:"selectableAppointments,omitempty"`
	PreserveAppointmentIDs []string               `json:"preserveAppointmentIds"`
	SelectionRequired      bool                   `json:"selectionRequired,omitempty"`
	SelectionConflict      string                 `json:"selectionConflict,omitempty"`
	SearchStatus           string                 `json:"searchStatus,omitempty"`
	InfeasibilityProof     string                 `json:"infeasibilityProof,omitempty"`
	Appointments           []appointment          `json:"appointments"`
	ScheduledCount         int                    `json:"scheduledCount"`
	UnscheduledCount       int                    `json:"unscheduledCount"`
	UnscheduledPatients    []int                  `json:"unscheduledPatientNumbers"`
	UnscheduledDetails     []unscheduledProcedure `json:"unscheduledDetails"`
	Warnings               []string               `json:"warnings"`
	OptionalRequestedCount int                    `json:"optionalRequestedCount"`
	OptionalScheduledCount int                    `json:"optionalScheduledCount"`
	OptionalSkippedCount   int                    `json:"optionalSkippedCount"`
}

type unscheduledProcedure struct {
	PatientNumber  int    `json:"patientNumber"`
	ProcedureID    string `json:"procedureId"`
	ProcedureName  string `json:"procedureName"`
	Requested      int    `json:"requestedCount"`
	Scheduled      int    `json:"scheduledCount"`
	Missing        int    `json:"missingCount"`
	ReasonCode     string `json:"reasonCode"`
	Reason         string `json:"reason"`
	Recommendation string `json:"recommendation"`
}

func normalizePatientTreatmentDates(courseKey string, patient *patientPlan) error {
	courseDay, validCourseKey := parseISODate(courseKey)
	if !validCourseKey {
		return fmt.Errorf("invalid course date")
	}
	if patient.ArrivalDate == "" && patient.DepartureDate == "" {
		if patient.StayDays < 1 || patient.StayDays > 365 {
			return fmt.Errorf("patient %d needs a valid arrival/departure range", patient.PatientNumber)
		}
		patient.ArrivalDate = courseKey
		patient.DepartureDate = courseDay.AddDate(0, 0, patient.StayDays-1).Format("2006-01-02")
		return nil
	}
	if patient.ArrivalDate == "" || patient.DepartureDate == "" {
		return fmt.Errorf("patient %d needs both arrivalDate and departureDate", patient.PatientNumber)
	}
	arrival, validArrival := parseISODate(patient.ArrivalDate)
	departure, validDeparture := parseISODate(patient.DepartureDate)
	if !validArrival || !validDeparture {
		return fmt.Errorf("patient %d has an invalid treatment date", patient.PatientNumber)
	}
	days := calendarDayNumber(departure) - calendarDayNumber(arrival) + 1
	if days < 1 || days > 365 {
		return fmt.Errorf("patient %d treatment range must be between 1 and 365 days", patient.PatientNumber)
	}
	if patient.StayDays > 0 && patient.StayDays != int(days) {
		return fmt.Errorf("patient %d stayDays does not match the date range", patient.PatientNumber)
	}
	patient.StayDays = int(days)
	return nil
}

type scheduleReport struct {
	PlanID                 string `json:"planId,omitempty"`
	Date                   string `json:"date"`
	ScheduledCount         int    `json:"scheduledCount"`
	UnscheduledCount       int    `json:"unscheduledCount"`
	UnscheduledPatients    []int  `json:"unscheduledPatientNumbers"`
	OptionalRequestedCount *int   `json:"optionalRequestedCount,omitempty"`
	OptionalScheduledCount *int   `json:"optionalScheduledCount,omitempty"`
	OptionalSkippedCount   *int   `json:"optionalSkippedCount,omitempty"`
}

type server struct {
	db *pgxpool.Pool
	// An explicit server-side opt-in, used only by read-only preview.
	// Request parameters cannot select the experimental optimizer.
	previewOptimizer    coursePreviewOptimizer
	previewOnly         bool
	shadowGuard         *shadowAccessGuard
	productionOptimizer coursePreviewOptimizer
	schedulePreviews    schedulePreviewCache
}

func configuredPreviewOnlyServer(mode string, optimizer coursePreviewOptimizer) (bool, error) {
	switch mode {
	case "":
		if optimizer != nil {
			return false, fmt.Errorf("CLINIC_COURSE_PREVIEW_OPTIMIZER requires CLINIC_PREVIEW_ONLY_SERVER=1")
		}
		return false, nil
	case "1":
		if optimizer == nil {
			return false, fmt.Errorf("CLINIC_PREVIEW_ONLY_SERVER requires an experimental preview optimizer")
		}
		return true, nil
	default:
		return false, fmt.Errorf("invalid CLINIC_PREVIEW_ONLY_SERVER")
	}
}

func main() {
	clinicTimezone := os.Getenv("CLINIC_TIMEZONE")
	if clinicTimezone == "" {
		clinicTimezone = "Asia/Omsk"
	}
	location, err := time.LoadLocation(clinicTimezone)
	if err != nil {
		log.Fatalf("invalid CLINIC_TIMEZONE: %v", err)
	}
	time.Local = location
	previewOptimizer, err := configuredCoursePreviewOptimizer(os.Getenv("CLINIC_COURSE_PREVIEW_OPTIMIZER"))
	if err != nil {
		log.Fatal(err)
	}
	previewOnly, err := configuredPreviewOnlyServer(os.Getenv("CLINIC_PREVIEW_ONLY_SERVER"), previewOptimizer)
	if err != nil {
		log.Fatal(err)
	}
	productionOptimizer, err := configuredProductionScheduleOptimizer(os.Getenv("CLINIC_SCHEDULE_OPTIMIZER"), previewOnly)
	if err != nil {
		log.Fatal(err)
	}
	if productionOptimizer != nil {
		if err := verifyProductionHybridRuntime(context.Background()); err != nil {
			log.Fatal(err)
		}
		log.Print("schedule optimizer mode=adaptive-cp-sat")
	} else if !previewOnly {
		log.Print("schedule optimizer mode=fast")
	}
	var shadowGuard *shadowAccessGuard
	if previewOnly {
		shadowGuard, err = loadShadowAccessGuard(os.Getenv("CLINIC_SHADOW_AUTH_FILE"))
		if err != nil {
			// Deliberately omit path, file contents and possible credentials.
			log.Fatal("shadow preview authentication configuration invalid")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL is required")
	}
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	if err := db.Ping(ctx); err != nil {
		log.Fatal(err)
	}
	if !previewOnly {
		if err := migrate(ctx, db); err != nil {
			log.Fatal(err)
		}
	}

	api := &server{db: db, previewOptimizer: previewOptimizer, previewOnly: previewOnly, shadowGuard: shadowGuard, productionOptimizer: productionOptimizer}
	mux := api.routes()
	var handler http.Handler = mux
	if previewOnly {
		handler = shadowGuard.wrap(mux)
	}
	address := os.Getenv("LISTEN_ADDR")
	if address == "" {
		address = "127.0.0.1:8080"
	}
	log.Printf("clinic schedule API listening on %s", address)
	log.Fatal((&http.Server{Addr: address, Handler: withHeaders(handler), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 20}).ListenAndServe())
}

func (s *server) routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("POST /v1/schedules/generate", s.generate)
	mux.HandleFunc("POST /v1/schedules/supplement", s.supplement)
	if !s.previewOnly {
		mux.HandleFunc("GET /v1/appointments", s.listAppointments)
		mux.HandleFunc("PUT /v1/appointments/{id}", s.saveAppointment)
		mux.HandleFunc("DELETE /v1/appointments/{id}", s.deleteAppointment)
		mux.HandleFunc("GET /v1/procedures", s.listProcedures)
		mux.HandleFunc("PUT /v1/procedures", s.saveProcedures)
		mux.HandleFunc("DELETE /v1/procedures/{id}", s.deleteProcedure)
		mux.HandleFunc("GET /v1/day-plans", s.getDayPlan)
		mux.HandleFunc("GET /v1/day-plans/active", s.getActiveDayPlan)
		mux.HandleFunc("GET /v1/day-plans/{id}", s.getDayPlanByID)
		mux.HandleFunc("GET /v1/day-plans/index", s.listDayPlans)
		mux.HandleFunc("GET /v1/day-plans/courses", s.listPatientCourses)
		mux.HandleFunc("POST /v1/day-plans", s.createDayPlan)
		mux.HandleFunc("PUT /v1/day-plans", s.saveDayPlan)
		// The {id} route also handles "active" so PathValue("id") is populated.
		mux.HandleFunc("PUT /v1/day-plans/{id}", s.saveDayPlan)
		mux.HandleFunc("POST /v1/course-sessions", s.addCourseSession)
		mux.HandleFunc("GET /v1/calendar-settings", s.getSettings)
		mux.HandleFunc("PUT /v1/calendar-settings", s.saveSettings)
		mux.HandleFunc("DELETE /v1/schedules", s.clearSchedules)
		mux.HandleFunc("GET /v1/schedule-report", s.getScheduleReport)
		mux.HandleFunc("GET /v1/patient-absences", s.listPatientAbsences)
		mux.HandleFunc("POST /v1/patient-absences", s.savePatientAbsence)
	}
	return mux
}

func withHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func migrate(ctx context.Context, db *pgxpool.Pool) error {
	connection, err := db.Acquire(ctx)
	if err != nil {
		return err
	}
	defer connection.Release()
	if _, err := connection.Exec(ctx, "SELECT pg_advisory_lock(hashtext('clinic-schedule-migrations'))"); err != nil {
		return err
	}
	defer connection.Exec(context.Background(), "SELECT pg_advisory_unlock(hashtext('clinic-schedule-migrations'))")
	entries, err := os.ReadDir("migrations")
	if err != nil {
		return err
	}
	if _, err := connection.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (name TEXT PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL DEFAULT now())`); err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		sql, err := os.ReadFile("migrations/" + entry.Name())
		if err != nil {
			return err
		}
		var applied bool
		if err := connection.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE name=$1)", entry.Name()).Scan(&applied); err != nil {
			return err
		}
		if applied {
			continue
		}
		tx, err := connection.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(sql)); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("apply %s: %w", entry.Name(), err)
		}
		if _, err = tx.Exec(ctx, "INSERT INTO schema_migrations (name) VALUES ($1)", entry.Name()); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		if err = tx.Commit(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	if err := s.db.Ping(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) listAppointments(w http.ResponseWriter, r *http.Request) {
	courseID := strings.TrimSpace(r.URL.Query().Get("courseId"))
	planID := strings.TrimSpace(r.URL.Query().Get("planId"))
	var rows pgx.Rows
	var err error
	if courseID != "" || planID != "" {
		if courseID == "" || planID == "" {
			writeError(w, http.StatusBadRequest, "courseId and planId must be provided together")
			return
		}
		// Availability validation needs the complete course history: a session
		// from a prior week can still block a candidate under the rolling weekly
		// limit or the procedure's minimum interval.
		rows, err = s.db.Query(r.Context(), `SELECT id,title,to_char(start_at,'YYYY-MM-DD"T"HH24:MI'),
			to_char(end_at,'YYYY-MM-DD"T"HH24:MI'),description,color,status,generated_by_planner,
			manually_modified,patient_number,COALESCE(source_procedure_id,''),
			COALESCE(to_char(source_plan_date,'YYYY-MM-DD'),''),COALESCE(source_plan_id::text,''),
			COALESCE(source_course_id::text,''),room,is_optional,is_additional
			FROM appointments WHERE source_course_id::text=$1 AND source_plan_id::text=$2 ORDER BY start_at,id`, courseID, planID)
	} else {
		from, err := time.Parse("2006-01-02", r.URL.Query().Get("from"))
		if err != nil {
			writeError(w, http.StatusBadRequest, "from must be YYYY-MM-DD")
			return
		}
		to, err := time.Parse("2006-01-02", r.URL.Query().Get("to"))
		if err != nil || !to.After(from) || to.Sub(from) > 32*24*time.Hour {
			writeError(w, http.StatusBadRequest, "to must be after from, within 32 days")
			return
		}
		rows, err = s.db.Query(r.Context(), `SELECT id,title,to_char(start_at,'YYYY-MM-DD"T"HH24:MI'),
			to_char(end_at,'YYYY-MM-DD"T"HH24:MI'),description,color,status,generated_by_planner,
			manually_modified,patient_number,COALESCE(source_procedure_id,''),
			COALESCE(to_char(source_plan_date,'YYYY-MM-DD'),''),COALESCE(source_plan_id::text,''),
			COALESCE(source_course_id::text,''),room,is_optional,is_additional
			FROM appointments WHERE start_at >= $1 AND start_at < $2 ORDER BY start_at,id`, from, to)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load appointments")
		return
	}
	defer rows.Close()
	items := make([]appointment, 0)
	for rows.Next() {
		var item appointment
		if err := rows.Scan(&item.ID, &item.Title, &item.StartAt, &item.EndAt, &item.Description, &item.Color, &item.Status, &item.GeneratedByPlanner, &item.ManuallyModified, &item.PatientNumber, &item.ProcedureID, &item.SourcePlanDate, &item.SourcePlanID, &item.SourceCourseID, &item.Room, &item.Optional, &item.IsAdditional); err != nil {
			writeError(w, http.StatusInternalServerError, "could not decode appointments")
			return
		}
		items = append(items, item)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not load appointments")
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *server) saveAppointment(w http.ResponseWriter, r *http.Request) {
	var item appointment
	if !decode(w, r, &item) {
		return
	}
	item.ID = r.PathValue("id")
	item.ManuallyModified = item.ManuallyModified || !item.GeneratedByPlanner
	if !validAppointment(item) || !validRoom(item.Room) {
		writeError(w, http.StatusBadRequest, "invalid appointment")
		return
	}
	if item.Status == "" {
		item.Status = "scheduled"
	}
	start, _ := time.Parse("2006-01-02T15:04", item.StartAt)
	end, _ := time.Parse("2006-01-02T15:04", item.EndAt)
	tx, cleanup, err := beginScheduleWriteTx(r.Context(), s.db, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save appointment")
		return
	}
	defer cleanup()
	if _, err = tx.Exec(r.Context(), "SELECT pg_advisory_xact_lock(hashtext($1))", item.StartAt[:10]); err != nil {
		writeError(w, http.StatusInternalServerError, "could not lock appointment day")
		return
	}
	var workingHours settings
	if item.Status != "cancelled" {
		var loadErr error
		workingHours, loadErr = loadSettings(r.Context(), tx)
		if loadErr != nil {
			writeError(w, 500, "could not load organization hours")
			return
		}
		if !workingHours.allowsAppointment(start, end) {
			writeError(w, http.StatusUnprocessableEntity, "appointment is outside organization hours or overlaps a closure")
			return
		}
	}
	var procedureID string
	var sourcePlanDate string
	var sourcePlanID string
	var sourceCourseID string
	var previousPatient *int
	var wasGenerated bool
	var previousRoom string
	var wasAdditional bool
	item.Optional = false // Only the server's course planner assigns this flag.
	err = tx.QueryRow(r.Context(), `SELECT COALESCE(source_procedure_id,''),COALESCE(to_char(source_plan_date,'YYYY-MM-DD'),''),
			COALESCE(source_plan_id::text,''),COALESCE(source_course_id::text,''),patient_number,generated_by_planner,is_optional,room,is_additional
			FROM appointments WHERE id=$1 FOR UPDATE`, item.ID).Scan(&procedureID, &sourcePlanDate, &sourcePlanID, &sourceCourseID, &previousPatient, &wasGenerated, &item.Optional, &previousRoom, &wasAdditional)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 500, "could not load appointment procedure")
		return
	}
	item.ProcedureID = procedureID
	item.SourcePlanDate = sourcePlanDate
	item.SourcePlanID = sourcePlanID
	item.SourceCourseID = sourceCourseID
	item.IsAdditional = wasAdditional // This flag is assigned only by POST /course-sessions.
	if sourcePlanDate != "" || sourcePlanID != "" || sourceCourseID != "" {
		if previousPatient == nil || item.PatientNumber == nil || *previousPatient != *item.PatientNumber {
			writeError(w, http.StatusConflict, "cannot reassign an appointment belonging to a treatment course")
			return
		}
		if sourcePlanID == "" && sourcePlanDate != "" {
			resolved, resolveErr := planIDForDate(r.Context(), tx, sourcePlanDate)
			if errors.Is(resolveErr, errAmbiguousPlanDate) {
				writeError(w, http.StatusConflict, resolveErr.Error())
				return
			}
			if resolveErr == nil {
				sourcePlanID = resolved
			}
		}
		if sourcePlanID == "" && sourceCourseID != "" {
			if err := tx.QueryRow(r.Context(), `SELECT plan_id::text FROM day_plan_patients WHERE course_id=$1`, sourceCourseID).Scan(&sourcePlanID); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				writeError(w, http.StatusInternalServerError, "could not resolve appointment plan")
				return
			}
		}
		if sourceCourseID == "" && sourcePlanID != "" {
			if err := tx.QueryRow(r.Context(), `SELECT course_id::text FROM day_plan_patients
				WHERE plan_id=$1 AND patient_number=$2`, sourcePlanID, *item.PatientNumber).Scan(&sourceCourseID); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				writeError(w, http.StatusInternalServerError, "could not resolve appointment course")
				return
			}
		}
		item.SourcePlanID = sourcePlanID
		item.SourceCourseID = sourceCourseID
		lockKey := sourcePlanID
		if lockKey == "" {
			lockKey = sourceCourseID
		}
		if lockKey == "" {
			lockKey = sourcePlanDate
		}
		if _, err := tx.Exec(r.Context(), "SELECT pg_advisory_xact_lock(hashtext($1))", lockKey); err != nil {
			writeError(w, http.StatusInternalServerError, "could not lock treatment course")
			return
		}
		item.GeneratedByPlanner = wasGenerated
	}
	if sourceCourseID != "" && item.PatientNumber != nil && item.Status != "cancelled" {
		var absent bool
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM patient_absences WHERE course_id=$1 AND $2::date BETWEEN from_date AND to_date)`, sourceCourseID, item.StartAt[:10]).Scan(&absent); err != nil {
			writeError(w, 500, "could not check patient absence")
			return
		}
		if absent {
			writeError(w, http.StatusUnprocessableEntity, "patient is absent on this date")
			return
		}
	}
	if sourceCourseID != "" && item.PatientNumber != nil && item.Status != "cancelled" {
		var arrivalDate, departureDate string
		err := tx.QueryRow(r.Context(), `SELECT COALESCE(to_char(arrival_date,'YYYY-MM-DD'),to_char(schedule_date,'YYYY-MM-DD')),
			COALESCE(to_char(discharge_date,'YYYY-MM-DD'),to_char(schedule_date + stay_days - 1,'YYYY-MM-DD'))
			FROM day_plan_patients WHERE course_id=$1`, sourceCourseID).Scan(&arrivalDate, &departureDate)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			writeError(w, 500, "could not validate patient stay")
			return
		}
		if err == nil {
			outsideTreatmentPeriod := item.StartAt[:10] < arrivalDate || item.StartAt[:10] > departureDate
			if outsideTreatmentPeriod && !item.IsAdditional {
				writeError(w, http.StatusUnprocessableEntity, "appointment is outside patient treatment period")
				return
			}
			if item.IsAdditional && !outsideTreatmentPeriod {
				writeError(w, http.StatusUnprocessableEntity, "additional course session must remain outside patient treatment period")
				return
			}
		}
	}
	if procedureID != "" && item.PatientNumber != nil && item.Status != "cancelled" {
		var minInterval, duration, preparation int
		var procedureName, catalogRoom string
		var catalogOptional bool
		if err := tx.QueryRow(r.Context(), "SELECT min_interval_days,name,duration_minutes,preparation_minutes,room,is_optional FROM procedures WHERE id=$1", procedureID).Scan(&minInterval, &procedureName, &duration, &preparation, &catalogRoom, &catalogOptional); err != nil {
			writeError(w, 409, "procedure was removed from catalog")
			return
		}
		if sourcePlanDate != "" {
			if item.Optional != catalogOptional {
				writeError(w, 409, "protected session conflicts with current course assignments: procedure classification changed")
				return
			}
			if end.Sub(start) != time.Duration(duration+preparation)*time.Minute {
				writeError(w, 409, fmt.Sprintf("course appointment duration must match catalog: %d minutes including preparation", duration+preparation))
				return
			}
			// Preserve the booked room snapshot. An explicit room change must
			// use the currently assigned catalog resource.
			if !sameRoomOrEmpty(item.Room, previousRoom) && !sameRoomOrEmpty(item.Room, catalogRoom) {
				writeError(w, 409, "course appointment room must match catalog or existing booking")
				return
			}
			if err := validateManualCourseGrid(r.Context(), tx, workingHours, item, start); err != nil {
				writeError(w, 409, err.Error())
				return
			}
		}
		var repeatConflict bool
		scopePredicate := appointmentCourseScopePredicate("", 6, 7, 8)
		repeatQuery := fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM appointments
			WHERE id<>$1 AND patient_number=$2 AND status<>'cancelled' AND source_procedure_id=$3
						AND %s
					AND abs(start_at::date-$4::date) < $5)`, scopePredicate)
		if err := tx.QueryRow(r.Context(), repeatQuery, item.ID, item.PatientNumber, procedureID, item.StartAt[:10], minInterval, sourceCourseID, sourcePlanID, sourcePlanDate).Scan(&repeatConflict); err != nil {
			writeError(w, 500, "could not validate procedure repetition")
			return
		}
		if repeatConflict {
			writeError(w, 409, fmt.Sprintf("procedure %q requires %d full days between starts", procedureName, minInterval-1))
			return
		}
	}
	if sourceCourseID != "" && item.PatientNumber != nil {
		var candidate *courseSession
		if item.Status != "cancelled" && procedureID != "" {
			candidate = &courseSession{id: item.ID, procedureID: procedureID, start: start, end: end, optional: item.Optional}
		}
		if err := validateProposedCourseSessions(r.Context(), tx, sourceCourseID, sourcePlanID, *item.PatientNumber, item.ID, candidate); err != nil {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
	}
	if item.Status != "cancelled" {
		var conflict bool
		scopePredicate := appointmentCourseScopePredicate("", 5, 6, 7)
		conflictQuery := fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM appointments
				WHERE id <> $1 AND status <> 'cancelled' AND start_at < $3 AND end_at > $2
				AND (
					$4::integer IS NULL OR patient_number IS NULL
						OR (patient_number=$4 AND %s)
						OR (NULLIF($8::text,'') IS NOT NULL AND lower(btrim(room))=lower(btrim($8::text)))
					))`, scopePredicate)
		err = tx.QueryRow(r.Context(), conflictQuery, item.ID, start, end, item.PatientNumber, sourceCourseID, sourcePlanID, sourcePlanDate, strings.TrimSpace(item.Room)).Scan(&conflict)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not validate appointment time")
			return
		}
		if conflict {
			writeError(w, http.StatusConflict, "appointment time is already occupied")
			return
		}
	}
	err = tx.QueryRow(r.Context(), `INSERT INTO appointments
			(id,title,start_at,end_at,description,color,status,generated_by_planner,manually_modified,patient_number,source_plan_date,source_plan_id,source_course_id,room,is_additional)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,NULLIF($11,'')::date,NULLIF($12,'')::uuid,NULLIF($13,'')::uuid,$14,$15)
		ON CONFLICT (id) DO UPDATE SET title=EXCLUDED.title,start_at=EXCLUDED.start_at,end_at=EXCLUDED.end_at,
			description=EXCLUDED.description,color=EXCLUDED.color,room=EXCLUDED.room,status=EXCLUDED.status,
				is_additional=appointments.is_additional,
			generated_by_planner=EXCLUDED.generated_by_planner,
			manually_modified=appointments.manually_modified OR EXCLUDED.manually_modified OR
				(appointments.generated_by_planner AND (appointments.title<>EXCLUDED.title OR appointments.start_at<>EXCLUDED.start_at OR appointments.end_at<>EXCLUDED.end_at OR appointments.description<>EXCLUDED.description OR appointments.color<>EXCLUDED.color OR appointments.room<>EXCLUDED.room OR appointments.status<>EXCLUDED.status)),
			patient_number=EXCLUDED.patient_number,source_plan_date=EXCLUDED.source_plan_date,
				source_plan_id=EXCLUDED.source_plan_id,source_course_id=EXCLUDED.source_course_id,updated_at=now()
			RETURNING manually_modified`,
		item.ID, item.Title, item.StartAt, item.EndAt, item.Description, item.Color, item.Status,
		item.GeneratedByPlanner, item.ManuallyModified, item.PatientNumber, item.SourcePlanDate,
		item.SourcePlanID, item.SourceCourseID, strings.TrimSpace(item.Room), item.IsAdditional).Scan(&item.ManuallyModified)
	if err != nil {
		writeError(w, http.StatusConflict, "could not save appointment")
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusConflict, "appointment changed concurrently")
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *server) deleteAppointment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tx, cleanup, err := beginScheduleWriteTx(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not cancel appointment")
		return
	}
	defer cleanup()
	var courseDate, courseID, planID string
	var patient *int
	err = tx.QueryRow(ctx, `SELECT COALESCE(to_char(source_plan_date,'YYYY-MM-DD'),''),
		COALESCE(source_plan_id::text,''),COALESCE(source_course_id::text,''),patient_number
		FROM appointments WHERE id=$1 FOR UPDATE`, r.PathValue("id")).Scan(&courseDate, &planID, &courseID, &patient)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusInternalServerError, "could not load appointment")
		return
	}
	if err == nil && (courseDate != "" || planID != "" || courseID != "") && patient != nil {
		if planID == "" && courseDate != "" {
			resolved, resolveErr := planIDForDate(ctx, tx, courseDate)
			if errors.Is(resolveErr, errAmbiguousPlanDate) {
				writeError(w, http.StatusConflict, resolveErr.Error())
				return
			}
			if resolveErr == nil {
				planID = resolved
			}
		}
		if planID == "" && courseID != "" {
			if err := tx.QueryRow(ctx, `SELECT plan_id::text FROM day_plan_patients WHERE course_id=$1`, courseID).Scan(&planID); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				writeError(w, http.StatusInternalServerError, "could not resolve appointment plan")
				return
			}
		}
		if courseID == "" && planID != "" {
			if err := tx.QueryRow(ctx, `SELECT course_id::text FROM day_plan_patients WHERE plan_id=$1 AND patient_number=$2`, planID, *patient).Scan(&courseID); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				writeError(w, http.StatusInternalServerError, "could not resolve appointment course")
				return
			}
		}
		lockKey := planID
		if lockKey == "" {
			lockKey = courseID
		}
		if lockKey == "" {
			lockKey = courseDate
		}
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", lockKey); err != nil {
			writeError(w, http.StatusInternalServerError, "could not lock treatment course")
			return
		}
		if courseID != "" {
			if err := validateProposedCourseSessions(ctx, tx, courseID, planID, *patient, r.PathValue("id"), nil); err != nil {
				writeError(w, http.StatusConflict, err.Error())
				return
			}
		}
	}
	if _, err := tx.Exec(ctx, "UPDATE appointments SET status='cancelled', manually_modified=manually_modified OR generated_by_planner, updated_at=now() WHERE id=$1", r.PathValue("id")); err != nil {
		writeError(w, http.StatusInternalServerError, "could not cancel appointment")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeError(w, http.StatusConflict, "appointment changed concurrently")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// clearSchedules removes all calendar entries, patient plans and generated reports,
// but deliberately preserves the procedure catalog and calendar preferences.
func (s *server) clearSchedules(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Content-Type") != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "application/json is required")
		return
	}
	var input struct {
		Confirmation string `json:"confirmation"`
	}
	if !decode(w, r, &input) {
		return
	}
	if input.Confirmation != "CLEAR_ALL_SCHEDULES" {
		writeError(w, http.StatusBadRequest, "confirmation is required")
		return
	}

	ctx := r.Context()
	tx, err := s.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start schedule clearing")
		return
	}
	defer tx.Rollback(ctx)

	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext('clinic-schedule-room-appointments'))"); err != nil {
		writeError(w, http.StatusInternalServerError, "could not lock schedule changes")
		return
	}
	// Block concurrent schedule writes until the complete reset is committed.
	if _, err = tx.Exec(ctx, "LOCK TABLE appointments, schedule_reports, day_plans, day_plan_patients, day_plan_items, patient_absences IN ACCESS EXCLUSIVE MODE"); err != nil {
		writeError(w, http.StatusInternalServerError, "could not lock schedules")
		return
	}
	for _, statement := range []string{
		"DELETE FROM appointments",
		"DELETE FROM schedule_reports",
		"DELETE FROM day_plans", // Cascades to day_plan_patients and day_plan_items.
	} {
		if _, err = tx.Exec(ctx, statement); err != nil {
			writeError(w, http.StatusInternalServerError, "could not clear schedules")
			return
		}
	}
	if _, err = tx.Exec(ctx, `INSERT INTO day_plans(schedule_date,revision,selected_patient_number,name,is_active)
		VALUES(CURRENT_DATE,0,NULL,'Рабочий план',TRUE)`); err != nil {
		writeError(w, http.StatusInternalServerError, "could not initialize a new active treatment workspace")
		return
	}
	if err = tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "could not commit schedule clearing")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) listProcedures(w http.ResponseWriter, r *http.Request) {
	tx, err := s.db.BeginTx(r.Context(), pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load procedures")
		return
	}
	defer tx.Rollback(r.Context())
	var revision int64
	if err := tx.QueryRow(r.Context(), "SELECT revision FROM procedure_catalog_revision WHERE id=1").Scan(&revision); err != nil {
		writeError(w, http.StatusInternalServerError, "could not load catalog revision")
		return
	}
	rows, err := tx.Query(r.Context(), "SELECT id,position,name,duration_minutes,preparation_minutes,is_relaxing,min_interval_days,default_weekly_count,default_session_count,room,COALESCE(default_prerequisite_id,''),is_optional FROM procedures ORDER BY position,id")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load procedures")
		return
	}
	items := make([]procedure, 0)
	for rows.Next() {
		var item procedure
		if err := rows.Scan(&item.ID, &item.Position, &item.Name, &item.DurationMinutes, &item.PreparationMinutes, &item.IsRelaxing, &item.MinIntervalDays, &item.DefaultWeeklyCount, &item.DefaultSessionCount, &item.Room, &item.DefaultPrerequisiteID, &item.IsOptional); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "could not decode procedures")
			return
		}
		items = append(items, item)
	}
	if rows.Err() != nil {
		rows.Close()
		writeError(w, http.StatusInternalServerError, "could not load procedures")
		return
	}
	rows.Close()
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not load procedures")
		return
	}
	w.Header().Set("ETag", fmt.Sprintf("\"%d\"", revision))
	writeJSON(w, http.StatusOK, items)
}

var errCatalogRevisionChanged = errors.New("catalog revision changed")
var errInvalidCatalogRevision = errors.New("invalid catalog revision")
var errMissingCatalogRevision = errors.New("catalog revision is required")

func catalogRevision(r *http.Request, tx pgx.Tx) (int64, error) {
	var current int64
	if err := tx.QueryRow(r.Context(), "SELECT revision FROM procedure_catalog_revision WHERE id=1 FOR UPDATE").Scan(&current); err != nil {
		return 0, err
	}
	value := r.Header.Get("If-Match")
	if value == "" {
		return 0, errMissingCatalogRevision
	}
	expected, err := strconv.ParseInt(strings.Trim(value, "\""), 10, 64)
	if err != nil || expected < 0 {
		return 0, errInvalidCatalogRevision
	}
	if expected != current {
		return 0, errCatalogRevisionChanged
	}
	return current, nil
}

func (s *server) saveProcedures(w http.ResponseWriter, r *http.Request) {
	// Distinguish omitted fields from explicit values for older clients. In
	// particular, a missing prerequisite must not erase an existing default.
	var payload []struct {
		procedure
		DefaultSessionCount   json.RawMessage `json:"defaultSessionCount"`
		DefaultPrerequisiteID json.RawMessage `json:"defaultPrerequisiteId"`
		IsOptional            *bool           `json:"isOptional"`
	}
	if !decode(w, r, &payload) {
		return
	}
	if len(payload) > 500 {
		writeError(w, http.StatusBadRequest, "too many procedures")
		return
	}
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "could not save procedures")
		return
	}
	defer tx.Rollback(r.Context())
	// Serialize catalog updates and deletions so validation sees the full final
	// state, including references from procedures outside this PUT batch.
	// Use the same transaction lock as plan saves and calendar mutations.
	if _, err := tx.Exec(r.Context(), "SELECT pg_advisory_xact_lock(hashtext('clinic-schedule-room-appointments'))"); err != nil {
		writeError(w, 500, "could not lock appointment changes")
		return
	}
	if _, err := tx.Exec(r.Context(), "LOCK TABLE procedures IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		writeError(w, 500, "could not save procedures")
		return
	}
	currentRevision, err := catalogRevision(r, tx)
	if err != nil {
		if errors.Is(err, errCatalogRevisionChanged) {
			writeError(w, http.StatusConflict, err.Error())
		} else if errors.Is(err, errMissingCatalogRevision) {
			writeError(w, http.StatusPreconditionRequired, err.Error())
		} else if errors.Is(err, errInvalidCatalogRevision) {
			writeError(w, http.StatusBadRequest, err.Error())
		} else {
			writeError(w, http.StatusInternalServerError, "could not check catalog revision")
		}
		return
	}
	type prerequisiteRule struct {
		isRelaxing          bool
		prerequisiteID      string
		defaultSessionCount int
		isOptional          bool
	}
	rules := make(map[string]prerequisiteRule)
	rows, err := tx.Query(r.Context(), "SELECT id,is_relaxing,COALESCE(default_prerequisite_id,''),default_session_count,is_optional FROM procedures")
	if err != nil {
		writeError(w, 500, "could not load procedures")
		return
	}
	for rows.Next() {
		var id string
		var rule prerequisiteRule
		if err := rows.Scan(&id, &rule.isRelaxing, &rule.prerequisiteID, &rule.defaultSessionCount, &rule.isOptional); err != nil {
			rows.Close()
			writeError(w, 500, "could not load procedures")
			return
		}
		rules[id] = rule
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		writeError(w, 500, "could not load procedures")
		return
	}
	rows.Close()
	items := make([]procedure, 0, len(payload))
	seen := make(map[string]bool, len(payload))
	for _, incoming := range payload {
		item := incoming.procedure
		item.IsOptional = rules[item.ID].isOptional
		if incoming.IsOptional != nil {
			item.IsOptional = *incoming.IsOptional
		}
		if item.IsOptional != rules[item.ID].isOptional {
			var conflict bool
			if err := tx.QueryRow(r.Context(), "SELECT EXISTS(SELECT 1 FROM appointments WHERE source_procedure_id=$1 AND status='scheduled' AND manually_modified AND is_optional<>$2)", item.ID, item.IsOptional).Scan(&conflict); err != nil {
				writeError(w, 500, "could not check protected procedure sessions")
				return
			}
			if conflict {
				writeError(w, http.StatusConflict, "protected sessions prevent changing procedure classification")
				return
			}
		}
		item.DefaultSessionCount = rules[item.ID].defaultSessionCount
		if item.DefaultSessionCount == 0 {
			item.DefaultSessionCount = 1
		}
		if incoming.DefaultSessionCount != nil {
			var count *int
			if err := json.Unmarshal(incoming.DefaultSessionCount, &count); err != nil || count == nil {
				writeError(w, 400, "invalid procedure")
				return
			}
			item.DefaultSessionCount = *count
		}
		if incoming.DefaultPrerequisiteID == nil {
			item.DefaultPrerequisiteID = rules[item.ID].prerequisiteID
		} else {
			var prerequisiteID *string
			if err := json.Unmarshal(incoming.DefaultPrerequisiteID, &prerequisiteID); err != nil || prerequisiteID == nil {
				writeError(w, http.StatusBadRequest, "invalid procedure prerequisite")
				return
			}
			item.DefaultPrerequisiteID = *prerequisiteID
		}
		if seen[item.ID] || strings.TrimSpace(item.ID) == "" || strings.TrimSpace(item.Name) == "" || len([]rune(item.Name)) > 480 || item.DurationMinutes < 1 || item.DurationMinutes > 420 || item.PreparationMinutes < 0 || item.PreparationMinutes > 419 || item.DurationMinutes+item.PreparationMinutes > 420 || item.MinIntervalDays < 1 || item.MinIntervalDays > 365 || item.DefaultWeeklyCount < 1 || item.DefaultWeeklyCount > 7 || item.DefaultSessionCount < 1 || item.DefaultSessionCount > 365 || !validRoom(item.Room) {
			writeError(w, 400, "invalid procedure")
			return
		}
		seen[item.ID] = true
		rules[item.ID] = prerequisiteRule{isRelaxing: item.IsRelaxing, prerequisiteID: item.DefaultPrerequisiteID, defaultSessionCount: item.DefaultSessionCount, isOptional: item.IsOptional}
		items = append(items, item)
	}
	for id, rule := range rules {
		if rule.prerequisiteID == "" {
			continue
		}
		prerequisite, exists := rules[rule.prerequisiteID]
		if rule.isOptional || prerequisite.isOptional || rule.isRelaxing || rule.prerequisiteID == id || !exists || !prerequisite.isRelaxing {
			writeError(w, http.StatusBadRequest, "prerequisite must be an existing relaxing procedure assigned to a non-relaxing procedure")
			return
		}
	}
	for _, item := range items {
		var linkedTarget, linkedPrep, overrideTarget bool
		if err := tx.QueryRow(r.Context(), `SELECT
			EXISTS(SELECT 1 FROM day_plan_items WHERE procedure_id=$1 AND (prerequisite_procedure_id IS NOT NULL OR cardinality(prerequisite_alternative_ids)>0)),
			EXISTS(SELECT 1 FROM day_plan_items WHERE prerequisite_procedure_id=$1 OR $1=ANY(prerequisite_alternative_ids)),
			EXISTS(SELECT 1 FROM day_plan_items WHERE procedure_id=$1 AND prerequisite_override_set)`, item.ID).Scan(&linkedTarget, &linkedPrep, &overrideTarget); err != nil {
			writeError(w, 500, "could not check optional procedure links")
			return
		}
		if item.IsOptional && (linkedTarget || linkedPrep) {
			writeError(w, 400, "linked procedure sessions must remain mandatory")
			return
		}
		if ((linkedTarget || overrideTarget) && item.IsRelaxing) || (linkedPrep && !item.IsRelaxing) {
			writeError(w, 400, "linked procedures must preserve their relaxing or non-relaxing role")
			return
		}
	}
	batch := &pgx.Batch{}
	for index, item := range items {
		item.Position = index
		items[index].Position = index
		batch.Queue(`INSERT INTO procedures (id,position,name,duration_minutes,preparation_minutes,is_relaxing,min_interval_days,default_weekly_count,default_session_count,room,default_prerequisite_id,is_optional)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,NULLIF($11,''),$12)
			ON CONFLICT (id) DO UPDATE SET position=EXCLUDED.position,name=EXCLUDED.name,duration_minutes=EXCLUDED.duration_minutes,
			preparation_minutes=EXCLUDED.preparation_minutes,is_relaxing=EXCLUDED.is_relaxing,min_interval_days=EXCLUDED.min_interval_days,
			default_weekly_count=EXCLUDED.default_weekly_count,default_session_count=EXCLUDED.default_session_count,room=EXCLUDED.room,
			default_prerequisite_id=EXCLUDED.default_prerequisite_id,is_optional=EXCLUDED.is_optional,updated_at=now()
			WHERE (procedures.position,procedures.name,procedures.duration_minutes,procedures.preparation_minutes,
				procedures.is_relaxing,procedures.min_interval_days,procedures.default_weekly_count,procedures.default_session_count,
				procedures.room,procedures.default_prerequisite_id,procedures.is_optional)
			IS DISTINCT FROM
				(EXCLUDED.position,EXCLUDED.name,EXCLUDED.duration_minutes,EXCLUDED.preparation_minutes,
				EXCLUDED.is_relaxing,EXCLUDED.min_interval_days,EXCLUDED.default_weekly_count,EXCLUDED.default_session_count,
				EXCLUDED.room,EXCLUDED.default_prerequisite_id,EXCLUDED.is_optional)`, item.ID, item.Position, strings.TrimSpace(item.Name), item.DurationMinutes, item.PreparationMinutes, item.IsRelaxing, item.MinIntervalDays, item.DefaultWeeklyCount, item.DefaultSessionCount, strings.TrimSpace(item.Room), item.DefaultPrerequisiteID, item.IsOptional)
	}
	changed := false
	if batch.Len() > 0 {
		results := tx.SendBatch(r.Context(), batch)
		for range items {
			var tag pgconn.CommandTag
			if tag, err = results.Exec(); err != nil {
				_ = results.Close()
				writeError(w, 500, "could not save procedures")
				return
			}
			changed = changed || tag.RowsAffected() > 0
		}
		if err = results.Close(); err != nil {
			writeError(w, 500, "could not save procedures")
			return
		}
	}
	if changed {
		currentRevision++
		if _, err = tx.Exec(r.Context(), "UPDATE procedure_catalog_revision SET revision=$1 WHERE id=1", currentRevision); err != nil {
			writeError(w, 500, "could not update catalog revision")
			return
		}
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, 500, "could not save procedures")
		return
	}
	w.Header().Set("ETag", fmt.Sprintf("\"%d\"", currentRevision))
	writeJSON(w, 200, items)
}

func (s *server) deleteProcedure(w http.ResponseWriter, r *http.Request) {
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete procedure")
		return
	}
	defer tx.Rollback(r.Context())
	if _, err := tx.Exec(r.Context(), "SELECT pg_advisory_xact_lock(hashtext('clinic-schedule-room-appointments'))"); err != nil {
		writeError(w, 500, "could not lock appointment changes")
		return
	}
	if _, err := tx.Exec(r.Context(), "LOCK TABLE procedures IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		writeError(w, http.StatusInternalServerError, "could not check procedure usage")
		return
	}
	currentRevision, err := catalogRevision(r, tx)
	if err != nil {
		if errors.Is(err, errCatalogRevisionChanged) {
			writeError(w, http.StatusConflict, err.Error())
		} else if errors.Is(err, errMissingCatalogRevision) {
			writeError(w, http.StatusPreconditionRequired, err.Error())
		} else if errors.Is(err, errInvalidCatalogRevision) {
			writeError(w, http.StatusBadRequest, err.Error())
		} else {
			writeError(w, http.StatusInternalServerError, "could not check catalog revision")
		}
		return
	}
	var referenced, requiredByCatalog bool
	if err := tx.QueryRow(r.Context(), "SELECT EXISTS(SELECT 1 FROM day_plan_items WHERE procedure_id=$1 OR $1=ANY(prerequisite_alternative_ids)), EXISTS(SELECT 1 FROM procedures WHERE default_prerequisite_id=$1)", r.PathValue("id")).Scan(&referenced, &requiredByCatalog); err != nil {
		writeError(w, http.StatusInternalServerError, "could not check procedure usage")
		return
	}
	if requiredByCatalog {
		writeError(w, http.StatusConflict, "procedure is a prerequisite for another catalog procedure")
		return
	}
	if referenced {
		writeError(w, http.StatusConflict, "procedure is used in one or more patient plans")
		return
	}
	deleteTag, err := tx.Exec(r.Context(), "DELETE FROM procedures WHERE id=$1", r.PathValue("id"))
	if err != nil {
		var postgresError *pgconn.PgError
		if errors.As(err, &postgresError) && postgresError.Code == "23503" {
			writeError(w, http.StatusConflict, "procedure is used in one or more patient plans")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not delete procedure")
		return
	}
	if deleteTag.RowsAffected() > 0 {
		currentRevision++
		if _, err := tx.Exec(r.Context(), "UPDATE procedure_catalog_revision SET revision=$1 WHERE id=1", currentRevision); err != nil {
			writeError(w, http.StatusInternalServerError, "could not update catalog revision")
			return
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete procedure")
		return
	}
	w.Header().Set("ETag", fmt.Sprintf("\"%d\"", currentRevision))
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) getDayPlan(w http.ResponseWriter, r *http.Request) {
	date := r.URL.Query().Get("date")
	if _, ok := parseISODate(date); !ok {
		writeError(w, http.StatusBadRequest, "date must be YYYY-MM-DD")
		return
	}
	plan, err := loadDayPlan(r.Context(), s.db, date)
	if errors.Is(err, errAmbiguousPlanDate) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load patient plans")
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func loadDayPlan(ctx context.Context, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, date string) (dayPlan, error) {
	planID, err := planIDForDate(ctx, db, date)
	if errors.Is(err, pgx.ErrNoRows) {
		return dayPlan{Date: date, Plans: []patientPlan{}}, nil
	}
	if err != nil {
		return dayPlan{Date: date, Plans: []patientPlan{}}, err
	}
	return loadDayPlanByID(ctx, db, planID)
}

func (s *server) saveDayPlan(w http.ResponseWriter, r *http.Request) {
	var plan dayPlan
	if !decode(w, r, &plan) {
		return
	}
	if pathPlanID := strings.TrimSpace(r.PathValue("id")); pathPlanID == "active" {
		activePlan, err := loadActiveDayPlan(r.Context(), s.db)
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "active treatment workspace was not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not resolve active treatment workspace")
			return
		}
		plan.PlanID = activePlan.PlanID
		if plan.Date == "" {
			plan.Date = activePlan.Date
		}
		if plan.Name == "" {
			plan.Name = activePlan.Name
		}
	} else if pathPlanID != "" {
		plan.PlanID = pathPlanID
	}
	day, validDate := parseISODate(plan.Date)
	if !validDate || plan.Revision < 0 || len(plan.Plans) > 100 {
		writeError(w, http.StatusBadRequest, "invalid day plan")
		return
	}
	for index := range plan.Plans {
		if err := normalizePatientTreatmentDates(plan.Date, &plan.Plans[index]); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	seenPatients := map[int]bool{}
	procedureIDs := map[string]bool{}
	for _, patient := range plan.Plans {
		if patient.PatientNumber < 1 || seenPatients[patient.PatientNumber] || (patient.Severity != "high" && patient.Severity != "medium" && patient.Severity != "low") || len(patient.ProcedureIDs) > 500 || patient.StayDays < 1 || patient.StayDays > 365 || len(patient.ProcedureCounts) != len(patient.ProcedureIDs) || len(patient.ProcedurePrerequisites) > len(patient.ProcedureIDs) || len(patient.ProcedurePrerequisiteOverrides) > len(patient.ProcedureIDs) {
			writeError(w, http.StatusBadRequest, "invalid patient plan")
			return
		}
		seenPatients[patient.PatientNumber] = true
		seenProcedures := map[string]bool{}
		for _, procedureID := range patient.ProcedureIDs {
			if procedureID == "" || seenProcedures[procedureID] || patient.ProcedureCounts[procedureID] < 1 || patient.ProcedureCounts[procedureID] > 365 || patient.ProcedureCounts[procedureID] > patient.StayDays {
				writeError(w, http.StatusBadRequest, "procedure assigned more than once")
				return
			}
			seenProcedures[procedureID] = true
			procedureIDs[procedureID] = true
		}
		for targetID, prerequisiteID := range patient.ProcedurePrerequisites {
			if patient.Severity != "high" || !seenProcedures[targetID] || !seenProcedures[prerequisiteID] || targetID == prerequisiteID {
				writeError(w, http.StatusBadRequest, "invalid procedure prerequisite")
				return
			}
		}
		for targetID, overrideID := range patient.ProcedurePrerequisiteOverrides {
			if patient.Severity != "high" || !seenProcedures[targetID] {
				writeError(w, http.StatusBadRequest, "invalid procedure prerequisite override")
				return
			}
			effectiveID, hasEffective := patient.ProcedurePrerequisites[targetID]
			if overrideID == nil {
				if hasEffective {
					writeError(w, http.StatusBadRequest, "disabled prerequisite must not have an effective prerequisite")
					return
				}
			} else if *overrideID == "" || !seenProcedures[*overrideID] || *overrideID == targetID || !hasEffective || effectiveID != *overrideID {
				writeError(w, http.StatusBadRequest, "invalid procedure prerequisite override")
				return
			}
		}
		for targetID, alternatives := range patient.ProcedurePrerequisiteAlternatives {
			_, hasEffective := patient.ProcedurePrerequisites[targetID]
			_, hasOverride := patient.ProcedurePrerequisiteOverrides[targetID]
			if patient.Severity != "high" || !seenProcedures[targetID] || hasEffective || hasOverride || len(alternatives) < 2 || len(alternatives) > len(seenProcedures) {
				writeError(w, http.StatusBadRequest, "invalid procedure prerequisite alternatives")
				return
			}
			seen := map[string]bool{}
			for _, id := range alternatives {
				if !seenProcedures[id] || id == targetID || seen[id] {
					writeError(w, http.StatusBadRequest, "invalid procedure prerequisite alternatives")
					return
				}
				seen[id] = true
			}
		}
		if _, err := allocatePrerequisiteCounts(patient); err != nil {
			writeError(w, http.StatusUnprocessableEntity, "not enough prerequisite sessions assigned")
			return
		}
	}
	if plan.SelectedPatientNumber != nil && !seenPatients[*plan.SelectedPatientNumber] {
		writeError(w, http.StatusBadRequest, "selected patient is not in the plan")
		return
	}
	tx, err := s.db.BeginTx(r.Context(), pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save patient plans")
		return
	}
	defer tx.Rollback(r.Context())
	if _, err = tx.Exec(r.Context(), "SELECT pg_advisory_xact_lock(hashtext('clinic-schedule-room-appointments'))"); err != nil {
		writeError(w, http.StatusInternalServerError, "could not lock appointment changes")
		return
	}
	if plan.PlanID == "" {
		planID, resolveErr := planIDForDate(r.Context(), tx, plan.Date)
		if errors.Is(resolveErr, pgx.ErrNoRows) {
			name := strings.TrimSpace(plan.Name)
			if name == "" {
				name = "План лечения"
			}
			if len([]rune(name)) > 160 {
				writeError(w, http.StatusBadRequest, "plan name is too long")
				return
			}
			if err := tx.QueryRow(r.Context(), `INSERT INTO day_plans(schedule_date,revision,selected_patient_number,name)
				VALUES($1,0,NULL,$2) RETURNING plan_id::text`, day, name).Scan(&plan.PlanID); err != nil {
				writeError(w, http.StatusInternalServerError, "could not create patient plan")
				return
			}
			plan.Name = name
		} else if resolveErr != nil {
			if errors.Is(resolveErr, errAmbiguousPlanDate) {
				writeError(w, http.StatusConflict, resolveErr.Error())
				return
			}
			writeError(w, http.StatusInternalServerError, "could not resolve patient plan")
			return
		} else {
			plan.PlanID = planID
		}
	}
	existingPlan, existingErr := loadDayPlanByID(r.Context(), tx, plan.PlanID)
	if errors.Is(existingErr, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "treatment plan was not found")
		return
	}
	if existingErr != nil {
		writeError(w, http.StatusInternalServerError, "could not load patient plan")
		return
	}
	if existingPlan.Date != plan.Date {
		writeError(w, http.StatusConflict, "the plan date is immutable; create a separate plan instead")
		return
	}
	if plan.Name == "" {
		plan.Name = existingPlan.Name
	}
	plan.Name = strings.TrimSpace(plan.Name)
	if len([]rune(plan.Name)) > 160 {
		writeError(w, http.StatusBadRequest, "plan name is too long")
		return
	}
	existingCourseIDs := make(map[int]string, len(existingPlan.Plans))
	for _, patient := range existingPlan.Plans {
		existingCourseIDs[patient.PatientNumber] = patient.CourseID
	}
	for index := range plan.Plans {
		plan.Plans[index].CourseKey = plan.PlanID
		plan.Plans[index].CourseID = existingCourseIDs[plan.Plans[index].PatientNumber]
	}
	if _, err := tx.Exec(r.Context(), "SELECT pg_advisory_xact_lock(hashtext($1))", plan.PlanID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not lock patient plan")
		return
	}
	var currentRevision int
	err = tx.QueryRow(r.Context(), "SELECT revision FROM day_plans WHERE plan_id=$1 FOR UPDATE", plan.PlanID).Scan(&currentRevision)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not check patient plan revision")
		return
	}
	if currentRevision > 0 {
		existing, loadErr := loadDayPlanByID(r.Context(), tx, plan.PlanID)
		if loadErr != nil {
			writeError(w, http.StatusInternalServerError, "could not compare patient plans")
			return
		}
		if equalDayPlanContents(existing, plan) {
			writeJSON(w, http.StatusOK, existing)
			return
		}
	}
	if currentRevision != plan.Revision {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "patient plan changed; reload before saving"})
		return
	}
	// Existing absences and protected appointments must stay within the patient's range.
	for _, patient := range plan.Plans {
		if patient.CourseID != "" {
			var incompatible bool
			if err := tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM patient_absences
				WHERE course_id=$1 AND (from_date < $2 OR to_date > $3))`, patient.CourseID, patient.ArrivalDate, patient.DepartureDate).Scan(&incompatible); err != nil {
				writeError(w, 500, "could not validate existing absences")
				return
			}
			if incompatible {
				writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("patient %d treatment range must include all saved absences; update the conflicting absence first", patient.PatientNumber))
				return
			}
		}
		arrival, _ := parseISODate(patient.ArrivalDate)
		departure, _ := parseISODate(patient.DepartureDate)
		arrivalStart := time.Date(arrival.Year(), arrival.Month(), arrival.Day(), 0, 0, 0, 0, time.Local)
		departureEnd := time.Date(departure.Year(), departure.Month(), departure.Day(), 0, 0, 0, 0, time.Local).AddDate(0, 0, 1)
		if patient.CourseID == "" {
			continue
		}
		var incompatible bool
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM appointments a
				WHERE a.status='scheduled' AND a.source_course_id=$1 AND NOT a.is_additional
			AND (a.start_at < $2 OR a.start_at >= $3) AND (NOT a.generated_by_planner OR a.manually_modified))`, patient.CourseID, arrivalStart, departureEnd).Scan(&incompatible); err != nil {
			writeError(w, 500, "could not validate protected appointments")
			return
		}
		if incompatible {
			writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("patient %d treatment range must include all protected appointments", patient.PatientNumber))
			return
		}
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM appointments a
				WHERE a.source_course_id=$1 AND a.status='scheduled' AND a.is_additional
				AND NOT (a.source_procedure_id = ANY($2::text[])))`, patient.CourseID, patient.ProcedureIDs).Scan(&incompatible); err != nil {
			writeError(w, http.StatusInternalServerError, "could not validate additional course sessions")
			return
		}
		if incompatible {
			writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("patient %d has additional sessions for procedures removed from the course; keep those procedures or cancel the additional sessions first", patient.PatientNumber))
			return
		}
	}
	procedureIDList := make([]string, 0, len(procedureIDs))
	for procedureID := range procedureIDs {
		procedureIDList = append(procedureIDList, procedureID)
	}
	procedureRelaxing := map[string]bool{}
	procedureOptional := map[string]bool{}
	procedureRows, err := tx.Query(r.Context(), "SELECT id,is_relaxing,is_optional FROM procedures WHERE id=ANY($1)", procedureIDList)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not validate patient procedures")
		return
	}
	for procedureRows.Next() {
		var id string
		var isRelaxing, isOptional bool
		if err := procedureRows.Scan(&id, &isRelaxing, &isOptional); err != nil {
			procedureRows.Close()
			writeError(w, http.StatusInternalServerError, "could not validate patient procedures")
			return
		}
		procedureRelaxing[id] = isRelaxing
		procedureOptional[id] = isOptional
	}
	if err := procedureRows.Err(); err != nil {
		procedureRows.Close()
		writeError(w, http.StatusInternalServerError, "could not validate patient procedures")
		return
	}
	procedureRows.Close()
	if len(procedureRelaxing) != len(procedureIDList) {
		writeError(w, http.StatusBadRequest, "unknown procedure in patient plan")
		return
	}
	for _, patient := range plan.Plans {
		for targetID, prerequisiteID := range patient.ProcedurePrerequisites {
			if procedureOptional[targetID] || procedureOptional[prerequisiteID] || !procedureRelaxing[prerequisiteID] || procedureRelaxing[targetID] {
				writeError(w, http.StatusUnprocessableEntity, "prerequisite must be a relaxing procedure")
				return
			}
		}
		for targetID, overrideID := range patient.ProcedurePrerequisiteOverrides {
			if procedureRelaxing[targetID] || (overrideID != nil && (procedureOptional[targetID] || procedureOptional[*overrideID] || !procedureRelaxing[*overrideID])) {
				writeError(w, http.StatusUnprocessableEntity, "prerequisite override must target a non-relaxing procedure and reference a relaxing procedure")
				return
			}
		}
		for targetID, alternatives := range patient.ProcedurePrerequisiteAlternatives {
			if procedureOptional[targetID] || procedureRelaxing[targetID] {
				writeError(w, http.StatusUnprocessableEntity, "prerequisite alternatives must target a mandatory non-relaxing procedure")
				return
			}
			for _, id := range alternatives {
				if procedureOptional[id] || !procedureRelaxing[id] {
					writeError(w, http.StatusUnprocessableEntity, "prerequisite alternatives must be mandatory relaxing procedures")
					return
				}
			}
		}
	}
	retainedPatients := make(map[int]bool, len(plan.Plans))
	for _, patient := range plan.Plans {
		retainedPatients[patient.PatientNumber] = true
	}
	removedPatients := make([]patientPlan, 0)
	for _, patient := range existingPlan.Plans {
		if !retainedPatients[patient.PatientNumber] {
			removedPatients = append(removedPatients, patient)
		}
	}
	if len(removedPatients) > 0 {
		legacyDateIsUnique, identityErr := planDateHasSinglePlan(r.Context(), tx, day)
		if identityErr != nil {
			writeError(w, http.StatusInternalServerError, "could not check legacy patient appointments")
			return
		}
		for _, patient := range removedPatients {
			if err := removeAppointmentsForRemovedPatient(r.Context(), tx, plan.PlanID, plan.Date, patient, legacyDateIsUnique); err != nil {
				if errors.Is(err, errProtectedPatientAppointments) {
					writeError(w, http.StatusUnprocessableEntity, err.Error())
				} else {
					writeError(w, http.StatusInternalServerError, "could not reconcile removed patient appointments")
				}
				return
			}
		}
	}
	plan.Revision++
	_, err = tx.Exec(r.Context(), "UPDATE day_plans SET revision=$2,selected_patient_number=$3,name=$4,updated_at=now() WHERE plan_id=$1", plan.PlanID, plan.Revision, plan.SelectedPatientNumber, plan.Name)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save patient plan")
		return
	}
	for index := range plan.Plans {
		patient := &plan.Plans[index]
		// Update patients in place. Deleting and reinserting the whole plan would
		// cascade-delete absences for patients who remain in treatment.
		if err = tx.QueryRow(r.Context(), `INSERT INTO day_plan_patients(plan_id,schedule_date,patient_number,severity,stay_days,arrival_date,discharge_date)
			VALUES($1,$2,$3,$4,$5,$6,$7)
			ON CONFLICT(plan_id,patient_number) DO UPDATE SET severity=EXCLUDED.severity,stay_days=EXCLUDED.stay_days,arrival_date=EXCLUDED.arrival_date,discharge_date=EXCLUDED.discharge_date
			RETURNING course_id::text`, plan.PlanID, day, patient.PatientNumber, patient.Severity, patient.StayDays, patient.ArrivalDate, patient.DepartureDate).Scan(&patient.CourseID); err != nil {
			writeError(w, http.StatusInternalServerError, "could not save patient")
			return
		}
		if _, err = tx.Exec(r.Context(), "DELETE FROM day_plan_items WHERE course_id=$1", patient.CourseID); err != nil {
			writeError(w, 500, "could not replace patient procedures")
			return
		}
		for index, procedureID := range patient.ProcedureIDs {
			var prerequisiteID any
			if value := patient.ProcedurePrerequisites[procedureID]; value != "" {
				prerequisiteID = value
			}
			overrideID, overrideSet := patient.ProcedurePrerequisiteOverrides[procedureID]
			if _, err = tx.Exec(r.Context(), "INSERT INTO day_plan_items(course_id,schedule_date,patient_number,procedure_id,position,session_count,prerequisite_procedure_id,prerequisite_override_set,prerequisite_override_id,prerequisite_alternative_ids) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,COALESCE($10::text[],'{}'))", patient.CourseID, day, patient.PatientNumber, procedureID, index, patient.ProcedureCounts[procedureID], prerequisiteID, overrideSet, overrideID, patient.ProcedurePrerequisiteAlternatives[procedureID]); err != nil {
				writeError(w, http.StatusInternalServerError, "could not save patient procedures")
				return
			}
		}
	}
	patientNumbers := make([]int, 0, len(plan.Plans))
	for _, patient := range plan.Plans {
		patientNumbers = append(patientNumbers, patient.PatientNumber)
	}
	if _, err = tx.Exec(r.Context(), "DELETE FROM day_plan_patients WHERE plan_id=$1 AND NOT (patient_number=ANY($2::integer[]))", plan.PlanID, patientNumbers); err != nil {
		writeError(w, 500, "could not reconcile patient plans")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusConflict, "patient plan changed concurrently")
		return
	}
	saved, err := loadDayPlanByID(r.Context(), s.db, plan.PlanID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "plan was saved but could not be reloaded")
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

// removeAppointmentsForRemovedPatient prevents calendar rows from becoming
// detached from a deleted course and later being adopted by a new course that
// happens to reuse the same patient number. Automatic, untouched planner rows
// are removed; active manual/protected rows must be resolved explicitly first.
// Cancelled history is retained but detached from the plan/course identity.
var errProtectedPatientAppointments = errors.New("protected calendar appointments prevent patient removal")

func removeAppointmentsForRemovedPatient(ctx context.Context, tx pgx.Tx, planID, planDate string, patient patientPlan, legacyDateIsUnique bool) error {
	rows, err := tx.Query(ctx, `SELECT id,status,generated_by_planner,manually_modified
		FROM appointments
		WHERE (NULLIF($1,'') IS NOT NULL AND source_course_id=NULLIF($1,'')::uuid)
			OR (source_plan_id=$2 AND source_course_id IS NULL AND patient_number=$3)
			OR ($4::boolean AND source_plan_id IS NULL AND source_course_id IS NULL AND source_plan_date=$5::date AND patient_number=$3)
		ORDER BY id FOR UPDATE`, patient.CourseID, planID, patient.PatientNumber, legacyDateIsUnique, planDate)
	if err != nil {
		return fmt.Errorf("could not inspect appointments for patient %d", patient.PatientNumber)
	}
	type removedPatientAppointment struct {
		id                 string
		status             string
		generatedByPlanner bool
		manuallyModified   bool
	}
	appointments := make([]removedPatientAppointment, 0)
	for rows.Next() {
		var item removedPatientAppointment
		if err := rows.Scan(&item.id, &item.status, &item.generatedByPlanner, &item.manuallyModified); err != nil {
			rows.Close()
			return fmt.Errorf("could not inspect appointments for patient %d", patient.PatientNumber)
		}
		appointments = append(appointments, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("could not inspect appointments for patient %d", patient.PatientNumber)
	}
	rows.Close()

	for _, item := range appointments {
		if item.status != "cancelled" && (!item.generatedByPlanner || item.manuallyModified) {
			return fmt.Errorf("%w: patient %d has protected calendar appointments; cancel or move them before removing the patient", errProtectedPatientAppointments, patient.PatientNumber)
		}
		if item.status != "cancelled" && item.generatedByPlanner && !item.manuallyModified {
			if _, err := tx.Exec(ctx, "DELETE FROM appointments WHERE id=$1", item.id); err != nil {
				return fmt.Errorf("could not remove automatic appointments for patient %d", patient.PatientNumber)
			}
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE appointments SET source_plan_date=NULL,source_plan_id=NULL,source_course_id=NULL,updated_at=now() WHERE id=$1`, item.id); err != nil {
			return fmt.Errorf("could not detach cancelled appointment history for patient %d", patient.PatientNumber)
		}
	}
	return nil
}

func (s *server) getSettings(w http.ResponseWriter, r *http.Request) {
	value, err := loadSettings(r.Context(), s.db)
	if err != nil {
		writeError(w, 500, "could not load settings")
		return
	}
	writeJSON(w, 200, value)
}

func (s *server) saveSettings(w http.ResponseWriter, r *http.Request) {
	var value settings
	if !decode(w, r, &value) {
		return
	}
	if (value.TimeStepMinutes != 5 && value.TimeStepMinutes != 10 && value.TimeStepMinutes != 15 && value.TimeStepMinutes != 30) || value.DisplayStartHour < 0 || value.DisplayStartHour > 23 || value.DisplayEndHour <= value.DisplayStartHour || value.DisplayEndHour > 24 || !validWorkWeek(value.WorkWeek) {
		writeError(w, 400, "invalid calendar settings")
		return
	}
	weekJSON, err := json.Marshal(value.WorkWeek)
	if err != nil {
		writeError(w, 400, "invalid work week")
		return
	}
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "could not start settings transaction")
		return
	}
	defer tx.Rollback(r.Context())
	if _, err = tx.Exec(r.Context(), "SELECT pg_advisory_xact_lock(hashtext('clinic-schedule-room-appointments'))"); err != nil {
		writeError(w, 500, "could not lock schedule changes")
		return
	}
	if _, err = tx.Exec(r.Context(), "UPDATE calendar_settings SET time_step_minutes=$1,display_start_hour=$2,display_end_hour=$3,work_week=$4::jsonb WHERE id=1", value.TimeStepMinutes, value.DisplayStartHour, value.DisplayEndHour, string(weekJSON)); err != nil {
		writeError(w, 500, "could not save settings")
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, 409, "settings changed concurrently; retry saving")
		return
	}
	writeJSON(w, 200, value)
}

func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeError(w, 400, "invalid request body")
		return false
	}
	return true
}
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func validAppointment(item appointment) bool {
	start, err1 := time.Parse("2006-01-02T15:04", item.StartAt)
	end, err2 := time.Parse("2006-01-02T15:04", item.EndAt)
	if err1 != nil || err2 != nil {
		return false
	}
	endsAtMidnight := end.Equal(start.Truncate(24*time.Hour).AddDate(0, 0, 1))
	return item.ID != "" && strings.TrimSpace(item.Title) != "" && len([]rune(item.Title)) <= 512 && start.Before(end) && (sameCalendarDate(start, end) || endsAtMidnight) && validColor(item.Color) && (item.Status == "" || item.Status == "scheduled" || item.Status == "cancelled") && len([]rune(item.Description)) <= 1000
}
func validColor(color string) bool {
	return color == "blue" || color == "teal" || color == "orange" || color == "purple"
}

func unscheduledProcedureDetails(plans []patientPlan, procedures map[string]procedure, appointments []appointment, protected map[int]map[string]int, configuration settings, absences map[int]map[string]bool) []unscheduledProcedure {
	scheduled := map[int]map[string]int{}
	for patientNumber, counts := range protected {
		scheduled[patientNumber] = map[string]int{}
		for procedureID, count := range counts {
			scheduled[patientNumber][procedureID] = count
		}
	}
	for _, item := range appointments {
		if item.PatientNumber == nil {
			continue
		}
		if scheduled[*item.PatientNumber] == nil {
			scheduled[*item.PatientNumber] = map[string]int{}
		}
		scheduled[*item.PatientNumber][item.ProcedureID]++
	}
	details := []unscheduledProcedure{}
	for _, plan := range plans {
		for _, procedureID := range plan.ProcedureIDs {
			// The remainder describes mandatory demand only. Optional sessions
			// are accounted for separately, after the mandatory search.
			if procedures[procedureID].IsOptional {
				continue
			}
			requested := plan.ProcedureCounts[procedureID]
			completed := scheduled[plan.PatientNumber][procedureID]
			if missing := requested - completed; missing > 0 {
				p := procedures[procedureID]
				code, reason, recommendation := explainUnscheduledProcedure(plan, p, requested, configuration, absences[plan.PatientNumber])
				if prerequisiteID := plan.ProcedurePrerequisites[procedureID]; plan.Severity == "high" && prerequisiteID != "" {
					requiredRelaxing := 0
					for targetID, linkedRelaxing := range plan.ProcedurePrerequisites {
						if linkedRelaxing == prerequisiteID {
							requiredRelaxing += plan.ProcedureCounts[targetID]
						}
					}
					if scheduled[plan.PatientNumber][prerequisiteID] < requiredRelaxing {
						code = "prerequisite"
						reason = fmt.Sprintf("Недостаточно сеансов обязательной расслабляющей процедуры «%s» перед «%s».", procedures[prerequisiteID].Name, p.Name)
						recommendation = "Освободите время для обязательной расслабляющей процедуры перед сложной процедурой в тот же день."
					}
				}
				details = append(details, unscheduledProcedure{
					PatientNumber:  plan.PatientNumber,
					ProcedureID:    procedureID,
					ProcedureName:  procedures[procedureID].Name,
					Requested:      requested,
					Scheduled:      completed,
					Missing:        missing,
					ReasonCode:     code,
					Reason:         reason,
					Recommendation: recommendation,
				})
			}
		}
	}
	return details
}

// Explanations are conservative: only name a specific limiting rule when it
// alone proves that the requested number cannot fit. Otherwise report capacity.
func explainUnscheduledProcedure(plan patientPlan, p procedure, requested int, configuration settings, absent map[string]bool) (code, reason, recommendation string) {
	arrival, valid := parseISODate(plan.ArrivalDate)
	if !valid {
		return "capacity", "Не удалось разместить все сеансы в доступных временных окнах.", "Освободите время пациента или кабинета либо увеличьте период лечения."
	}
	workingDays := []time.Time{}
	availableDays := []time.Time{}
	for offset := 0; offset < plan.StayDays; offset++ {
		day := arrival.AddDate(0, 0, offset)
		work := configuration.dayAt(day)
		if !work.Open {
			continue
		}
		start, _ := minutesFromClock(work.Start)
		end, _ := minutesFromClock(work.End)
		if end-start < p.DurationMinutes+p.PreparationMinutes {
			continue
		}
		workingDays = append(workingDays, day)
		if !absent[day.Format("2006-01-02")] {
			availableDays = append(availableDays, day)
		}
	}
	if len(workingDays) == 0 {
		return "working_days", "Нет рабочих дней, достаточно длинных для этой процедуры.", "Измените рабочие часы или период лечения пациента."
	}
	if len(availableDays) == 0 {
		return "absence", "Все подходящие рабочие дни попадают на отсутствие пациента.", "Измените даты лечения или период отсутствия пациента."
	}
	maxSessions := func(days []time.Time, interval, weekly int) int {
		selected := []time.Time{}
		for _, day := range days {
			if len(selected) > 0 && calendarDayNumber(day)-calendarDayNumber(selected[len(selected)-1]) < int64(interval) {
				continue
			}
			if courseWeeklyAllowed(day, selected, weekly) {
				selected = append(selected, day)
			}
		}
		return len(selected)
	}
	if requested > maxSessions(workingDays, p.MinIntervalDays, p.DefaultWeeklyCount) {
		if requested <= maxSessions(workingDays, 1, p.DefaultWeeklyCount) {
			return "interval", fmt.Sprintf("Перерыв %d дн. между сеансами не позволяет разместить весь курс.", p.MinIntervalDays-1), "Сократите перерыв между процедурами или увеличьте период лечения."
		}
		if requested <= maxSessions(workingDays, p.MinIntervalDays, 7) {
			return "weekly_limit", fmt.Sprintf("Лимит %d сеансов за 7 дней не позволяет разместить весь курс.", p.DefaultWeeklyCount), "Увеличьте недельную частоту или продолжительность курса."
		}
		return "working_days", "Для указанного количества сеансов недостаточно рабочих дней.", "Продлите период лечения или добавьте рабочие дни."
	}
	if requested > maxSessions(availableDays, p.MinIntervalDays, p.DefaultWeeklyCount) {
		return "absence", "Отсутствие пациента сокращает число доступных дней для курса.", "Измените период лечения или пересмотрите дни отсутствия."
	}
	return "capacity", "Поиск не нашёл подходящего размещения с учётом других процедур и занятости кабинетов. Это не доказательство невозможности.", "Проверьте занятость и ограничения курса."
}

func (s *server) generate(w http.ResponseWriter, r *http.Request) {
	s.generateSchedule(w, r, "replace")
}

func (s *server) supplement(w http.ResponseWriter, r *http.Request) {
	s.generateSchedule(w, r, "supplement")
}

func (s *server) generateSchedule(w http.ResponseWriter, r *http.Request, operation string) {
	var input scheduleRequest
	if !decode(w, r, &input) {
		return
	}
	if operation == "supplement" && len(input.PreserveAppointmentIDs) > 0 {
		writeError(w, http.StatusBadRequest, "manual appointment selection is only supported when replacing a schedule")
		return
	}
	if operation == "supplement" && input.PlanID == "" {
		writeError(w, http.StatusBadRequest, "planId is required to supplement a treatment plan")
		return
	}
	if s.previewOnly && !input.Preview {
		writeError(w, http.StatusForbidden, "read-only preview server requires preview=true")
		return
	}
	if !input.Preview && input.SnapshotToken == "" {
		writeError(w, http.StatusPreconditionRequired, "a current preview snapshotToken is required before applying a schedule")
		return
	}
	day, validDate := parseISODate(input.Date)
	if input.PlanID == "" && !validDate {
		writeError(w, 400, "invalid schedule request")
		return
	}
	if input.PlanID != "" && input.Date != "" && !validDate {
		writeError(w, 400, "date must be YYYY-MM-DD")
		return
	}
	ctx := r.Context()
	txOptions := pgx.TxOptions{IsoLevel: pgx.Serializable}
	if input.Preview {
		// Preview must be safe against the working database: all reads use one
		// consistent snapshot and every attempted write is rejected by Postgres.
		txOptions.AccessMode = pgx.ReadOnly
	}
	var tx pgx.Tx
	var cleanup func()
	var err error
	if input.Preview {
		tx, err = s.db.BeginTx(ctx, txOptions)
		if err != nil {
			writeError(w, 500, "could not start schedule transaction")
			return
		}
		defer tx.Rollback(context.Background())
	} else {
		tx, cleanup, err = beginScheduleWriteTx(ctx, s.db, txOptions)
		if err != nil {
			writeError(w, 500, "could not start schedule transaction")
			return
		}
		defer cleanup()
	}
	if input.PlanID == "" {
		planID, resolveErr := planIDForDate(ctx, tx, input.Date)
		if errors.Is(resolveErr, errAmbiguousPlanDate) {
			writeError(w, http.StatusConflict, resolveErr.Error())
			return
		}
		if errors.Is(resolveErr, pgx.ErrNoRows) {
			// A date with no saved plan remains a validation error below; never
			// create or guess a plan as a side effect of schedule generation.
		} else if resolveErr != nil {
			writeError(w, 500, "could not resolve patient plan")
			return
		} else {
			input.PlanID = planID
		}
	}
	if !input.Preview && input.PlanID != "" {
		if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", input.PlanID); err != nil {
			writeError(w, 500, "could not lock schedule")
			return
		}
	}
	var plan dayPlan
	if input.PlanID != "" {
		plan, err = loadDayPlanByID(ctx, tx, input.PlanID)
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "treatment plan was not found")
			return
		}
		if err != nil {
			writeError(w, 500, "could not load patient plans")
			return
		}
		if input.Date != "" && input.Date != plan.Date {
			writeError(w, http.StatusConflict, "date does not match planId")
			return
		}
		input.Date = plan.Date
		day, _ = parseISODate(plan.Date)
	} else {
		plan = dayPlan{Date: input.Date, Plans: []patientPlan{}}
	}
	windowStart := day
	windowEndExclusive := day
	for index := range plan.Plans {
		patient := &plan.Plans[index]
		if err := normalizePatientTreatmentDates(input.Date, patient); err != nil {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		patient.CourseKey = input.PlanID
		arrival, _ := parseISODate(patient.ArrivalDate)
		departure, _ := parseISODate(patient.DepartureDate)
		if index == 0 || arrival.Before(windowStart) {
			windowStart = arrival
		}
		if index == 0 || !departure.AddDate(0, 0, 1).Before(windowEndExclusive) {
			windowEndExclusive = departure.AddDate(0, 0, 1)
		}
	}
	for index := range plan.Plans {
		arrival, _ := parseISODate(plan.Plans[index].ArrivalDate)
		plan.Plans[index].StartOffset = int(calendarDayNumber(arrival) - calendarDayNumber(windowStart))
	}
	legacyDateIsUnique := false
	planAppointments := []appointment{}
	removedAppointments := []appointment{}
	preservedAppointments := []appointment{}
	if input.PlanID != "" {
		legacyDateIsUnique, err = planDateHasSinglePlan(ctx, tx, day)
		if err != nil {
			writeError(w, 500, "could not check legacy plan identity")
			return
		}
		planAppointments, err = loadPlanAppointments(ctx, tx, input.PlanID, day, legacyDateIsUnique)
		if err != nil {
			writeError(w, 500, "could not load existing plan appointments")
			return
		}
	}
	occupiedQuery := "SELECT id,start_at,end_at,patient_number,COALESCE(source_procedure_id,''),COALESCE(source_plan_id::text, to_char(source_plan_date,'YYYY-MM-DD'),''),room FROM appointments WHERE status <> 'cancelled' AND ((start_at >= $1 AND start_at < $2) OR source_plan_id=NULLIF($3,'')::uuid)"
	occupiedArgs := []any{windowStart.AddDate(0, 0, -365), windowEndExclusive, input.PlanID}
	occupiedRows, err := tx.Query(ctx, occupiedQuery, occupiedArgs...)
	if err != nil {
		writeError(w, 500, "could not load existing appointments")
		return
	}
	occupied := make([]timeSlot, 0)
	for occupiedRows.Next() {
		var slot timeSlot
		if err = occupiedRows.Scan(&slot.id, &slot.start, &slot.end, &slot.patient, &slot.procedureID, &slot.sourcePlanDate, &slot.room); err != nil {
			occupiedRows.Close()
			writeError(w, 500, "could not read existing appointments")
			return
		}
		slot.start = time.Date(slot.start.Year(), slot.start.Month(), slot.start.Day(), slot.start.Hour(), slot.start.Minute(), 0, 0, time.Local)
		slot.end = time.Date(slot.end.Year(), slot.end.Month(), slot.end.Day(), slot.end.Hour(), slot.end.Minute(), 0, 0, time.Local)
		occupied = append(occupied, slot)
	}
	if err = occupiedRows.Err(); err != nil {
		occupiedRows.Close()
		writeError(w, 500, "could not read existing appointments")
		return
	}
	occupiedRows.Close()
	rows, err := tx.Query(ctx, "SELECT id,name,duration_minutes,preparation_minutes,is_relaxing,min_interval_days,default_weekly_count,default_session_count,room,COALESCE(default_prerequisite_id,''),is_optional FROM procedures")
	if err != nil {
		writeError(w, 500, "could not load procedures")
		return
	}
	procedureMap := map[string]procedure{}
	for rows.Next() {
		var p procedure
		if err = rows.Scan(&p.ID, &p.Name, &p.DurationMinutes, &p.PreparationMinutes, &p.IsRelaxing, &p.MinIntervalDays, &p.DefaultWeeklyCount, &p.DefaultSessionCount, &p.Room, &p.DefaultPrerequisiteID, &p.IsOptional); err != nil {
			rows.Close()
			writeError(w, 500, "could not load procedures")
			return
		}
		procedureMap[p.ID] = p
	}
	rows.Close()
	totalSessions := 0
	for _, patient := range plan.Plans {
		for _, procedureID := range patient.ProcedureIDs {
			totalSessions += patient.ProcedureCounts[procedureID]
		}
	}
	if totalSessions == 0 {
		writeError(w, http.StatusUnprocessableEntity, "no procedures assigned to patients")
		return
	}
	fullPlans := catalogOptionalPlans(plan.Plans, procedureMap)
	fullByPatient := map[int]patientPlan{}
	fullByCourse := map[string]bool{}
	for _, patient := range fullPlans {
		fullByPatient[patient.PatientNumber] = patient
		fullByCourse[patient.CourseID] = true
	}
	for _, existing := range planAppointments {
		if existing.SourcePlanID != "" && existing.SourcePlanID != input.PlanID {
			writeError(w, http.StatusConflict, "existing appointment plan UUID does not match the selected plan")
			return
		}
		if existing.SourceCourseID != "" {
			patient, exists := patientPlan{}, false
			if existing.PatientNumber != nil {
				patient, exists = fullByPatient[*existing.PatientNumber]
			}
			if !fullByCourse[existing.SourceCourseID] || !exists || patient.CourseID != existing.SourceCourseID {
				writeError(w, http.StatusConflict, "existing appointment course UUID does not match the selected plan and patient")
				return
			}
		}
	}
	selectableAppointments := []appointment{}
	selectedAppointmentIDs := []string{}
	if operation == "supplement" {
		for _, existing := range planAppointments {
			if existing.Status == "scheduled" {
				preservedAppointments = append(preservedAppointments, existing)
			}
		}
	} else {
		for _, existing := range planAppointments {
			if existing.Status == "cancelled" {
				// Cancellation history is never offered for deletion or re-planning.
				preservedAppointments = append(preservedAppointments, existing)
				continue
			}
			if existing.GeneratedByPlanner && !existing.ManuallyModified {
				removedAppointments = append(removedAppointments, existing)
				continue
			}
			if selectableManualAppointment(existing, fullByPatient, procedureMap) {
				selectableAppointments = append(selectableAppointments, existing)
			} else {
				// An unidentifiable manual booking remains protected by default.
				preservedAppointments = append(preservedAppointments, existing)
			}
		}
		candidateIDs := make(map[string]bool, len(selectableAppointments))
		for _, candidate := range selectableAppointments {
			candidateIDs[candidate.ID] = true
		}
		if input.PreserveAppointmentIDs == nil {
			for _, candidate := range selectableAppointments {
				selectedAppointmentIDs = append(selectedAppointmentIDs, candidate.ID)
			}
		} else {
			seen := make(map[string]bool, len(input.PreserveAppointmentIDs))
			for _, id := range input.PreserveAppointmentIDs {
				if id == "" || seen[id] {
					writeError(w, http.StatusBadRequest, "manual appointment selection contains an empty or duplicate ID")
					return
				}
				if !candidateIDs[id] {
					writeError(w, http.StatusConflict, "manual appointment selection is stale; request a fresh preview")
					return
				}
				seen[id] = true
				selectedAppointmentIDs = append(selectedAppointmentIDs, id)
			}
		}
		sort.Strings(selectedAppointmentIDs)
		selectedSet := make(map[string]bool, len(selectedAppointmentIDs))
		for _, id := range selectedAppointmentIDs {
			selectedSet[id] = true
		}
		for _, candidate := range selectableAppointments {
			if selectedSet[candidate.ID] {
				preservedAppointments = append(preservedAppointments, candidate)
			} else {
				removedAppointments = append(removedAppointments, candidate)
			}
		}
	}
	removedIDs := make(map[string]bool, len(removedAppointments))
	for _, item := range removedAppointments {
		removedIDs[item.ID] = true
	}
	if len(removedIDs) > 0 {
		remaining := occupied[:0]
		for _, slot := range occupied {
			if !removedIDs[slot.id] {
				remaining = append(remaining, slot)
			}
		}
		occupied = remaining
	}
	mandatory, optionalRequested, err := mandatoryCoursePlans(fullPlans)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if totalSessions-optionalRequested > 3000 {
		writeError(w, 400, "too many sessions in one treatment plan (maximum 3000)")
		return
	}
	if totalSessions == optionalRequested {
		writeError(w, http.StatusUnprocessableEntity, "no mandatory procedures assigned to patients")
		return
	}
	absences, err := loadAbsenceDays(ctx, tx, input.PlanID)
	if err != nil {
		writeError(w, 500, "could not load patient absences")
		return
	}
	settingsValue, err := loadSettings(ctx, tx)
	if err != nil {
		writeError(w, 500, "could not load calendar settings")
		return
	}
	snapshotPlan := plan
	snapshotPlan.Plans = fullPlans
	snapshotToken, err := scheduleSnapshotToken(ctx, tx, snapshotPlan, operation, legacyDateIsUnique, planAppointments, selectedAppointmentIDs, windowStart, windowEndExclusive, procedureMap, settingsValue, absences)
	if err != nil {
		writeError(w, 500, "could not build schedule preview snapshot")
		return
	}
	var cachedResult *scheduleResponse
	if !input.Preview {
		confirmed, ok := s.schedulePreviews.lookup(input.SnapshotToken, snapshotToken)
		if !ok {
			writeError(w, http.StatusConflict, "schedule changed after preview; review a fresh preview before applying")
			return
		}
		if confirmed.SelectionRequired {
			writeError(w, http.StatusConflict, confirmed.applyRejection)
			return
		}
		cachedResult = &confirmed
	}
	if !input.Preview && operation == "replace" && len(removedAppointments) > 0 {
		removedIDsForDelete := make([]string, 0, len(removedAppointments))
		for _, item := range removedAppointments {
			removedIDsForDelete = append(removedIDsForDelete, item.ID)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM appointments WHERE id=ANY($1::text[])`, removedIDsForDelete); err != nil {
			writeError(w, 500, "could not replace generated schedule")
			return
		}
	}
	plan.Plans = mandatory
	warnings := courseWarnings(plan.Plans, procedureMap)
	type protectedAppointment struct {
		id             string
		patient        *int
		title          string
		procedureID    *string
		sourcePlanID   string
		sourceCourseID string
		startAt        time.Time
		endAt          time.Time
		optional       bool
		isAdditional   bool
		room           string
	}
	protected := []protectedAppointment{}
	for _, existing := range planAppointments {
		if existing.Status != "scheduled" || removedIDs[existing.ID] || (operation == "replace" && existing.GeneratedByPlanner && !existing.ManuallyModified) {
			continue
		}
		startAt, parseErr := time.ParseInLocation("2006-01-02T15:04", existing.StartAt, time.Local)
		if parseErr != nil {
			writeError(w, http.StatusConflict, "an existing appointment has an invalid start time")
			return
		}
		endAt, parseErr := time.ParseInLocation("2006-01-02T15:04", existing.EndAt, time.Local)
		if parseErr != nil {
			writeError(w, http.StatusConflict, "an existing appointment has an invalid end time")
			return
		}
		var procedureID *string
		if existing.ProcedureID != "" {
			value := existing.ProcedureID
			procedureID = &value
		}
		protected = append(protected, protectedAppointment{
			id: existing.ID, patient: existing.PatientNumber, title: existing.Title,
			procedureID: procedureID, sourcePlanID: existing.SourcePlanID,
			sourceCourseID: existing.SourceCourseID, startAt: startAt, endAt: endAt,
			optional: existing.Optional, isAdditional: existing.IsAdditional, room: existing.Room,
		})
	}
	protectedAppointments := []appointment{}
	for _, kept := range protected {
		if kept.isAdditional && (kept.patient == nil || kept.procedureID == nil) {
			writeError(w, http.StatusConflict, "an additional course session has no patient or procedure link")
			return
		}
		if kept.patient == nil || kept.procedureID == nil {
			continue // Legacy unlinked records are associated below if possible.
		}
		p, patientExists := fullByPatient[*kept.patient]
		if !patientExists {
			continue
		}
		if (kept.sourcePlanID != "" && kept.sourcePlanID != input.PlanID) || (kept.sourceCourseID != "" && kept.sourceCourseID != p.CourseID) {
			writeError(w, http.StatusConflict, "existing appointment has a course UUID that does not match the selected plan and patient")
			return
		}
		proc, known := procedureMap[*kept.procedureID]
		if !known || p.ProcedureCounts[proc.ID] <= 0 || proc.IsOptional != kept.optional {
			writeError(w, http.StatusConflict, "protected session conflicts with current course assignments")
			return
		}
		protectedAppointments = append(protectedAppointments, appointment{ID: kept.id, PatientNumber: kept.patient, ProcedureID: proc.ID, SourcePlanDate: input.Date, SourcePlanID: input.PlanID, SourceCourseID: p.CourseID, Room: kept.room, StartAt: kept.startAt.Format("2006-01-02T15:04"), EndAt: kept.endAt.Format("2006-01-02T15:04"), Optional: kept.optional, IsAdditional: kept.isAdditional})
	}
	if err := validateProtectedCourseAppointments(windowStart, fullPlans, procedureMap, settingsValue, occupied, absences, protectedAppointments); err != nil {
		if input.Preview && operation == "replace" && len(selectedAppointmentIDs) > 0 {
			mandatoryDemandCount := mandatoryDemand(fullPlans, procedureMap)
			selectionResult := scheduleResponse{
				SearchStatus: "infeasible", ScheduledCount: 0, UnscheduledCount: mandatoryDemandCount,
				UnscheduledDetails: unscheduledProcedureDetails(plan.Plans, procedureMap, nil, nil, settingsValue, absences),
				Warnings:           []string{}, OptionalScheduledCount: 0,
			}
			selectionResult = manualSelectionRequiredResponse(selectionResult, snapshotToken, preservedAppointments, removedAppointments,
				selectableAppointments, selectedAppointmentIDs, optionalRequested, err)
			selectionResult.applyRejection = "protected session conflicts with current course assignments: " + err.Error()
			s.writeSchedulePreview(w, snapshotToken, selectionResult)
			return
		}
		writeError(w, http.StatusConflict, "protected session conflicts with current course assignments: "+err.Error())
		return
	}
	protectedCount := 0
	protectedByProcedure := map[int]map[string]int{}
	protectedOptional := map[int]map[string]int{}
	protectedMandatorySlots := []timeSlot{}
	remainingPlans := make([]patientPlan, len(plan.Plans))
	for index, patient := range plan.Plans {
		remainingPlans[index] = patient
		remainingPlans[index].ProcedureCounts = make(map[string]int, len(patient.ProcedureCounts))
		remainingPlans[index].ProcedurePrerequisites = make(map[string]string, len(patient.ProcedurePrerequisites))
		remainingPlans[index].ProcedurePrerequisiteAlternatives = cloneAlternativePrerequisites(patient.ProcedurePrerequisiteAlternatives)
		for id, count := range patient.ProcedureCounts {
			remainingPlans[index].ProcedureCounts[id] = count
		}
		for targetID, prerequisiteID := range patient.ProcedurePrerequisites {
			remainingPlans[index].ProcedurePrerequisites[targetID] = prerequisiteID
		}
	}
	for protectedIndex := range protected {
		kept := protected[protectedIndex]
		if kept.isAdditional && (kept.patient == nil || kept.procedureID == nil) {
			writeError(w, http.StatusConflict, "an additional course session has no patient or procedure link")
			return
		}
		if kept.patient == nil {
			continue
		}
		if _, exists := fullByPatient[*kept.patient]; kept.isAdditional && !exists {
			writeError(w, http.StatusConflict, "an additional session belongs to a patient outside the selected plan")
			return
		}
		if patient, exists := fullByPatient[*kept.patient]; exists &&
			((kept.sourcePlanID != "" && kept.sourcePlanID != input.PlanID) || (kept.sourceCourseID != "" && kept.sourceCourseID != patient.CourseID)) {
			writeError(w, http.StatusConflict, "existing appointment has a course UUID that does not match the selected plan and patient")
			return
		}
		if kept.isAdditional {
			continue // Additional sessions remain protected but do not satisfy planned course demand.
		}
		if kept.optional {
			if kept.procedureID != nil {
				if protectedOptional[*kept.patient] == nil {
					protectedOptional[*kept.patient] = map[string]int{}
				}
				protectedOptional[*kept.patient][*kept.procedureID]++
			} else if operation == "supplement" {
				if _, exists := fullByPatient[*kept.patient]; exists {
					writeError(w, http.StatusConflict, "an existing optional course appointment has no procedure link; identify it before supplementing the schedule")
					return
				}
			}
			continue
		}
		matched := false
		for index := range remainingPlans {
			patient := &remainingPlans[index]
			if patient.PatientNumber != *kept.patient {
				continue
			}
			for _, id := range patient.ProcedureIDs {
				if patient.ProcedureCounts[id] < 1 {
					continue
				}
				if kept.procedureID != nil && *kept.procedureID != id {
					continue
				}
				if kept.procedureID == nil && kept.title != fmt.Sprintf("Пациент %d · %s", patient.PatientNumber, procedureMap[id].Name) {
					continue
				}
				protectedCount++
				matched = true
				if protectedByProcedure[patient.PatientNumber] == nil {
					protectedByProcedure[patient.PatientNumber] = map[string]int{}
				}
				protectedByProcedure[patient.PatientNumber][id]++
				patient.ProcedureCounts[id]--
				protectedMandatorySlots = append(protectedMandatorySlots, timeSlot{start: time.Date(kept.startAt.Year(), kept.startAt.Month(), kept.startAt.Day(), kept.startAt.Hour(), kept.startAt.Minute(), 0, 0, time.Local), end: time.Date(kept.endAt.Year(), kept.endAt.Month(), kept.endAt.Day(), kept.endAt.Hour(), kept.endAt.Minute(), 0, 0, time.Local), patient: kept.patient, procedureID: id, sourcePlanDate: input.PlanID, room: kept.room})
				if kept.procedureID == nil {
					procedureID := id
					kept.procedureID = &procedureID
					protected[protectedIndex].procedureID = kept.procedureID
					protectedAppointments = append(protectedAppointments, appointment{ID: kept.id, PatientNumber: kept.patient, ProcedureID: id, SourcePlanDate: input.Date, SourcePlanID: input.PlanID, SourceCourseID: patient.CourseID, Room: kept.room, StartAt: kept.startAt.Format("2006-01-02T15:04"), EndAt: kept.endAt.Format("2006-01-02T15:04")})
					for i := range occupied {
						if occupied[i].id == kept.id {
							occupied[i].procedureID = id
							occupied[i].sourcePlanDate = input.PlanID
						}
					}
					if !input.Preview && operation == "replace" {
						if _, err = tx.Exec(ctx, `UPDATE appointments SET source_plan_date=$1,source_plan_id=$2,source_course_id=$3,source_procedure_id=$4 WHERE id=$5`, day, input.PlanID, patient.CourseID, id, kept.id); err != nil {
							writeError(w, 500, "could not associate existing appointment")
							return
						}
					}
				}
				break
			}
		}
		if !matched && operation == "supplement" {
			if _, exists := fullByPatient[*kept.patient]; exists {
				writeError(w, http.StatusConflict, "an existing course appointment has no matching procedure link; identify it before supplementing the schedule")
				return
			}
		}
	}
	for index := range remainingPlans {
		patient := &remainingPlans[index]
		if patient.Severity != "high" {
			continue
		}
		for targetID, prerequisiteID := range patient.ProcedurePrerequisites {
			var targets, prerequisites []protectedAppointment
			for _, kept := range protected {
				if kept.optional || kept.patient == nil || *kept.patient != patient.PatientNumber || kept.procedureID == nil {
					continue
				}
				if *kept.procedureID == targetID {
					targets = append(targets, kept)
				} else if *kept.procedureID == prerequisiteID {
					prerequisites = append(prerequisites, kept)
				}
			}
			used := make([]bool, len(prerequisites))
			for _, target := range targets {
				matched := false
				for prerequisiteIndex, prerequisite := range prerequisites {
					if !used[prerequisiteIndex] && prerequisite.startAt.Format("2006-01-02") == target.startAt.Format("2006-01-02") && !prerequisite.endAt.After(target.startAt) {
						used[prerequisiteIndex] = true
						matched = true
						break
					}
				}
				if !matched {
					writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("manually protected %s session for patient %d needs a protected earlier %s session on the same day", procedureMap[targetID].Name, patient.PatientNumber, procedureMap[prerequisiteID].Name))
					return
				}
			}
		}
	}
	for index := range remainingPlans {
		patient := &remainingPlans[index]
		if patient.Severity == "high" {
			remainingPrerequisites := map[string]int{}
			for targetID, prerequisiteID := range patient.ProcedurePrerequisites {
				remainingPrerequisites[prerequisiteID] += patient.ProcedureCounts[targetID]
			}
			for prerequisiteID, requiredCount := range remainingPrerequisites {
				if patient.ProcedureCounts[prerequisiteID] < requiredCount {
					targetName := "сложной процедуры"
					for targetID, linkedPrerequisiteID := range patient.ProcedurePrerequisites {
						if linkedPrerequisiteID == prerequisiteID && patient.ProcedureCounts[targetID] > 0 {
							targetName = procedureMap[targetID].Name
							break
						}
					}
					writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("patient %d: осталось %d сеансов «%s», но доступно только %d сеансов расслабляющей процедуры «%s»; сохраните защищённые сеансы парой или пересоздайте расписание пары вместе", patient.PatientNumber, requiredCount, targetName, patient.ProcedureCounts[prerequisiteID], procedureMap[prerequisiteID].Name))
					return
				}
			}
		}
		active := patient.ProcedureIDs[:0:0]
		for _, id := range patient.ProcedureIDs {
			if patient.ProcedureCounts[id] > 0 {
				active = append(active, id)
			}
		}
		patient.ProcedureIDs = active
		activeIDs := map[string]bool{}
		for _, id := range active {
			activeIDs[id] = true
		}
		for targetID := range patient.ProcedurePrerequisites {
			if !activeIDs[targetID] {
				delete(patient.ProcedurePrerequisites, targetID)
			}
		}
		for targetID := range patient.ProcedurePrerequisiteAlternatives {
			if !activeIDs[targetID] {
				delete(patient.ProcedurePrerequisiteAlternatives, targetID)
			}
		}
		if len(patient.ProcedurePrerequisiteAlternatives) > 0 {
			if _, err := allocatePrerequisiteCounts(*patient); err != nil {
				writeError(w, http.StatusConflict, "protected session conflicts with current course assignments: "+err.Error())
				return
			}
		}
		if err := validateCoursePrerequisites(*patient, procedureMap); err != nil {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
	}
	// Even a manually protected optional session cannot dictate where
	// mandatory treatments are placed. Preserve it only if the new mandatory
	// graph admits it; otherwise report a conflict and roll back.
	protectedExtras := []appointment{}
	protectedRequired := []appointment{}
	for _, a := range protectedAppointments {
		if a.Optional {
			// Ordinary optional bookings are considered only after mandatory
			// placement. An additional session is immutable occupancy even when
			// its catalog procedure is optional, so it must remain in occupied.
			if !a.IsAdditional {
				protectedExtras = append(protectedExtras, a)
			}
		} else {
			protectedRequired = append(protectedRequired, a)
		}
	}
	mandatoryOccupied := occupied
	if operation == "replace" {
		mandatoryOccupied = withoutCourseAppointments(occupied, protectedExtras)
	}
	var result scheduleResponse
	if cachedResult != nil {
		result = *cachedResult
		if result.UnscheduledCount > 0 {
			protectedAppointments = protectedRequired
			occupied = mandatoryOccupied
		}
	} else {
		optimizer := s.productionOptimizer
		if input.Preview && s.previewOptimizer != nil {
			optimizer = s.previewOptimizer
		}
		if optimizer != nil {
			result, err = optimizer(ctx, windowStart, remainingPlans, procedureMap, settingsValue, mandatoryOccupied, absences)
		} else {
			result, err = createCourseScheduleFastAttempt(ctx, windowStart, remainingPlans, procedureMap, settingsValue, mandatoryOccupied, absences, nil)
		}
		if err != nil {
			if errors.Is(err, errHybridBusy) || errors.Is(err, errHybridUnavailable) {
				writeError(w, http.StatusServiceUnavailable, err.Error())
			} else {
				writeError(w, 400, err.Error())
			}
			return
		}
		if optimizer == nil {
			result, err = finishMandatoryCourseSearch(r.Context(), windowStart, remainingPlans, procedureMap, settingsValue, mandatoryOccupied, absences, result)
			if err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			result.OptimizerMode = "fast"
		}
		result.UnscheduledDetails = unscheduledProcedureDetails(plan.Plans, procedureMap, result.Appointments, protectedByProcedure, settingsValue, absences)
		result.ScheduledCount += protectedCount
		result.Warnings = warnings
		result.OptionalRequestedCount = optionalRequested
		if result.UnscheduledCount == 0 {
			for _, p := range fullPlans {
				for id, count := range p.OptionalProcedureCounts {
					result.OptionalScheduledCount += min(count, protectedOptional[p.PatientNumber][id])
				}
			}
			// Check protected extras against the completed mandatory graph before
			// adding any new extras. Never silently delete a manual booking.
			if len(protectedExtras) > 0 {
				if err := validateFinalCourse(windowStart, fullPlans, procedureMap, settingsValue, occupied, absences, protectedAppointments, result); err != nil {
					if input.Preview && operation == "replace" && len(selectedAppointmentIDs) > 0 {
						selectionResult := manualSelectionRequiredResponse(result, snapshotToken, preservedAppointments, removedAppointments,
							selectableAppointments, selectedAppointmentIDs, optionalRequested, err)
						selectionResult.applyRejection = "protected optional session does not fit new mandatory schedule: " + err.Error()
						s.writeSchedulePreview(w, snapshotToken, selectionResult)
						return
					}
					writeError(w, http.StatusConflict, "protected optional session does not fit new mandatory schedule: "+err.Error())
					return
				}
			}
		} else {
			// An incomplete preview contains only mandatory placements; the old
			// calendar, including its optional bookings, remains untouched.
			protectedAppointments = protectedRequired
			occupied = mandatoryOccupied
		}
		if result.UnscheduledCount == 0 && result.OptionalScheduledCount < optionalRequested {
			additional, extraErr := addOptionalCourseSessions(fullPlans, procedureMap, settingsValue, occupied, result.Appointments, protectedMandatorySlots, protectedOptional, absences)
			if extraErr != nil {
				writeError(w, http.StatusInternalServerError, "could not calculate optional sessions")
				return
			}
			result.Appointments = append(result.Appointments, additional...)
			result.OptionalScheduledCount += len(additional)
		}
	}
	courseIDs := make(map[int]string, len(fullPlans))
	for _, patient := range fullPlans {
		courseIDs[patient.PatientNumber] = patient.CourseID
	}
	for index := range result.Appointments {
		item := &result.Appointments[index]
		item.SourcePlanDate = input.Date
		item.SourcePlanID = input.PlanID
		if item.PatientNumber != nil {
			item.SourceCourseID = courseIDs[*item.PatientNumber]
			if item.SourceCourseID == "" {
				writeError(w, http.StatusInternalServerError, "generated appointment has no matching patient course")
				return
			}
		}
	}
	result.OptionalSkippedCount = optionalRequested - result.OptionalScheduledCount
	if err := validateFinalCourse(windowStart, fullPlans, procedureMap, settingsValue, occupied, absences, protectedAppointments, result); err != nil {
		if len(protectedAppointments) > 0 {
			writeError(w, http.StatusConflict, "protected session conflicts with current course assignments: "+err.Error())
		} else {
			writeError(w, http.StatusInternalServerError, "schedule validation: "+err.Error())
		}
		return
	}
	result.Operation = operation
	result.SnapshotToken = input.SnapshotToken
	result.AddedCount = len(result.Appointments)
	result.PreservedAppointments = preservedAppointments
	result.PreservedCount = len(preservedAppointments)
	result.RemovedAppointments = removedAppointments
	result.RemovedCount = len(removedAppointments)
	result.SelectableAppointments = selectableAppointments
	result.PreserveAppointmentIDs = selectedAppointmentIDs
	if input.Preview {
		s.writeSchedulePreview(w, snapshotToken, result)
		return
	}
	if result.UnscheduledCount > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error":                     "some procedures do not fit into patients' treatment periods",
			"scheduledCount":            result.ScheduledCount,
			"unscheduledCount":          result.UnscheduledCount,
			"unscheduledPatientNumbers": result.UnscheduledPatients,
			"unscheduledDetails":        result.UnscheduledDetails,
			"warnings":                  result.Warnings,
			"searchStatus":              result.SearchStatus,
			"infeasibilityProof":        result.InfeasibilityProof,
			"optionalRequestedCount":    result.OptionalRequestedCount,
			"optionalScheduledCount":    result.OptionalScheduledCount,
			"optionalSkippedCount":      result.OptionalSkippedCount,
		})
		return
	}
	if len(result.Appointments) > 0 {
		// Pipeline insert statements in one network round-trip rather than
		// executing 1–3000 independent database round-trips. All statements
		// still run in the same serializable transaction and roll back together.
		batch := &pgx.Batch{}
		for _, item := range result.Appointments {
			batch.Queue("INSERT INTO appointments (id,title,start_at,end_at,description,color,status,generated_by_planner,manually_modified,patient_number,source_plan_date,source_plan_id,source_course_id,source_procedure_id,room,is_optional) VALUES ($1,$2,$3,$4,$5,$6,'scheduled',true,false,$7,$8,$9,$10,$11,$12,$13)",
				item.ID, item.Title, item.StartAt, item.EndAt, item.Description, item.Color, item.PatientNumber, input.Date, input.PlanID, item.SourceCourseID, item.ProcedureID, item.Room, item.Optional)
		}
		batchResults := tx.SendBatch(ctx, batch)
		for range result.Appointments {
			if _, err = batchResults.Exec(); err != nil {
				_ = batchResults.Close()
				writeError(w, 409, "schedule conflicts with an existing appointment")
				return
			}
		}
		if err = batchResults.Close(); err != nil {
			writeError(w, 409, "schedule conflicts with an existing appointment")
			return
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO schedule_reports (schedule_date,plan_id,scheduled_count,unscheduled_count,unscheduled_patient_numbers,optional_requested_count,optional_scheduled_count,optional_skipped_count)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (plan_id) WHERE plan_id IS NOT NULL DO UPDATE SET
			scheduled_count=EXCLUDED.scheduled_count,unscheduled_count=EXCLUDED.unscheduled_count,
			unscheduled_patient_numbers=EXCLUDED.unscheduled_patient_numbers,
			optional_requested_count=EXCLUDED.optional_requested_count,
			optional_scheduled_count=EXCLUDED.optional_scheduled_count,
			optional_skipped_count=EXCLUDED.optional_skipped_count,updated_at=now()`,
		day, input.PlanID, result.ScheduledCount, result.UnscheduledCount, result.UnscheduledPatients,
		result.OptionalRequestedCount, result.OptionalScheduledCount, result.OptionalSkippedCount)
	if err != nil {
		writeError(w, 500, "could not save schedule report")
		return
	}
	if err = tx.Commit(ctx); err != nil {
		writeError(w, 409, "schedule changed concurrently; retry generation")
		return
	}
	s.schedulePreviews.forget(input.SnapshotToken)
	writeJSON(w, 200, result)
}

func (s *server) getScheduleReport(w http.ResponseWriter, r *http.Request) {
	date := r.URL.Query().Get("date")
	planID := r.URL.Query().Get("planId")
	if planID != "" && date != "" {
		if _, ok := parseISODate(date); !ok {
			writeError(w, http.StatusBadRequest, "date must be YYYY-MM-DD")
			return
		}
		var actualDate string
		if lookupErr := s.db.QueryRow(r.Context(), `SELECT to_char(schedule_date,'YYYY-MM-DD') FROM day_plans WHERE plan_id=$1`, planID).Scan(&actualDate); errors.Is(lookupErr, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "treatment plan was not found")
			return
		} else if lookupErr != nil {
			writeError(w, http.StatusInternalServerError, "could not load treatment plan")
			return
		} else if actualDate != date {
			writeError(w, http.StatusConflict, "date does not match planId")
			return
		}
	}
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
			var legacy scheduleReport
			legacyErr := s.db.QueryRow(r.Context(), `SELECT COALESCE(plan_id::text,''),to_char(schedule_date,'YYYY-MM-DD'),scheduled_count,unscheduled_count,unscheduled_patient_numbers,
				optional_requested_count,optional_scheduled_count,optional_skipped_count
				FROM schedule_reports WHERE schedule_date=$1 AND plan_id IS NULL ORDER BY report_id DESC LIMIT 1`, date).Scan(
				&legacy.PlanID, &legacy.Date, &legacy.ScheduledCount, &legacy.UnscheduledCount, &legacy.UnscheduledPatients,
				&legacy.OptionalRequestedCount, &legacy.OptionalScheduledCount, &legacy.OptionalSkippedCount)
			if legacyErr == nil {
				writeJSON(w, http.StatusOK, legacy)
				return
			}
			if !errors.Is(legacyErr, pgx.ErrNoRows) {
				writeError(w, http.StatusInternalServerError, "could not load legacy schedule report")
				return
			}
			writeJSON(w, http.StatusOK, scheduleReport{Date: date, UnscheduledPatients: []int{}})
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not resolve treatment plan")
			return
		}
		planID = resolved
	}
	var report scheduleReport
	err := s.db.QueryRow(r.Context(), `SELECT plan_id::text,to_char(schedule_date,'YYYY-MM-DD'),scheduled_count,unscheduled_count,unscheduled_patient_numbers,
		optional_requested_count,optional_scheduled_count,optional_skipped_count
		FROM schedule_reports WHERE plan_id=$1`, planID).Scan(&report.PlanID, &report.Date, &report.ScheduledCount, &report.UnscheduledCount, &report.UnscheduledPatients,
		&report.OptionalRequestedCount, &report.OptionalScheduledCount, &report.OptionalSkippedCount)
	if errors.Is(err, pgx.ErrNoRows) {
		if date == "" {
			if lookupErr := s.db.QueryRow(r.Context(), `SELECT to_char(schedule_date,'YYYY-MM-DD') FROM day_plans WHERE plan_id=$1`, planID).Scan(&date); errors.Is(lookupErr, pgx.ErrNoRows) {
				writeError(w, http.StatusNotFound, "treatment plan was not found")
				return
			} else if lookupErr != nil {
				writeError(w, http.StatusInternalServerError, "could not load treatment plan")
				return
			}
		} else {
			var actualDate string
			if lookupErr := s.db.QueryRow(r.Context(), `SELECT to_char(schedule_date,'YYYY-MM-DD') FROM day_plans WHERE plan_id=$1`, planID).Scan(&actualDate); errors.Is(lookupErr, pgx.ErrNoRows) {
				writeError(w, http.StatusNotFound, "treatment plan was not found")
				return
			} else if lookupErr != nil {
				writeError(w, http.StatusInternalServerError, "could not load treatment plan")
				return
			} else if actualDate != date {
				writeError(w, http.StatusConflict, "date does not match planId")
				return
			}
		}
		writeJSON(w, http.StatusOK, scheduleReport{PlanID: planID, Date: date, UnscheduledPatients: []int{}})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load schedule report")
		return
	}
	writeJSON(w, http.StatusOK, report)
}

var errInvalidTask = errors.New("invalid schedule task")
