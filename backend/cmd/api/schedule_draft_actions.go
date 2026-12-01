package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"
)

type draftReference struct {
	Date     string `json:"date"`
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
}

type draftEdit struct {
	draftReference
	Action        string `json:"action"`
	AppointmentID string `json:"appointmentId,omitempty"`
	PatientNumber int    `json:"patientNumber,omitempty"`
	ProcedureID   string `json:"procedureId,omitempty"`
	StartAt       string `json:"startAt,omitempty"`
}

type draftPublish struct {
	draftReference
	ConfirmIncomplete bool `json:"confirmIncomplete"`
}

func (ref draftReference) valid() bool {
	_, ok := parseISODate(ref.Date)
	return ok && ref.ID != "" && ref.Revision > 0
}

func loadScheduleDraft(ctx context.Context, tx pgx.Tx, date string, lock bool) (scheduleDraft, error) {
	draft := scheduleDraft{Date: date}
	query := `SELECT id,revision,basis,window_start,window_end,result,protected_ids FROM schedule_drafts WHERE schedule_date=$1`
	if lock {
		query += " FOR UPDATE"
	}
	var payload []byte
	if err := tx.QueryRow(ctx, query, date).Scan(&draft.ID, &draft.Revision, &draft.basis, &draft.windowStart, &draft.windowEnd, &payload, &draft.ProtectedIDs); err != nil {
		return draft, err
	}
	return draft, json.Unmarshal(payload, &draft.Result)
}

func (s *server) listScheduleDrafts(w http.ResponseWriter, r *http.Request) {
	type summary struct {
		Date             string `json:"date"`
		ScheduledCount   int    `json:"scheduledCount"`
		UnscheduledCount int    `json:"unscheduledCount"`
	}
	rows, err := s.db.Query(r.Context(), `SELECT to_char(schedule_date,'YYYY-MM-DD'),(result->>'scheduledCount')::int,(result->>'unscheduledCount')::int FROM schedule_drafts ORDER BY schedule_date`)
	if err != nil {
		writeError(w, 500, "could not list schedule drafts")
		return
	}
	defer rows.Close()
	items := []summary{}
	for rows.Next() {
		var item summary
		if err := rows.Scan(&item.Date, &item.ScheduledCount, &item.UnscheduledCount); err != nil {
			writeError(w, 500, "could not list schedule drafts")
			return
		}
		items = append(items, item)
	}
	if rows.Err() != nil {
		writeError(w, 500, "could not list schedule drafts")
		return
	}
	writeJSON(w, 200, items)
}

// Reconstruct from the server-stored graph, never from a browser snapshot.
// Optional placements are derived again only once all mandatory ones fit.
func draftEditPlacements(draft scheduleDraft, edit *draftEdit) ([]draftPlacement, []appointment, error) {
	placements := []draftPlacement{}
	identities := []appointment{}
	found := false
	for _, a := range draft.Result.Appointments {
		if a.Optional {
			continue
		}
		if a.PatientNumber == nil {
			return nil, nil, fmt.Errorf("invalid stored draft")
		}
		if edit != nil && edit.AppointmentID == a.ID && (edit.Action == "move" || edit.Action == "remove") {
			found = true
			if edit.Action == "remove" {
				continue
			}
			a.ManuallyModified = a.ManuallyModified || a.StartAt != edit.StartAt
			a.StartAt = edit.StartAt
		}
		placements = append(placements, draftPlacement{PatientNumber: *a.PatientNumber, ProcedureID: a.ProcedureID, StartAt: a.StartAt})
		identities = append(identities, a)
	}
	if edit == nil {
		return placements, identities, nil
	}
	switch edit.Action {
	case "place":
		placements = append(placements, draftPlacement{PatientNumber: edit.PatientNumber, ProcedureID: edit.ProcedureID, StartAt: edit.StartAt})
		identities = append(identities, appointment{ManuallyModified: true})
	case "move", "remove":
		if !found {
			return nil, nil, fmt.Errorf("draft appointment is not editable")
		}
	default:
		return nil, nil, fmt.Errorf("invalid draft action")
	}
	return placements, identities, nil
}

func saveEditedScheduleDraft(ctx context.Context, tx pgx.Tx, draft scheduleDraft, result scheduleResponse) (scheduleDraft, error) {
	if _, err := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT schedule_draft_preview"); err != nil {
		return draft, err
	}
	for i := range result.Appointments {
		result.Appointments[i].SourcePlanDate = draft.Date
	}
	draft.Result = result
	payload, err := json.Marshal(result)
	if err != nil {
		return draft, err
	}
	err = tx.QueryRow(ctx, `UPDATE schedule_drafts SET revision=revision+1,result=$4::jsonb,updated_at=now()
		WHERE schedule_date=$1 AND id=$2 AND revision=$3 RETURNING revision`, draft.Date, draft.ID, draft.Revision, string(payload)).Scan(&draft.Revision)
	if err != nil {
		return draft, err
	}
	return draft, tx.Commit(ctx)
}

func (s *server) editScheduleDraft(w http.ResponseWriter, r *http.Request) {
	var edit draftEdit
	if !decode(w, r, &edit) {
		return
	}
	if !edit.draftReference.valid() {
		writeError(w, 400, "invalid draft reference")
		return
	}
	s.generateCourse(w, r, scheduleRequest{Date: edit.Date, Edit: &edit})
}

func (s *server) publishScheduleDraft(w http.ResponseWriter, r *http.Request) {
	var publish draftPublish
	if !decode(w, r, &publish) {
		return
	}
	if !publish.draftReference.valid() {
		writeError(w, 400, "invalid draft reference")
		return
	}
	s.generateCourse(w, r, scheduleRequest{Date: publish.Date, Publish: &publish})
}

func (s *server) discardScheduleDraft(w http.ResponseWriter, r *http.Request) {
	var ref draftReference
	if !decode(w, r, &ref) {
		return
	}
	if !ref.valid() {
		writeError(w, 400, "invalid draft reference")
		return
	}
	tag, err := s.db.Exec(r.Context(), `DELETE FROM schedule_drafts WHERE schedule_date=$1 AND id=$2 AND revision=$3`, ref.Date, ref.ID, ref.Revision)
	if err != nil {
		writeError(w, 500, "could not discard schedule draft")
		return
	}
	if tag.RowsAffected() != 1 {
		writeError(w, 409, "schedule draft changed concurrently")
		return
	}
	w.WriteHeader(204)
}
