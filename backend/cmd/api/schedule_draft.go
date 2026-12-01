package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// Only placement coordinates come from the client. The server derives all
// identities, durations, room assignments, totals and explanations.
type draftPlacement struct {
	PatientNumber int    `json:"patientNumber"`
	ProcedureID   string `json:"procedureId"`
	StartAt       string `json:"startAt"`
}

type draftSeed struct {
	Basis      string           `json:"basis"`
	Placements []draftPlacement `json:"placements"`
}

// Preview totals include protected bookings, which are not seed coordinates.
// The client can distinguish those bookings from a truncated preview graph.
type draftProtectedCounts struct {
	Mandatory int `json:"mandatory"`
	Optional  int `json:"optional"`
}

type scheduleDraft struct {
	ID           string           `json:"id"`
	Date         string           `json:"date"`
	Revision     int64            `json:"revision"`
	Result       scheduleResponse `json:"result"`
	ProtectedIDs []string         `json:"protectedIds"`
	Stale        bool             `json:"stale"`
	basis        string
	windowStart  time.Time
	windowEnd    time.Time
}

// The fingerprint is a concurrency precondition, not an authorization token.
// Include current course bookings (even the ones generation would replace),
// external occupancy, assignments, absences and all scheduling settings.
// Compute it before any tentative generation changes inside the transaction.
func draftBasis(ctx context.Context, tx pgx.Tx, date string, start, end time.Time) (string, error) {
	var snapshot string
	err := tx.QueryRow(ctx, `SELECT jsonb_build_array(
		(SELECT to_jsonb(p) FROM day_plans p WHERE schedule_date=$1::date),
		(SELECT jsonb_agg(to_jsonb(p) ORDER BY patient_number) FROM day_plan_patients p WHERE schedule_date=$1::date),
		(SELECT jsonb_agg(to_jsonb(i) ORDER BY patient_number,procedure_id) FROM day_plan_items i WHERE schedule_date=$1::date),
		(SELECT revision FROM procedure_catalog_revision WHERE id=1),
		(SELECT to_jsonb(s) FROM calendar_settings s WHERE id=1),
		(SELECT jsonb_agg(to_jsonb(a) ORDER BY patient_number,from_date,to_date) FROM patient_absences a WHERE schedule_date=$1::date),
		(SELECT jsonb_agg(to_jsonb(a) ORDER BY id) FROM appointments a
		 WHERE source_plan_date=$1::date OR (start_at >= $2::timestamp AND start_at < $3::timestamp)
		 OR (source_plan_date IS NULL AND start_at >= $1::date AND start_at < $1::date + 1))
	)::text`, date, start.AddDate(0, 0, -365).Format("2006-01-02T15:04"), end.Format("2006-01-02T15:04")).Scan(&snapshot)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256([]byte(snapshot))
	return hex.EncodeToString(digest[:]), nil
}

func validatedDraftSeed(ctx context.Context, start time.Time, plans []patientPlan, procedures map[string]procedure, config settings, occupied []timeSlot, absences map[int]map[string]bool, placements []draftPlacement) (scheduleResponse, error) {
	result := scheduleResponse{Appointments: []appointment{}, UnscheduledPatients: []int{}}
	demand := mandatoryDemand(plans, procedures)
	if placements == nil || len(placements) > demand || len(placements) > 3000 {
		return result, fmt.Errorf("invalid draft placement count")
	}
	for _, placement := range placements {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		p, known := procedures[placement.ProcedureID]
		at, err := time.ParseInLocation("2006-01-02T15:04", placement.StartAt, time.Local)
		if !known || p.IsOptional || err != nil || at.Format("2006-01-02T15:04") != placement.StartAt || placement.PatientNumber <= 0 {
			return result, fmt.Errorf("invalid draft placement")
		}
		id, err := randomID()
		if err != nil {
			return result, err
		}
		patient := placement.PatientNumber
		color := "blue"
		if p.IsRelaxing {
			color = "teal"
		}
		result.Appointments = append(result.Appointments, appointment{
			ID: id, Title: fmt.Sprintf("Пациент %d · %s", patient, p.Name),
			StartAt: placement.StartAt, EndAt: at.Add(time.Duration(p.DurationMinutes+p.PreparationMinutes) * time.Minute).Format("2006-01-02T15:04"),
			Description: fmt.Sprintf("%d мин + %d мин подготовка", p.DurationMinutes, p.PreparationMinutes),
			Color:       color, Status: "scheduled", GeneratedByPlanner: true,
			PatientNumber: &patient, ProcedureID: p.ID, Room: p.Room,
		})
	}
	result.ScheduledCount = len(result.Appointments)
	result.UnscheduledCount = demand - result.ScheduledCount
	if err := validateGeneratedCourse(start, plans, procedures, config, occupied, absences, result); err != nil {
		return result, err
	}
	result.SearchStatus = "complete"
	if result.UnscheduledCount > 0 {
		result.SearchStatus = "search_exhausted"
		result.InfeasibilityProof = courseCapacityProof(start, plans, procedures, config, absences)
		if result.InfeasibilityProof != "" {
			result.SearchStatus = "infeasible"
		}
	}
	return result, nil
}

// Roll back the generator's tentative replacement and legacy associations
// before inserting the draft. Only the draft row is committed.
func saveNewScheduleDraft(ctx context.Context, tx pgx.Tx, date, basis string, start, end time.Time, result scheduleResponse, protected []appointment) (scheduleDraft, error) {
	draft := scheduleDraft{Date: date, Revision: 1, Result: result, ProtectedIDs: []string{}}
	if _, err := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT schedule_draft_preview"); err != nil {
		return draft, err
	}
	id, err := randomID()
	if err != nil {
		return draft, err
	}
	draft.ID = id
	for _, a := range protected {
		draft.ProtectedIDs = append(draft.ProtectedIDs, a.ID)
	}
	for i := range draft.Result.Appointments {
		draft.Result.Appointments[i].SourcePlanDate = date
	}
	draft.Result.DraftBasis = ""
	payload, err := json.Marshal(draft.Result)
	if err != nil {
		return draft, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO schedule_drafts(schedule_date,id,basis,window_start,window_end,result,protected_ids)
		VALUES($1,$2,$3,$4,$5,$6::jsonb,$7) ON CONFLICT(schedule_date) DO NOTHING RETURNING revision`,
		date, id, basis, start.Format("2006-01-02"), end.Format("2006-01-02"), string(payload), draft.ProtectedIDs).Scan(&draft.Revision)
	if err != nil {
		return draft, err
	}
	return draft, tx.Commit(ctx)
}

func (s *server) getScheduleDraft(w http.ResponseWriter, r *http.Request) {
	date := r.URL.Query().Get("date")
	if date == "" {
		s.listScheduleDrafts(w, r)
		return
	}
	if _, ok := parseISODate(date); !ok {
		writeError(w, 400, "date must be YYYY-MM-DD")
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		writeError(w, 500, "could not load schedule draft")
		return
	}
	defer tx.Rollback(ctx)
	draft, err := loadScheduleDraft(ctx, tx, date, false)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "schedule draft not found")
		return
	}
	if err != nil {
		writeError(w, 500, "could not load schedule draft")
		return
	}
	basis, err := draftBasis(ctx, tx, date, draft.windowStart, draft.windowEnd)
	if err != nil {
		writeError(w, 500, "could not check schedule draft basis")
		return
	}
	draft.Stale = basis != draft.basis
	writeJSON(w, 200, draft)
}
