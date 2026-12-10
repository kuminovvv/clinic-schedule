package main

import (
	"context"
	"fmt"
	"os"
	"sort"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type jointAdmission struct {
	course  string
	patient int
}

// Read-only model assembly. This test deliberately refuses protected mandatory
// sessions and unattributed patient bookings until those cases are modeled.
func TestCPJointSnapshot(t *testing.T) {
	if os.Getenv("CLINIC_CP_SNAPSHOT") != "1" || os.Getenv("CLINIC_CP_JOINT") != "1" {
		t.Skip("explicit isolated joint snapshot required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	dsn := os.Getenv("CLINIC_CP_JOINT_DSN")
	if dsn == "" {
		t.Fatal("isolated snapshot connection required")
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil || config.ConnConfig.Host != "clinic-cpsat-real-test-db" {
		t.Fatal("only isolated snapshot host allowed")
	}
	db, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	dates := []string{"2026-11-29", "2026-11-30"}
	cfg, err := loadSettings(ctx, tx)
	if err != nil {
		t.Fatal("settings unavailable")
	}
	rows, err := tx.Query(ctx, "SELECT id,name,duration_minutes,preparation_minutes,is_relaxing,min_interval_days,default_weekly_count,default_session_count,room,COALESCE(default_prerequisite_id,''),is_optional FROM procedures")
	if err != nil {
		t.Fatal(err)
	}
	procedures := map[string]procedure{}
	for rows.Next() {
		var p procedure
		if err = rows.Scan(&p.ID, &p.Name, &p.DurationMinutes, &p.PreparationMinutes, &p.IsRelaxing, &p.MinIntervalDays, &p.DefaultWeeklyCount, &p.DefaultSessionCount, &p.Room, &p.DefaultPrerequisiteID, &p.IsOptional); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		procedures[p.ID] = p
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		t.Fatal(err)
	}
	rows.Close()
	start := time.Time{}
	original := map[string][]patientPlan{}
	originalAbs := map[string]map[int]map[string]bool{}
	for _, date := range dates {
		d, err := loadDayPlan(ctx, tx, date)
		if err != nil {
			t.Fatal(err)
		}
		for i := range d.Plans {
			p := &d.Plans[i]
			if err = normalizePatientTreatmentDates(date, p); err != nil {
				t.Fatal("invalid treatment dates")
			}
			p.CourseKey = date
			a, _ := parseISODate(p.ArrivalDate)
			if start.IsZero() || a.Before(start) {
				start = a
			}
		}
		mandatory, _, err := mandatoryCoursePlans(catalogOptionalPlans(d.Plans, procedures))
		if err != nil {
			t.Fatal("invalid mandatory plans")
		}
		original[date] = mandatory
		originalAbs[date], err = loadAbsenceDays(ctx, tx, date)
		if err != nil {
			t.Fatal(err)
		}
	}
	ids := map[jointAdmission]int{}
	reverse := map[int]jointAdmission{}
	var plans []patientPlan
	absences := map[int]map[string]bool{}
	for _, date := range dates {
		for i, p := range original[date] {
			a, _ := parseISODate(p.ArrivalDate)
			p.StartOffset = int(calendarDayNumber(a) - calendarDayNumber(start))
			original[date][i] = p
			ref := jointAdmission{date, p.PatientNumber}
			if ids[ref] != 0 {
				t.Fatal("duplicate admission")
			}
			n := len(ids) + 1
			ids[ref] = n
			reverse[n] = ref
			if a := originalAbs[date][p.PatientNumber]; a != nil {
				absences[n] = a
			}
			p.PatientNumber = n
			p.CourseKey = start.Format("2006-01-02")
			plans = append(plans, p)
		}
	}
	// Select existing bookings, then exclude replaceable entries in memory.
	// No SQL writes, no handler invocation, no calendar modification.
	rows, err = tx.Query(ctx, "SELECT id,start_at,end_at,patient_number,COALESCE(source_procedure_id,''),COALESCE(to_char(source_plan_date,'YYYY-MM-DD'),''),room,generated_by_planner,manually_modified,is_optional FROM appointments WHERE status <> 'cancelled'")
	if err != nil {
		t.Fatal(err)
	}
	var originalOccupied, occupied []timeSlot
	released, protected := 0, 0
	for rows.Next() {
		var s timeSlot
		var generated, manual, optional bool
		if err = rows.Scan(&s.id, &s.start, &s.end, &s.patient, &s.procedureID, &s.sourcePlanDate, &s.room, &generated, &manual, &optional); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		_, selected := original[s.sourcePlanDate]
		if selected && generated && !manual {
			released++
			continue
		}
		if selected && generated && manual {
			if !optional {
				rows.Close()
				t.Fatal("protected mandatory requires explicit accounting")
			}
			protected++
		}
		s.start = time.Date(s.start.Year(), s.start.Month(), s.start.Day(), s.start.Hour(), s.start.Minute(), 0, 0, time.Local)
		s.end = time.Date(s.end.Year(), s.end.Month(), s.end.Day(), s.end.Hour(), s.end.Minute(), 0, 0, time.Local)
		originalOccupied = append(originalOccupied, s)
		if s.patient != nil {
			if s.sourcePlanDate == "" {
				rows.Close()
				t.Fatal("unattributed immutable patient booking")
			}
			n := ids[jointAdmission{s.sourcePlanDate, *s.patient}]
			if n != 0 {
				s.patient = &n
				s.sourcePlanDate = start.Format("2006-01-02")
			} else {
				n = -1
				s.patient = &n
				s.sourcePlanDate = "external"
			}
		}
		occupied = append(occupied, s)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		t.Fatal(err)
	}
	rows.Close()
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	total := mandatoryDemand(plans, procedures)
	fmt.Printf("JOINT admissions=%d demand=%d excluded_replaceable=%d immutable_busy=%d protected_optional=%d read_only=true\n", len(plans), total, released, len(occupied), protected)
	if len(plans) != 13 || total != 1201 {
		t.Fatal("input differs from earlier comparison")
	}
	began := time.Now()
	bounds, err := cpBenchmarkRoomBounds(ctx, start, plans, procedures, cfg, occupied, absences)
	if err != nil {
		t.Fatal(err)
	}
	upper, err := cpBenchmarkUpperCount(total, bounds)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bounds {
		if b.Maximum != nil && b.ProvenShortage != nil {
			fmt.Printf("JOINT ROOM %q demand=%d upper=%d shortage=%d\n", b.Room, b.Demand, *b.Maximum, *b.ProvenShortage)
		}
	}
	fmt.Printf("JOINT upper=%d/%d diagnostic=%s\n", upper, total, time.Since(began))
	t.Setenv("CLINIC_CP_SEARCH_MODE", "quality")
	result, err := cpAdaptiveBenchmark(t, start, plans, procedures, cfg, occupied, absences)
	if err != nil {
		t.Fatal("joint optimizer failed")
	}
	if err = validateGeneratedCourse(start, plans, procedures, cfg, occupied, absences, result); err != nil {
		t.Fatal("combined validation failed")
	}
	if result.ScheduledCount > upper {
		t.Fatal("candidate exceeds computed upper bound")
	}
	byCourse := map[string][]appointment{}
	var allNew []timeSlot
	for _, a := range result.Appointments {
		if a.PatientNumber == nil {
			t.Fatal("missing admission")
		}
		ref, ok := reverse[*a.PatientNumber]
		if !ok {
			t.Fatal("unknown admission")
		}
		n := ref.patient
		a.PatientNumber = &n
		a.SourcePlanDate = ref.course
		byCourse[ref.course] = append(byCourse[ref.course], a)
		s, err := appointmentSlot(a, ref.course)
		if err != nil {
			t.Fatal(err)
		}
		allNew = append(allNew, s)
	}
	for _, date := range dates {
		external := append([]timeSlot(nil), originalOccupied...)
		for _, s := range allNew {
			if s.sourcePlanDate != date {
				external = append(external, s)
			}
		}
		count := len(byCourse[date])
		demand := mandatoryDemand(original[date], procedures)
		sub := scheduleResponse{Appointments: byCourse[date], ScheduledCount: count, UnscheduledCount: demand - count}
		if err = validateGeneratedCourse(start, original[date], procedures, cfg, external, originalAbs[date], sub); err != nil {
			t.Fatal("original admission validation failed")
		}
		fmt.Printf("JOINT COURSE date=%s placed=%d/%d validated=true\n", date, count, demand)
	}
	if err = jointAudit(start, plans, procedures, cfg, occupied, absences, result); err != nil {
		t.Fatal(err)
	}
	q, err := cpSnapshotQuality(result.Appointments, cfg)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("JOINT FINAL placed=%d/%d upper=%d shortage=%d unresolved=%d gap_mean=%.2f gap_p90=%d span_mean=%.2f elapsed=%s audit=pass read_only=true\n", result.ScheduledCount, total, upper, total-upper, upper-result.ScheduledCount, q.GapMean, q.GapP90, q.SpanMean, time.Since(began))
}

func jointAudit(start time.Time, plans []patientPlan, procedures map[string]procedure, cfg settings, occupied []timeSlot, absences map[int]map[string]bool, result scheduleResponse) error {
	type key struct {
		n   int
		pid string
	}
	byID := map[int]patientPlan{}
	for _, p := range plans {
		byID[p.PatientNumber] = p
	}
	dates := map[key][]int64{}
	patients := map[int][]timeSlot{}
	rooms := map[string][]timeSlot{}
	for _, a := range result.Appointments {
		if a.PatientNumber == nil || a.Optional {
			return fmt.Errorf("nonmandatory row")
		}
		n := *a.PatientNumber
		p, ok := byID[n]
		proc, known := procedures[a.ProcedureID]
		if !ok || !known || proc.IsOptional || p.ProcedureCounts[a.ProcedureID] < 1 {
			return fmt.Errorf("unrequested row")
		}
		s, err := appointmentSlot(a, start.Format("2006-01-02"))
		if err != nil {
			return err
		}
		d := calendarDayNumber(s.start)
		off := int(d - calendarDayNumber(start))
		if off < p.StartOffset || off >= p.StartOffset+p.StayDays || absences[n][s.start.Format("2006-01-02")] || !cfg.allowsAppointment(s.start, s.end) || s.end.Sub(s.start) != time.Duration(proc.DurationMinutes+proc.PreparationMinutes)*time.Minute || roomKey(s.room) != roomKey(proc.Room) {
			return fmt.Errorf("date, duration, window or room mismatch")
		}
		k := key{n, a.ProcedureID}
		dates[k] = append(dates[k], d)
		patients[n] = append(patients[n], s)
		if r := roomKey(s.room); r != "" {
			rooms[r] = append(rooms[r], s)
		}
		for _, f := range occupied {
			if s.start.Before(f.end) && f.start.Before(s.end) && (f.patient == nil || *f.patient == n || sameRoom(s.room, f.room)) {
				return fmt.Errorf("immutable conflict")
			}
		}
	}
	for k, ds := range dates {
		p := procedures[k.pid]
		if len(ds) > byID[k.n].ProcedureCounts[k.pid] {
			return fmt.Errorf("series overcount")
		}
		sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
		limit := p.DefaultWeeklyCount
		if limit <= 0 {
			limit = 7
		}
		for i, d := range ds {
			if i > 0 && d-ds[i-1] < int64(max(1, p.MinIntervalDays)) {
				return fmt.Errorf("spacing violation")
			}
			if i >= limit && d-ds[i-limit] < 7 {
				return fmt.Errorf("rolling weekly violation")
			}
		}
	}
	overlap := func(ss []timeSlot) bool {
		sort.Slice(ss, func(i, j int) bool { return ss[i].start.Before(ss[j].start) })
		for i := 1; i < len(ss); i++ {
			if ss[i].start.Before(ss[i-1].end) {
				return true
			}
		}
		return false
	}
	for n, ss := range patients {
		if overlap(ss) {
			return fmt.Errorf("patient overlap")
		}
		if byID[n].Severity == "high" {
			for _, a := range ss {
				if procedures[a.procedureID].IsRelaxing {
					for _, b := range ss {
						if sameCalendarDate(a.start, b.start) && !procedures[b.procedureID].IsRelaxing && b.start.Before(a.end) {
							return fmt.Errorf("relaxing-first violation")
						}
					}
				}
			}
		}
	}
	for _, ss := range rooms {
		if overlap(ss) {
			return fmt.Errorf("room overlap")
		}
	}
	if len(result.Appointments) != result.ScheduledCount || result.ScheduledCount+result.UnscheduledCount != mandatoryDemand(plans, procedures) {
		return fmt.Errorf("count mismatch")
	}
	return nil
}
