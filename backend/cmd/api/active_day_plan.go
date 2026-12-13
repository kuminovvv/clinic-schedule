package main

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
)

func loadActiveDayPlan(ctx context.Context, db planReader) (dayPlan, error) {
	var planID string
	if err := db.QueryRow(ctx, `SELECT plan_id::text FROM day_plans WHERE is_active=TRUE`).Scan(&planID); err != nil {
		return dayPlan{}, err
	}
	return loadDayPlanByID(ctx, db, planID)
}

func (s *server) getActiveDayPlan(w http.ResponseWriter, r *http.Request) {
	plan, err := loadActiveDayPlan(r.Context(), s.db)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "active treatment workspace was not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load active treatment workspace")
		return
	}
	writeJSON(w, http.StatusOK, plan)
}
