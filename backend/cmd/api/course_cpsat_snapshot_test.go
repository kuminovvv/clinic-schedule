package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Run only on a disposable snapshot, never on a working database.
func TestCPRealSnapshotPreview(t *testing.T) {
	if os.Getenv("CLINIC_CP_SNAPSHOT") != "1" {
		t.Skip("explicit isolated snapshot required")
	}
	ctx := context.Background()
	dsn := os.Getenv("CLINIC_CP_SNAPSHOT_DSN")
	if dsn == "" {
		dsn = "postgres://clinic_schedule:isolated-benchmark-only@clinic-cpsat-real-test-db:5432/clinic_schedule?sslmode=disable"
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid snapshot connection")
	}
	if os.Getenv("CLINIC_CP_LIVE_READONLY") == "1" {
		if config.ConnConfig.Host != "clinic-schedule-db-1" || config.ConnConfig.Port != 5432 {
			t.Fatal("live preview is restricted to the local clinic database container")
		}
		if config.ConnConfig.RuntimeParams == nil {
			config.ConnConfig.RuntimeParams = map[string]string{}
		}
		config.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	} else if config.ConnConfig.Host != "clinic-cpsat-real-test-db" {
		t.Fatal("snapshot preview requires the isolated snapshot database")
	}
	db, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if os.Getenv("CLINIC_CP_LIVE_READONLY") == "1" {
		var readOnly string
		if err := db.QueryRow(ctx, "SHOW default_transaction_read_only").Scan(&readOnly); err != nil || readOnly != "on" {
			t.Fatal("live preview connection is not read-only")
		}
	}
	date := os.Getenv("CLINIC_CP_DATE")
	var before, after string
	const fingerprint = `SELECT md5(COALESCE(string_agg(to_jsonb(a)::text,'' ORDER BY id),'')) FROM appointments a`
	if err := db.QueryRow(ctx, fingerprint).Scan(&before); err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(scheduleRequest{Date: date, Preview: true})
	if err != nil {
		t.Fatal(err)
	}
	api := &server{db: db}
	mode := os.Getenv("CLINIC_CP_SEARCH_MODE")
	var cfg settings
	remaining := 0
	if mode != "" {
		if mode != "go" && mode != "adaptive" && mode != "neighborhood" && mode != "quality" {
			t.Fatal("unknown snapshot comparison mode")
		}
		api.previewOptimizer = func(ctx context.Context, day time.Time, plans []patientPlan, procedures map[string]procedure, configuration settings, occupied []timeSlot, absences map[int]map[string]bool) (scheduleResponse, error) {
			cfg = configuration
			remaining = mandatoryDemand(plans, procedures)
			if mode == "go" {
				result, err := createCourseScheduleWithAbsences(day, plans, procedures, cfg, occupied, absences)
				if err != nil {
					return result, err
				}
				return finishMandatoryCourseSearch(ctx, day, plans, procedures, cfg, occupied, absences, result)
			}
			return cpAdaptiveBenchmark(t, day, plans, procedures, cfg, occupied, absences)
		}
	}
	r := httptest.NewRecorder()
	start := time.Now()
	api.generate(r, httptest.NewRequest(http.MethodPost, "/v1/schedules/generate", bytes.NewReader(payload)))
	elapsed := time.Since(start)
	if err := db.QueryRow(ctx, fingerprint).Scan(&after); err != nil || before != after {
		t.Fatal("snapshot calendar changed", err)
	}
	if r.Code != http.StatusOK {
		t.Fatalf("PREVIEW date=%s mode=%s elapsed=%s HTTP=%d (response withheld to avoid logging clinical details)", date, mode, elapsed, r.Code)
	}
	var result scheduleResponse
	if err := json.Unmarshal(r.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if mode == "" {
		mode = os.Getenv("CLINIC_CP_SNAPSHOT_MODE")
	}
	fmt.Printf("PREVIEW date=%s mode=%s placed=%d/%d missing=%d optional=%d/%d elapsed=%s status=%s unchanged=true\n", date, mode, result.ScheduledCount, result.ScheduledCount+result.UnscheduledCount, result.UnscheduledCount, result.OptionalScheduledCount, result.OptionalRequestedCount, elapsed, result.SearchStatus)
	if api.previewOptimizer != nil {
		q, err := cpSnapshotQuality(result.Appointments, cfg)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Printf("QUALITY generated=%d protected=%d patient_days=%d gap_total=%d gap_mean=%.2f gap_p90=%d span_mean=%.2f room_days=%d room_mean_min=%.2f room_peak_pct=%.2f room_days_ge90=%d\n", q.Generated, result.ScheduledCount+result.UnscheduledCount-remaining, q.PatientDays, q.GapTotal, q.GapMean, q.GapP90, q.SpanMean, q.RoomDays, q.RoomMeanMinutes, q.RoomPeakPercent, q.RoomDaysHigh)
	}
}

func cpDisposablePreviewDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	// This integration test creates and drops schemas. Refuse a DSN that could
	// point to the working clinic database, even if passed accidentally.
	dsn := os.Getenv("CLINIC_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL test DSN required")
	}
	config, err := pgxpool.ParseConfig(dsn)
	allowedHost := err == nil && ((config.ConnConfig.Host == "127.0.0.1" || config.ConnConfig.Host == "localhost") && config.ConnConfig.Port == 55433 ||
		config.ConnConfig.Host == "clinic-cpsat-unit-db" && config.ConnConfig.Port == 5432)
	if err != nil || config.ConnConfig.Database != "clinic_cpsat_preview" ||
		!allowedHost {
		t.Fatal("preview integration requires the dedicated disposable clinic_cpsat_preview database")
	}
	return isolatedScheduleDatabase(t)
}

func TestCPPreviewReadOnlyPreservesProtectedOptionalAbsenceAndOffGridOccupancy(t *testing.T) {
	db := cpDisposablePreviewDatabase(t)
	ctx := context.Background()
	api := &server{db: db}
	date := "2099-02-02" // Monday; the only available treatment day is Tuesday.
	mandatoryA, mandatoryB, optionalID := "preview-mandatory-a", "preview-mandatory-b", "preview-optional"
	procedures := []procedure{
		{ID: mandatoryA, Name: "Mandatory A", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7, DefaultSessionCount: 1, Room: "room-a"},
		{ID: mandatoryB, Name: "Mandatory B", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7, DefaultSessionCount: 1, Room: "room-b"},
		{ID: optionalID, Name: "Optional", DurationMinutes: 30, MinIntervalDays: 1, DefaultWeeklyCount: 7, DefaultSessionCount: 1, Room: "room-c", IsOptional: true},
	}
	procedureBody, err := json.Marshal(procedures)
	if err != nil {
		t.Fatal(err)
	}
	procedureRequest := catalogMutationRequest(t, api, http.MethodPut, "/v1/procedures", bytes.NewReader(procedureBody))
	procedureResponse := httptest.NewRecorder()
	api.saveProcedures(procedureResponse, procedureRequest)
	if procedureResponse.Code != http.StatusOK {
		t.Fatalf("save procedures: %d %s", procedureResponse.Code, procedureResponse.Body.String())
	}
	plan := dayPlan{Date: date, Plans: []patientPlan{{PatientNumber: 1, Severity: "medium", StayDays: 2,
		ProcedureIDs:    []string{mandatoryA, mandatoryB, optionalID},
		ProcedureCounts: map[string]int{mandatoryA: 1, mandatoryB: 1, optionalID: 1}}}}
	planBody, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	planResponse := httptest.NewRecorder()
	api.saveDayPlan(planResponse, httptest.NewRequest(http.MethodPut, "/v1/day-plans", bytes.NewReader(planBody)))
	if planResponse.Code != http.StatusOK {
		t.Fatalf("save plan: %d %s", planResponse.Code, planResponse.Body.String())
	}
	// The first day is absent. On the second day, one old generated mandatory
	// row is replaceable, one optional row is manually protected, and the room
	// has an off-grid external interval plus later room closures.
	if _, err := db.Exec(ctx, `INSERT INTO patient_absences(schedule_date,patient_number,from_date,to_date,reason)
		VALUES($1,1,$1,$1,'other')`, date); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO appointments
		(id,title,start_at,end_at,color,status,generated_by_planner,manually_modified,patient_number,source_plan_date,source_procedure_id,room,is_optional)
		VALUES
		('off-grid-preview','External off-grid','2099-02-03 09:05','2099-02-03 09:55','blue','scheduled',false,false,NULL,NULL,NULL,'room-a',false),
		('room-a-block-preview','Room A block','2099-02-03 10:30','2099-02-03 16:00','blue','scheduled',false,false,999,NULL,NULL,'room-a',false),
		('room-b-block-preview','Room B block','2099-02-03 09:00','2099-02-03 11:00','blue','scheduled',false,false,999,NULL,NULL,'room-b',false),
			('room-b-late-block-preview','Room B late block','2099-02-03 11:30','2099-02-03 16:00','blue','scheduled',false,false,999,NULL,NULL,'room-b',false),
		('replaceable-preview','Old generated mandatory','2099-02-03 10:00','2099-02-03 10:30','blue','scheduled',true,false,1,$1,$2,'room-a',false),
		('protected-optional-preview','Protected optional','2099-02-03 10:30','2099-02-03 11:00','blue','scheduled',true,true,1,$1,$3,'room-c',true)`, date, mandatoryA, optionalID); err != nil {
		t.Fatal(err)
	}

	api.previewOptimizer = func(ctx context.Context, day time.Time, plans []patientPlan, catalog map[string]procedure, cfg settings, occupied []timeSlot, absences map[int]map[string]bool) (scheduleResponse, error) {
		if !absences[1][date] {
			return scheduleResponse{}, fmt.Errorf("preview input lost the patient's absence")
		}
		foundOffGrid := false
		for _, slot := range occupied {
			switch slot.id {
			case "replaceable-preview":
				return scheduleResponse{}, fmt.Errorf("replaceable generated appointment remained in preview occupancy")
			case "protected-optional-preview":
				return scheduleResponse{}, fmt.Errorf("protected optional appointment must be handled outside mandatory occupancy")
			case "off-grid-preview":
				foundOffGrid = slot.start.Format("2006-01-02T15:04") == "2099-02-03T09:05" && slot.end.Format("2006-01-02T15:04") == "2099-02-03T09:55"
			}
		}
		if !foundOffGrid {
			return scheduleResponse{}, fmt.Errorf("off-grid external occupancy missing from preview input")
		}
		if os.Getenv("CLINIC_CP_PREVIEW_TEST_SOLVER") == "adaptive" {
			result, stats, err := adaptiveCoursePreview(ctx, day, plans, catalog, cfg, occupied, absences, adaptivePreviewBudget)
			t.Logf("adaptive preview stats: %+v", stats)
			return result, err
		}
		if os.Getenv("CLINIC_CP_PREVIEW_TEST_SOLVER") == "1" {
			return createCourseScheduleCPTrial(ctx, day, plans, catalog, cfg, occupied, absences, nil, 15*time.Second, nil)
		}
		// Reproduce a valid solver response in the default DB-only test. This
		// exercises the same validation and preview handler without requiring
		// Python/OR-Tools on the host that runs PostgreSQL integration tests.
		candidate, err := validateOptimizedSchedule(day, plans, catalog, cfg, occupied, absences, []optimizedSlot{
			{PatientNumber: 1, ProcedureID: mandatoryA, StartAt: "2099-02-03T10:00", EndAt: "2099-02-03T10:30"},
			{PatientNumber: 1, ProcedureID: mandatoryB, StartAt: "2099-02-03T11:00", EndAt: "2099-02-03T11:30"},
		})
		if err != nil {
			return candidate, err
		}
		if err := validateGeneratedCourse(day, plans, catalog, cfg, occupied, absences, candidate); err != nil {
			return candidate, err
		}
		candidate.SearchStatus = "complete"
		return candidate, nil
	}
	var before, after string
	const fingerprint = `SELECT md5(COALESCE(string_agg(to_jsonb(a)::text,'' ORDER BY id),'')) FROM appointments a`
	if err := db.QueryRow(ctx, fingerprint).Scan(&before); err != nil {
		t.Fatal(err)
	}
	requestBody, _ := json.Marshal(scheduleRequest{Date: date, Preview: true})
	response := httptest.NewRecorder()
	api.generate(response, httptest.NewRequest(http.MethodPost, "/v1/schedules/generate", bytes.NewReader(requestBody)))
	if response.Code != http.StatusOK {
		t.Fatalf("read-only CP-SAT preview: %d %s", response.Code, response.Body.String())
	}
	var result scheduleResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.ScheduledCount != 2 || result.UnscheduledCount != 0 || result.OptionalRequestedCount != 1 || result.OptionalScheduledCount != 1 || result.OptionalSkippedCount != 0 || len(result.Appointments) != 2 {
		t.Fatalf("unexpected preview totals: %+v", result)
	}
	starts := map[string]string{}
	for _, item := range result.Appointments {
		starts[item.ProcedureID] = item.StartAt
		if item.StartAt[:10] == date {
			t.Fatalf("appointment placed on the absent day: %+v", item)
		}
	}
	if starts[mandatoryA] != "2099-02-03T10:00" || starts[mandatoryB] != "2099-02-03T11:00" {
		t.Fatalf("CP-SAT did not respect off-grid room occupancy and fixed room windows: %v", starts)
	}
	if err := db.QueryRow(ctx, fingerprint).Scan(&after); err != nil || before != after {
		t.Fatalf("preview changed the appointment snapshot: before=%s after=%s err=%v", before, after, err)
	}
	var reports int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM schedule_reports").Scan(&reports); err != nil || reports != 0 {
		t.Fatalf("preview persisted a schedule report: count=%d err=%v", reports, err)
	}
	t.Logf("read-only preview solver=%q placed=%d/2 protected_optional=1 unchanged=true", os.Getenv("CLINIC_CP_PREVIEW_TEST_SOLVER"), result.ScheduledCount)
}

func TestCPPreviewReadOnlyKeepsLegacyProtectedMandatory(t *testing.T) {
	db := cpDisposablePreviewDatabase(t)
	ctx := context.Background()
	const courseDate = "2099-02-02"
	const procedureID = "protected-mandatory-preview"
	for _, sql := range []string{
		`INSERT INTO procedures(id,name,duration_minutes,preparation_minutes,min_interval_days,default_weekly_count,room)
		 VALUES ('protected-mandatory-preview','Therapy',30,0,1,7,'room-a')`,
		`INSERT INTO day_plans(schedule_date) VALUES ('2099-02-02')`,
		`INSERT INTO day_plan_patients(schedule_date,patient_number,severity,stay_days,arrival_date,discharge_date)
		 VALUES ('2099-02-02',1,'medium',2,'2099-02-02','2099-02-03')`,
		`INSERT INTO day_plan_items(schedule_date,patient_number,procedure_id,position,session_count)
		 VALUES ('2099-02-02',1,'protected-mandatory-preview',0,2)`,
		`INSERT INTO appointments(id,title,start_at,end_at,color,status,generated_by_planner,manually_modified,patient_number,source_plan_date,room,is_optional)
		 VALUES ('legacy-protected-preview','Пациент 1 · Therapy','2099-02-02 09:00','2099-02-02 09:30','blue',
		 'scheduled',true,true,1,'2099-02-02','room-a',false)`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	api := &server{db: db}
	api.previewOptimizer = func(ctx context.Context, day time.Time, plans []patientPlan, procedures map[string]procedure, cfg settings, occupied []timeSlot, absences map[int]map[string]bool) (scheduleResponse, error) {
		if len(plans) != 1 || plans[0].ProcedureCounts[procedureID] != 1 || len(occupied) != 1 ||
			occupied[0].id != "legacy-protected-preview" || occupied[0].procedureID != procedureID {
			return scheduleResponse{}, fmt.Errorf("protected mandatory was not accounted for exactly once")
		}
		if os.Getenv("CLINIC_CP_PREVIEW_TEST_SOLVER") == "adaptive" {
			result, stats, err := adaptiveCoursePreview(ctx, day, plans, procedures, cfg, occupied, absences, adaptivePreviewBudget)
			t.Logf("adaptive preview stats: %+v", stats)
			return result, err
		}
		if os.Getenv("CLINIC_CP_PREVIEW_TEST_SOLVER") == "1" {
			return createCourseScheduleCPTrial(ctx, day, plans, procedures, cfg, occupied, absences, nil, 15*time.Second, nil)
		}
		candidate, err := validateOptimizedSchedule(day, plans, procedures, cfg, occupied, absences,
			[]optimizedSlot{{PatientNumber: 1, ProcedureID: procedureID, StartAt: "2099-02-03T09:00", EndAt: "2099-02-03T09:30"}})
		if err != nil {
			return candidate, err
		}
		if err := validateGeneratedCourse(day, plans, procedures, cfg, occupied, absences, candidate); err != nil {
			return candidate, err
		}
		candidate.SearchStatus = "complete"
		return candidate, nil
	}
	var before, after string
	const fingerprint = `SELECT md5(COALESCE(string_agg(to_jsonb(a)::text,'' ORDER BY id),'')) FROM appointments a`
	if err := db.QueryRow(ctx, fingerprint).Scan(&before); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(scheduleRequest{Date: courseDate, Preview: true})
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	api.generate(response, httptest.NewRequest(http.MethodPost, "/v1/schedules/generate", bytes.NewReader(body)))
	if response.Code != http.StatusOK {
		t.Fatalf("protected mandatory read-only preview: HTTP %d: %s", response.Code, response.Body.String())
	}
	var result scheduleResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.ScheduledCount != 2 || result.UnscheduledCount != 0 || len(result.Appointments) != 1 ||
		result.Appointments[0].StartAt[:10] != "2099-02-03" {
		t.Fatalf("protected mandatory was lost or rescheduled: %+v", result)
	}
	if err := db.QueryRow(ctx, fingerprint).Scan(&after); err != nil || before != after {
		t.Fatalf("protected appointment changed during read-only preview: %v", err)
	}
	var associated bool
	if err := db.QueryRow(ctx, `SELECT source_procedure_id IS NOT NULL FROM appointments WHERE id='legacy-protected-preview'`).Scan(&associated); err != nil || associated {
		t.Fatalf("legacy association was persisted during preview: associated=%t err=%v", associated, err)
	}
	t.Logf("read-only preview solver=%q placed=%d/2 protected_mandatory=1 legacy_association_unchanged=true", os.Getenv("CLINIC_CP_PREVIEW_TEST_SOLVER"), result.ScheduledCount)
}

// A real room-bound response must use the same room identity as Go, even
// with Unicode names. The partial result must remain a read-only preview.
func TestCPPreviewReadOnlyAdaptiveRoomShortage(t *testing.T) {
	if os.Getenv("CLINIC_CP_PREVIEW_TEST_SOLVER") != "adaptive" {
		t.Skip("explicit adaptive Python integration required")
	}
	db := cpDisposablePreviewDatabase(t)
	ctx := context.Background()
	const date = "2099-02-02"
	for _, sql := range []string{
		`INSERT INTO procedures(id,name,duration_minutes,preparation_minutes,min_interval_days,default_weekly_count,room)
		 VALUES ('preview-bath','Synthetic treatment',90,0,1,7,'Кабинет А')`,
		`INSERT INTO day_plans(schedule_date) VALUES ('2099-02-02')`,
		`INSERT INTO day_plan_patients(schedule_date,patient_number,severity,stay_days,arrival_date,discharge_date)
		 SELECT '2099-02-02',n,'medium',1,'2099-02-02','2099-02-02' FROM generate_series(1,4) AS n`,
		`INSERT INTO day_plan_items(schedule_date,patient_number,procedure_id,position,session_count)
		 SELECT '2099-02-02',n,'preview-bath',0,1 FROM generate_series(1,4) AS n`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	calls := 0
	var stats previewSearchStats
	api := &server{db: db}
	api.previewOptimizer = func(ctx context.Context, day time.Time, plans []patientPlan, catalog map[string]procedure, cfg settings, occupied []timeSlot, absences map[int]map[string]bool) (scheduleResponse, error) {
		calls++
		var result scheduleResponse
		var err error
		result, stats, err = adaptiveCoursePreview(ctx, day, plans, catalog, cfg, occupied, absences, adaptivePreviewBudget)
		return result, err
	}
	const fingerprint = `SELECT md5(COALESCE(string_agg(to_jsonb(a)::text,'' ORDER BY id),'')) FROM appointments a`
	var before, after string
	if err := db.QueryRow(ctx, fingerprint).Scan(&before); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(scheduleRequest{Date: date, Preview: true})
	response := httptest.NewRecorder()
	api.generate(response, httptest.NewRequest(http.MethodPost, "/v1/schedules/generate", bytes.NewReader(body)))
	if response.Code != http.StatusOK {
		t.Fatalf("adaptive partial preview HTTP %d: %s", response.Code, response.Body.String())
	}
	var result scheduleResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.ScheduledCount != 3 || result.UnscheduledCount != 1 || stats.Upper != 3 || stats.RoomBoundCalls != 1 || stats.RoomBoundRows != 1 || calls != 1 {
		t.Fatalf("unexpected partial result %d/%d stats=%+v calls=%d", result.ScheduledCount, result.UnscheduledCount, stats, calls)
	}
	// A normal generation must never use the separately configured preview
	// solver. The incomplete normal generation rolls back on this fixture.
	body, _ = json.Marshal(scheduleRequest{Date: date, SnapshotToken: result.SnapshotToken})
	normal := httptest.NewRecorder()
	api.generate(normal, httptest.NewRequest(http.MethodPost, "/v1/schedules/generate", bytes.NewReader(body)))
	if normal.Code != http.StatusUnprocessableEntity || calls != 1 {
		t.Fatalf("preview optimizer leaked into normal generation: status=%d calls=%d", normal.Code, calls)
	}
	if err := db.QueryRow(ctx, fingerprint).Scan(&after); err != nil || before != after {
		t.Fatal("calendar changed during partial preview or rejected normal generation", err)
	}
	var reports int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM schedule_reports").Scan(&reports); err != nil || reports != 0 {
		t.Fatal("partial preview persisted a report", err)
	}
	t.Logf("adaptive room shortage placed=3/4 stats=%+v unchanged=true normal_preview_calls=0", stats)
}

// Generated mandatory appointments only. Gaps include lunch/breaks; fixed
// and external occupancy are not included in these descriptive metrics.
type cpQuality struct {
	Generated, PatientDays, GapTotal, GapP90, RoomDays, RoomDaysHigh int
	GapMean, SpanMean, RoomMeanMinutes, RoomPeakPercent              float64
}

func cpSnapshotQuality(appointments []appointment, cfg settings) (cpQuality, error) {
	var q cpQuality
	type interval struct{ start, end int }
	type patientDay struct {
		patient int
		date    string
	}
	type roomDay struct{ room, date string }
	patients := map[patientDay][]interval{}
	rooms := map[roomDay]int{}
	for _, a := range appointments {
		if a.Optional {
			continue
		}
		if a.PatientNumber == nil {
			return q, fmt.Errorf("missing patient in generated appointment")
		}
		start, e1 := time.Parse("2006-01-02T15:04", a.StartAt)
		end, e2 := time.Parse("2006-01-02T15:04", a.EndAt)
		if e1 != nil || e2 != nil || !end.After(start) || start.Format("2006-01-02") != end.Format("2006-01-02") {
			return q, fmt.Errorf("invalid appointment interval for quality metrics")
		}
		d := start.Format("2006-01-02")
		key := patientDay{*a.PatientNumber, d}
		patients[key] = append(patients[key], interval{start.Hour()*60 + start.Minute(), end.Hour()*60 + end.Minute()})
		if roomKey(a.Room) != "" {
			rooms[roomDay{roomKey(a.Room), d}] += int(end.Sub(start).Minutes())
		}
		q.Generated++
	}
	gaps := []int{}
	spanTotal := 0
	for _, items := range patients {
		sort.Slice(items, func(i, j int) bool { return items[i].start < items[j].start })
		gap := 0
		for i := 1; i < len(items); i++ {
			if items[i].start < items[i-1].end {
				return q, fmt.Errorf("overlapping generated patient appointments")
			}
			gap += items[i].start - items[i-1].end
		}
		gaps = append(gaps, gap)
		q.GapTotal += gap
		spanTotal += items[len(items)-1].end - items[0].start
	}
	q.PatientDays = len(gaps)
	if len(gaps) > 0 {
		sort.Ints(gaps)
		q.GapP90 = gaps[(9*len(gaps)+9)/10-1]
		q.GapMean = float64(q.GapTotal) / float64(len(gaps))
		q.SpanMean = float64(spanTotal) / float64(len(gaps))
	}
	roomMinutes := 0
	for key, minutes := range rooms {
		day, err := time.ParseInLocation("2006-01-02", key.date, time.Local)
		if err != nil {
			return q, err
		}
		capacity := 0
		for _, w := range courseWorkWindows(cfg.dayAt(day)) {
			capacity += w.end - w.start
		}
		if capacity <= 0 || minutes > capacity {
			return q, fmt.Errorf("invalid room-day load")
		}
		pct := 100 * float64(minutes) / float64(capacity)
		if pct > q.RoomPeakPercent {
			q.RoomPeakPercent = pct
		}
		if pct >= 90 {
			q.RoomDaysHigh++
		}
		roomMinutes += minutes
	}
	q.RoomDays = len(rooms)
	if q.RoomDays > 0 {
		q.RoomMeanMinutes = float64(roomMinutes) / float64(q.RoomDays)
	}
	return q, nil
}

func TestCPSnapshotQuality(t *testing.T) {
	n := 1
	cfg := settings{WorkWeek: defaultWorkWeek()}
	a := []appointment{
		{PatientNumber: &n, Room: "a", StartAt: "2026-12-01T10:00", EndAt: "2026-12-01T10:30"},
		{PatientNumber: &n, Room: "a", StartAt: "2026-12-01T09:00", EndAt: "2026-12-01T09:30"},
		{PatientNumber: &n, Room: "b", StartAt: "2026-12-02T09:00", EndAt: "2026-12-02T10:00"},
		{PatientNumber: &n, Optional: true, StartAt: "2026-12-01T09:30", EndAt: "2026-12-01T10:00"},
	}
	q, err := cpSnapshotQuality(a, cfg)
	if err != nil || q.Generated != 3 || q.PatientDays != 2 || q.GapTotal != 30 || q.GapMean != 15 || q.GapP90 != 30 || q.SpanMean != 75 || q.RoomDays != 2 || q.RoomMeanMinutes != 60 {
		t.Fatalf("unexpected quality: %+v, %v", q, err)
	}
}
