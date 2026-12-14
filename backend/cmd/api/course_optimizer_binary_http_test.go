package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// Run only inside the production image against dedicated disposable PostgreSQL.
// The actual packaged executable (not an httptest handler or fake solver)
// handles every preview, apply and calendar request.
func TestProductionHybridBinaryHTTP(t *testing.T) {
	if os.Getenv("CLINIC_TEST_PRODUCTION_BINARY") != "1" {
		t.Skip("explicit packaged API test required")
	}
	db := cpDisposablePreviewDatabase(t)
	ctx := context.Background()
	var schema string
	if err := db.QueryRow(ctx, "SELECT current_schema()").Scan(&schema); err != nil {
		t.Fatal(err)
	}
	// The isolated fixture helper has already applied every migration. Record
	// that exact ledger so the real binary can start against this test schema.
	if _, err := db.Exec(ctx, `CREATE TABLE schema_migrations (name TEXT PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL DEFAULT now())`); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob("../../migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatal("migration files missing", err)
	}
	for _, file := range files {
		if _, err := db.Exec(ctx, "INSERT INTO schema_migrations(name) VALUES($1)", filepath.Base(file)); err != nil {
			t.Fatal(err)
		}
	}
	c, err := makePlanted15Case(5)
	if err != nil {
		t.Fatal(err)
	}
	seedCandidateCourse(t, db, c)
	plan, err := loadDayPlan(ctx, db, c.input.start.Format("2006-01-02"))
	if err != nil {
		t.Fatal(err)
	}
	dsn, err := url.Parse(os.Getenv("CLINIC_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	params := dsn.Query()
	params.Set("search_path", schema)
	dsn.RawQuery = params.Encode()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	listener.Close()
	cmd := exec.Command("/app/clinic-api")
	cmd.Dir = "/app"
	cmd.Env = append(os.Environ(), "DATABASE_URL="+dsn.String(), "LISTEN_ADDR="+addr, "CLINIC_SCHEDULE_OPTIMIZER=adaptive-cp-sat", "CLINIC_TIMEZONE=Asia/Omsk")
	logFile, err := os.CreateTemp(t.TempDir(), "backend-*.log")
	if err != nil {
		t.Fatal(err)
	}
	defer logFile.Close()
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if t.Failed() {
			raw, _ := os.ReadFile(logFile.Name())
			t.Log(string(raw))
		}
	}()
	base := "http://" + addr
	client := &http.Client{Timeout: 30 * time.Second}
	ready := false
	for until := time.Now().Add(15 * time.Second); time.Now().Before(until); {
		resp, e := client.Get(base + "/healthz")
		if e == nil {
			resp.Body.Close()
			if resp.StatusCode == 204 {
				ready = true
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !ready {
		t.Fatal("packaged API not healthy")
	}
	request := func(method, path string, body any, want int, dest any) {
		t.Helper()
		var reader io.Reader
		if body != nil {
			raw, e := json.Marshal(body)
			if e != nil {
				t.Fatal(e)
			}
			reader = bytes.NewReader(raw)
		}
		req, e := http.NewRequest(method, base+path, reader)
		if e != nil {
			t.Fatal(e)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, e := client.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		raw, e := io.ReadAll(resp.Body)
		if e != nil || resp.StatusCode != want {
			t.Fatalf("%s %s: HTTP %d expected %d: %s (%v)", method, path, resp.StatusCode, want, raw, e)
		}
		if dest != nil {
			if e := json.Unmarshal(raw, dest); e != nil {
				t.Fatal(e)
			}
		}
	}
	preview := func(operation string) scheduleResponse {
		t.Helper()
		var r scheduleResponse
		request("POST", "/v1/schedules/"+operation, scheduleRequest{PlanID: plan.PlanID, Preview: true}, 200, &r)
		return r
	}
	apply := func(operation string, p scheduleResponse) {
		t.Helper()
		var r scheduleResponse
		req := scheduleRequest{PlanID: plan.PlanID, SnapshotToken: p.SnapshotToken, PreserveAppointmentIDs: p.PreserveAppointmentIDs}
		request("POST", "/v1/schedules/"+operation, req, 200, &r)
		if !reflect.DeepEqual(p.Appointments, r.Appointments) {
			t.Fatal("apply returned different appointments")
		}
		request("POST", "/v1/schedules/"+operation, req, 409, nil)
	}
	calendar := func() map[string]appointment {
		t.Helper()
		result := map[string]appointment{}
		for _, p := range plan.Plans {
			var rows []appointment
			request("GET", "/v1/appointments?planId="+plan.PlanID+"&courseId="+p.CourseID, nil, 200, &rows)
			for _, a := range rows {
				result[a.ID] = a
			}
		}
		return result
	}
	checkRows := func(expected []appointment, actual map[string]appointment) {
		t.Helper()
		for _, a := range expected {
			if !reflect.DeepEqual(a, actual[a.ID]) {
				t.Fatalf("persisted appointment differs from preview: %s", a.ID)
			}
		}
	}
	before := candidateDBFingerprint(t, db)
	p := preview("generate")
	if p.OptimizerMode != "adaptive-cp-sat" || p.OptimizerOutcome != "cp-sat-evaluated" || p.UnscheduledCount != 0 || p.ScheduledCount != c.fullDemand {
		t.Fatalf("expected full CP-SAT-evaluated preview, got %s %s %d/%d", p.OptimizerMode, p.OptimizerOutcome, p.ScheduledCount, c.fullDemand)
	}
	if err := referenceValidate(c.input, p); err != nil {
		t.Fatal(err)
	}
	if err := jointAudit(c.input.start, c.input.plans, c.input.procedures, c.input.cfg, c.input.occupied, c.input.absences, p); err != nil {
		t.Fatal(err)
	}
	if candidateDBFingerprint(t, db) != before {
		t.Fatal("preview modified DB")
	}
	apply("generate", p)
	rows := calendar()
	checkRows(p.Appointments, rows)
	if len(rows) != len(p.Appointments) {
		t.Fatal("unexpected saved row count")
	}
	// Remove one ordinary generated session through the same real API to create
	// a missing treatment, then preserve all remaining rows byte-for-byte.
	missing := p.Appointments[0]
	request("DELETE", "/v1/appointments/"+missing.ID, nil, 204, nil)
	kept := calendar()
	if len(kept) != len(rows) || kept[missing.ID].Status != "cancelled" {
		t.Fatal("failed to cancel a session")
	}
	s := preview("supplement")
	if s.OptimizerMode != "adaptive-cp-sat" || s.UnscheduledCount != 0 || s.AddedCount != 1 || s.RemovedCount != 0 || s.PreservedCount != len(kept)-1 {
		t.Fatalf("unexpected supplement counts: %d %d %d %d", s.UnscheduledCount, s.AddedCount, s.RemovedCount, s.PreservedCount)
	}
	if !reflect.DeepEqual(calendar(), kept) {
		t.Fatal("supplement preview changed existing rows")
	}
	apply("supplement", s)
	final := calendar()
	checkRows(s.Appointments, final)
	for id, a := range kept {
		if !reflect.DeepEqual(final[id], a) {
			t.Fatal("supplement changed an existing appointment")
		}
	}
	all := scheduleResponse{ScheduledCount: c.fullDemand, Appointments: []appointment{}}
	for _, a := range final {
		if a.Status != "cancelled" {
			all.Appointments = append(all.Appointments, a)
		}
	}
	if err := referenceValidate(c.input, all); err != nil {
		t.Fatal(err)
	}
	if err := jointAudit(c.input.start, c.input.plans, c.input.procedures, c.input.cfg, c.input.occupied, c.input.absences, all); err != nil {
		t.Fatal(err)
	}
	t.Logf("PACKAGED_HYBRID_HTTP full=%d outcome=%s supplement_added=%d preserved=%d audit=PASS", p.ScheduledCount, p.OptimizerOutcome, s.AddedCount, s.PreservedCount)
}
