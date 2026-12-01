package main

import "net/http"

// List only incomplete published reports, including courses with zero placed
// appointments (which cannot be discovered by looking at calendar cards).
func (s *server) listIncompleteScheduleReports(w http.ResponseWriter, r *http.Request) {
	type summary struct {
		Date             string `json:"date"`
		ScheduledCount   int    `json:"scheduledCount"`
		UnscheduledCount int    `json:"unscheduledCount"`
	}
	rows, err := s.db.Query(r.Context(), `SELECT to_char(schedule_date,'YYYY-MM-DD'), scheduled_count, unscheduled_count
		FROM schedule_reports WHERE unscheduled_count > 0 ORDER BY schedule_date`)
	if err != nil {
		writeError(w, 500, "could not load incomplete schedule reports")
		return
	}
	defer rows.Close()
	items := []summary{}
	for rows.Next() {
		var item summary
		if err := rows.Scan(&item.Date, &item.ScheduledCount, &item.UnscheduledCount); err != nil {
			writeError(w, 500, "could not load incomplete schedule reports")
			return
		}
		items = append(items, item)
	}
	if rows.Err() != nil {
		writeError(w, 500, "could not load incomplete schedule reports")
		return
	}
	writeJSON(w, 200, items)
}
