package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Prototype admission at the HTTP boundary, before acquiring a DB snapshot.
// Test-only: no new production configuration, routes or default optimizer.
func candidatePreviewGate(next http.Handler) http.Handler {
	active := make(chan struct{}, 1)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/schedules/generate" {
			next.ServeHTTP(w, r)
			return
		}
		select {
		case active <- struct{}{}:
			defer func() { <-active }()
		default:
			w.Header().Set("Retry-After", "1")
			writeError(w, http.StatusServiceUnavailable, "preview busy; retry later")
			return
		}
		if r.Context().Err() != nil {
			writeError(w, http.StatusServiceUnavailable, "preview request cancelled")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func TestCandidatePreviewGate(t *testing.T) {
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	handler := candidatePreviewGate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			close(entered)
			<-release
		}
		w.WriteHeader(http.StatusOK)
	}))
	go func() {
		defer close(done)
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/v1/schedules/generate", nil))
	}()
	defer func() { close(release); <-done }()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("gate not entered")
	}
	busy := httptest.NewRecorder()
	handler.ServeHTTP(busy, httptest.NewRequest(http.MethodPost, "/v1/schedules/generate", nil))
	if busy.Code != http.StatusServiceUnavailable || busy.Header().Get("Retry-After") == "" || calls.Load() != 1 {
		t.Fatal("overload entered protected handler")
	}
	health := httptest.NewRecorder()
	handler.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if health.Code != http.StatusOK || calls.Load() != 2 {
		t.Fatal("health blocked")
	}
}

func seedCandidateCourse(t *testing.T, db *pgxpool.Pool, c planted15Case) {
	t.Helper()
	api := &server{db: db}
	call := func(path string, value any, handler func(http.ResponseWriter, *http.Request)) {
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPut, path, bytes.NewReader(raw))
		if path == "/v1/procedures" {
			r = catalogMutationRequest(t, api, http.MethodPut, path, bytes.NewReader(raw))
		}
		w := httptest.NewRecorder()
		handler(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("fixture %s: %d %s", path, w.Code, w.Body.String())
		}
	}
	procedures := []procedure{}
	for _, p := range c.input.procedures {
		if p.DefaultSessionCount == 0 {
			p.DefaultSessionCount = 1
		}
		procedures = append(procedures, p)
	}
	sort.Slice(procedures, func(i, j int) bool { return procedures[i].ID < procedures[j].ID })
	call("/v1/procedures", procedures, api.saveProcedures)
	cfg := c.input.cfg
	cfg.DisplayStartHour = 8
	cfg.DisplayEndHour = 18
	call("/v1/calendar-settings", cfg, api.saveSettings)
	date := c.input.start.Format("2006-01-02")
	// Offline models allow an alternative with zero prescribed sessions,
	// but the public API requires every alternative to be selected. Remove
	// only unusable alternatives in this fixture; keep the original oracle
	// for auditing. A single remaining choice is the equivalent scalar rule.
	plans := append([]patientPlan(nil), c.fullPlans...)
	for i := range plans {
		p := &plans[i]
		p.ProcedurePrerequisites = map[string]string{}
		for target, prep := range c.fullPlans[i].ProcedurePrerequisites {
			p.ProcedurePrerequisites[target] = prep
		}
		p.ProcedurePrerequisiteAlternatives = map[string][]string{}
		for target, choices := range c.fullPlans[i].ProcedurePrerequisiteAlternatives {
			allowed := []string{}
			for _, prep := range choices {
				if p.ProcedureCounts[prep] > 0 {
					allowed = append(allowed, prep)
				}
			}
			switch len(allowed) {
			case 0:
				t.Fatal("fixture cannot represent a required preparation")
			case 1:
				p.ProcedurePrerequisites[target] = allowed[0]
			default:
				p.ProcedurePrerequisiteAlternatives[target] = allowed
			}
		}
	}
	call("/v1/day-plans", dayPlan{Date: date, Plans: plans}, api.saveDayPlan)
	ctx := context.Background()
	protected := map[string]appointment{}
	for _, a := range c.protected {
		protected[a.ID] = a
	}
	for i, s := range c.input.occupied {
		id := fmt.Sprintf("external-fixture-%d", i)
		var source, proc any
		generated, manual := false, false
		if a, ok := protected[s.id]; ok {
			id = a.ID
			source = date
			proc = a.ProcedureID
			generated = true
			manual = true
		}
		if _, err := db.Exec(ctx, `INSERT INTO appointments(id,title,start_at,end_at,color,status,generated_by_planner,manually_modified,patient_number,source_plan_date,source_procedure_id,room,is_optional)
			VALUES($1,'Synthetic integration fixture',$2,$3,'blue','scheduled',$4,$5,$6,$7,$8,$9,false)`, id, s.start.Format("2006-01-02T15:04"), s.end.Format("2006-01-02T15:04"), generated, manual, s.patient, source, proc, s.room); err != nil {
			t.Fatal(err)
		}
	}
	for n, dates := range c.input.absences {
		for d, absent := range dates {
			if absent {
				if _, err := db.Exec(ctx, `INSERT INTO patient_absences(schedule_date,patient_number,from_date,to_date,reason) VALUES($1,$2,$3,$3,'other')`, date, n, d); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

func candidateDBFingerprint(t *testing.T, db *pgxpool.Pool) string {
	t.Helper()
	var fingerprint string
	if err := db.QueryRow(context.Background(), `SELECT
		(SELECT md5(COALESCE(string_agg(to_jsonb(a)::text,'' ORDER BY id),'')) FROM appointments a) ||
		(SELECT md5(COALESCE(string_agg(to_jsonb(a)::text,'' ORDER BY schedule_date),'')) FROM schedule_reports a) ||
		(SELECT md5(COALESCE(string_agg(to_jsonb(a)::text,'' ORDER BY schedule_date),'')) FROM day_plans a)`).Scan(&fingerprint); err != nil {
		t.Fatal(err)
	}
	return fingerprint
}

// Actual TCP requests, real PostgreSQL snapshot and real 20-second solver.
// The opt-in fixture uses the same protected case06 as the offline matrix;
// witness rows never enter the candidate's hints. Dedicated DB only.
func TestCandidatePreviewHTTPIntegration(t *testing.T) {
	if os.Getenv("CLINIC_CP_CANDIDATE_HTTP") != "1" {
		t.Skip("explicit isolated HTTP candidate test required")
	}
	db := cpDisposablePreviewDatabase(t)
	c, err := makeLinkedProtectedCase(6)
	if err != nil {
		t.Fatal(err)
	}
	seedCandidateCourse(t, db, c)
	before := candidateDBFingerprint(t, db)
	date := c.input.start.Format("2006-01-02")
	body, _ := json.Marshal(scheduleRequest{Date: date, Preview: true})
	type callResult struct {
		code    int
		result  scheduleResponse
		elapsed time.Duration
		retry   string
		err     error
	}
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	var calls atomic.Int32
	statsCh := make(chan previewSearchStats, 4)
	api := &server{db: db, previewOnly: true, previewOptimizer: func(ctx context.Context, day time.Time, plans []patientPlan, cat map[string]procedure, cfg settings, occupied []timeSlot, absences map[int]map[string]bool) (scheduleResponse, error) {
		if calls.Add(1) == 1 {
			entered <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
				return scheduleResponse{}, ctx.Err()
			}
		}
		if mandatoryDemand(plans, cat) != c.fullDemand-len(c.protected) {
			return scheduleResponse{}, fmt.Errorf("residual demand changed in API")
		}
		r, stats, e := adaptiveCoursePreviewTrial(ctx, day, plans, cat, cfg, occupied, absences, adaptivePreviewBudget, true)
		statsCh <- stats
		if e == nil {
			e = validateGeneratedCourse(day, plans, cat, cfg, occupied, absences, r)
		}
		return r, e
	}}
	srv := httptest.NewUnstartedServer(withHeaders(candidatePreviewGate(api.routes())))
	srv.Config.ReadHeaderTimeout = 5 * time.Second
	srv.Config.ReadTimeout = 10 * time.Second
	srv.Config.WriteTimeout = 30 * time.Second
	srv.Start()
	defer srv.Close()
	client := srv.Client()
	client.Timeout = 30 * time.Second
	post := func(ctx context.Context, payload []byte) callResult {
		start := time.Now()
		req, e := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/v1/schedules/generate", bytes.NewReader(payload))
		if e != nil {
			return callResult{err: e}
		}
		resp, e := client.Do(req)
		if e != nil {
			return callResult{err: e, elapsed: time.Since(start)}
		}
		defer resp.Body.Close()
		out := callResult{code: resp.StatusCode, retry: resp.Header.Get("Retry-After"), elapsed: time.Since(start)}
		if out.code == http.StatusOK {
			out.err = json.NewDecoder(resp.Body).Decode(&out.result)
		} else {
			_, out.err = io.Copy(io.Discard, resp.Body)
		}
		out.elapsed = time.Since(start)
		return out
	}
	first := make(chan callResult, 1)
	go func() { first <- post(context.Background(), body) }()
	// Always release the held request before closing the server on failure.
	released := false
	defer func() {
		if !released {
			close(release)
		}
	}()
	select {
	case <-entered:
	case r := <-first:
		t.Fatalf("first request failed before optimizer: HTTP=%d err=%v", r.code, r.err)
	case <-time.After(5 * time.Second):
		t.Fatal("optimizer not entered")
	}
	overload := make(chan callResult, 4)
	for i := 0; i < 4; i++ {
		go func() { overload <- post(context.Background(), body) }()
	}
	for i := 0; i < 4; i++ {
		r := <-overload
		if r.err != nil || r.code != http.StatusServiceUnavailable || r.retry == "" || r.elapsed > 2*time.Second {
			t.Fatalf("overload HTTP=%d elapsed=%v err=%v", r.code, r.elapsed, r.err)
		}
		t.Logf("HTTP_OVERLOAD code=%d seconds=%.3f", r.code, r.elapsed.Seconds())
	}
	if calls.Load() != 1 {
		t.Fatal("concurrent optimizer invocation")
	}
	health, e := client.Get(srv.URL + "/healthz")
	if e != nil {
		t.Fatal(e)
	}
	health.Body.Close()
	if health.StatusCode != http.StatusNoContent {
		t.Fatal("health not available")
	}
	close(release)
	released = true
	check := func(label string, r callResult, requireFull bool) {
		t.Helper()
		if r.err != nil || r.code != http.StatusOK {
			t.Fatalf("%s HTTP=%d err=%v", label, r.code, r.err)
		}
		result := r.result
		if result.ScheduledCount+result.UnscheduledCount != c.fullDemand || (requireFull && result.UnscheduledCount != 0) {
			t.Fatalf("%s count %d/%d", label, result.ScheduledCount, c.fullDemand)
		}
		residual := result
		residual.ScheduledCount -= len(c.protected)
		if e := auditLinkedProtected(c, residual); e != nil {
			t.Fatalf("%s independent audit: %v", label, e)
		}
		stats := <-statsCh
		t.Logf("HTTP_CANDIDATE label=%s placed=%d/%d seconds=%.3f fallback=%d calls=%d responses=%d phases=%v", label, result.ScheduledCount, c.fullDemand, r.elapsed.Seconds(), stats.FallbackPlaced, stats.SolverCalls, stats.SolverResponses, len(stats.Phases))
		if label == "missing-python" && (stats.SolverCalls == 0 || stats.SolverResponses != 0 ||
			(result.UnscheduledCount > 0 && result.SearchStatus == "complete")) {
			t.Fatal("missing-Python fixture did not exercise the validated fallback")
		}
		if requireFull && r.elapsed >= 30*time.Second {
			t.Fatal("HTTP deadline exceeded")
		}
	}
	check("accepted", <-first, true)
	check("retry", post(context.Background(), body), true)
	// Missing Python exercises the pre-existing validated Go fallback; it
	// must not misreport a partial solution as complete or write anything.
	t.Setenv("CLINIC_OPTIMIZER_PYTHON", filepath.Join(t.TempDir(), "missing-python"))
	check("missing-python", post(context.Background(), body), false)
	writeBody, _ := json.Marshal(scheduleRequest{Date: date})
	if r := post(context.Background(), writeBody); r.code != http.StatusForbidden || r.err != nil {
		t.Fatalf("write route HTTP=%d err=%v", r.code, r.err)
	}
	if calls.Load() != 3 {
		t.Fatalf("unexpected optimizer invocations: %d", calls.Load())
	}
	if candidateDBFingerprint(t, db) != before {
		t.Fatal("candidate changed the calendar or report")
	}
}

// Deterministic cancellation at the actual HTTP boundary while the read-only
// transaction is held. Child-process interruption is covered separately by
// TestSegmentCheckpointInterruptedProcess and TestSegmentCheckpointRealSolverKill.
func TestCandidatePreviewHTTPCancellation(t *testing.T) {
	if os.Getenv("CLINIC_CP_CANDIDATE_HTTP") != "1" {
		t.Skip("explicit isolated HTTP candidate test required")
	}
	db := cpDisposablePreviewDatabase(t)
	c, err := makeLinkedProtectedCase(1)
	if err != nil {
		t.Fatal(err)
	}
	seedCandidateCourse(t, db, c)
	before := candidateDBFingerprint(t, db)
	entered, exited := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	api := &server{db: db, previewOnly: true, previewOptimizer: func(ctx context.Context, day time.Time, plans []patientPlan, cat map[string]procedure, cfg settings, occupied []timeSlot, absences map[int]map[string]bool) (scheduleResponse, error) {
		if calls.Add(1) == 1 {
			close(entered)
			<-ctx.Done()
			close(exited)
			return scheduleResponse{}, ctx.Err()
		}
		r, _, e := adaptiveCoursePreviewTrial(ctx, day, plans, cat, cfg, occupied, absences, adaptivePreviewBudget, true)
		return r, e
	}}
	srv := httptest.NewServer(candidatePreviewGate(api.routes()))
	defer srv.Close()
	client := srv.Client()
	client.Timeout = 30 * time.Second
	raw, _ := json.Marshal(scheduleRequest{Date: c.input.start.Format("2006-01-02"), Preview: true})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	request, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/v1/schedules/generate", bytes.NewReader(raw))
	done := make(chan error, 1)
	go func() {
		resp, e := client.Do(request)
		if resp != nil {
			resp.Body.Close()
		}
		done <- e
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("cancel fixture did not enter")
	}
	start := time.Now()
	cancel()
	select {
	case <-exited:
	case <-time.After(2 * time.Second):
		t.Fatal("cancellation not propagated")
	}
	if e := <-done; e == nil {
		t.Fatal("cancelled request succeeded")
	}
	deadline := time.Now().Add(2 * time.Second)
	for db.Stat().AcquiredConns() != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if db.Stat().AcquiredConns() != 0 {
		t.Fatal("cancelled transaction retained pool connection")
	}
	t.Logf("HTTP_CANCEL propagated=true released=true seconds=%.3f", time.Since(start).Seconds())
	// Gate must become reusable, not leak a permit on the cancelled path.
	for {
		resp, e := client.Post(srv.URL+"/v1/schedules/generate", "application/json", bytes.NewReader(raw))
		if e != nil {
			t.Fatal(e)
		}
		if resp.StatusCode == http.StatusServiceUnavailable && time.Now().Before(deadline) {
			resp.Body.Close()
			time.Sleep(10 * time.Millisecond)
			continue
		}
		var result scheduleResponse
		e = json.NewDecoder(resp.Body).Decode(&result)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || e != nil || result.ScheduledCount != c.fullDemand || result.UnscheduledCount != 0 {
			t.Fatalf("retry after cancellation: HTTP=%d count=%d err=%v", resp.StatusCode, result.ScheduledCount, e)
		}
		result.ScheduledCount -= len(c.protected)
		if e := auditLinkedProtected(c, result); e != nil {
			t.Fatal(e)
		}
		break
	}
	if candidateDBFingerprint(t, db) != before {
		t.Fatal("cancel or retry changed calendar")
	}
}

// Test-only exec wrapper records the real child PID without changing its input,
// output or scheduling policy. Exercise overload and cancellation after Python
// has actually started, then independently audit a fresh full HTTP retry.
func TestCandidatePreviewHTTPLiveSolver(t *testing.T) {
	if os.Getenv("CLINIC_CP_CANDIDATE_HTTP") != "1" || runtime.GOOS != "linux" {
		t.Skip("explicit isolated Linux HTTP candidate test required")
	}
	db := cpDisposablePreviewDatabase(t)
	c, err := makeLinkedProtectedCase(6)
	if err != nil {
		t.Fatal(err)
	}
	seedCandidateCourse(t, db, c)
	before := candidateDBFingerprint(t, db)
	python := os.Getenv("CLINIC_OPTIMIZER_PYTHON")
	if python == "" {
		python = "python3"
	}
	python, err = exec.LookPath(python)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	marker := filepath.Join(dir, "pids")
	wrapper := filepath.Join(dir, "python-wrapper")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\nprintf '%s\\n' \"$$\" >> \"$CLINIC_TEST_PID_FILE\"\nexec \"$CLINIC_TEST_REAL_PYTHON\" \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLINIC_TEST_PID_FILE", marker)
	t.Setenv("CLINIC_TEST_REAL_PYTHON", python)
	t.Setenv("CLINIC_OPTIMIZER_PYTHON", wrapper)
	var calls atomic.Int32
	finished := make(chan struct{}, 2)
	api := &server{db: db, previewOnly: true, previewOptimizer: func(ctx context.Context, day time.Time, plans []patientPlan, cat map[string]procedure, cfg settings, occupied []timeSlot, absences map[int]map[string]bool) (scheduleResponse, error) {
		calls.Add(1)
		defer func() { finished <- struct{}{} }()
		if mandatoryDemand(plans, cat) != c.fullDemand-len(c.protected) {
			return scheduleResponse{}, fmt.Errorf("residual demand changed in API")
		}
		r, _, e := adaptiveCoursePreviewTrial(ctx, day, plans, cat, cfg, occupied, absences, adaptivePreviewBudget, true)
		return r, e
	}}
	srv := httptest.NewServer(candidatePreviewGate(api.routes()))
	defer srv.Close()
	client := srv.Client()
	client.Timeout = 30 * time.Second
	body, _ := json.Marshal(scheduleRequest{Date: c.input.start.Format("2006-01-02"), Preview: true})
	url := srv.URL + "/v1/schedules/generate"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		resp, e := client.Do(request)
		if resp != nil {
			resp.Body.Close()
		}
		done <- e
	}()
	pids := func() []string {
		raw, _ := os.ReadFile(marker)
		return strings.Fields(string(raw))
	}
	activePython := func(pid string) bool {
		if n, e := strconv.Atoi(pid); e != nil || n <= 1 {
			return false
		}
		raw, e := os.ReadFile(filepath.Join("/proc", pid, "cmdline"))
		return e == nil && bytes.Contains(raw, []byte("python")) && bytes.Contains(raw, []byte("/app/optimizer/")) && !bytes.Contains(raw, []byte(wrapper))
	}
	var pid string
	for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline) && pid == ""; {
		for _, p := range pids() {
			if activePython(p) {
				pid = p
				break
			}
		}
		if pid == "" {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if pid == "" {
		t.Fatal("real Python child did not start")
	}
	type overloadResult struct {
		code    int
		retry   string
		elapsed time.Duration
		err     error
	}
	overload := make(chan overloadResult, 4)
	for i := 0; i < cap(overload); i++ {
		go func() {
			start := time.Now()
			resp, e := client.Post(url, "application/json", bytes.NewReader(body))
			r := overloadResult{err: e, elapsed: time.Since(start)}
			if resp != nil {
				r.code, r.retry = resp.StatusCode, resp.Header.Get("Retry-After")
				resp.Body.Close()
			}
			overload <- r
		}()
	}
	for i := 0; i < cap(overload); i++ {
		r := <-overload
		if r.err != nil || r.code != http.StatusServiceUnavailable || r.retry != "1" || r.elapsed > 2*time.Second {
			t.Fatalf("live overload: %+v", r)
		}
		t.Logf("HTTP_LIVE_OVERLOAD code=%d seconds=%.3f", r.code, r.elapsed.Seconds())
	}
	health, err := client.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	health.Body.Close()
	if health.StatusCode != http.StatusNoContent || calls.Load() != 1 || !activePython(pid) {
		t.Fatal("health, admission, or live child assertion failed")
	}
	start := time.Now()
	cancel()
	select {
	case e := <-done:
		if e == nil {
			t.Fatal("cancelled live request succeeded")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("client cancellation did not return")
	}
	select {
	case <-finished:
	case <-time.After(3 * time.Second):
		t.Fatal("live optimizer did not exit after cancellation")
	}
	deadline := time.Now().Add(2 * time.Second)
	for db.Stat().AcquiredConns() != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if db.Stat().AcquiredConns() != 0 {
		t.Fatal("live cancellation retained pool connection")
	}
	for _, p := range pids() {
		if _, e := os.Stat(filepath.Join("/proc", p)); !os.IsNotExist(e) {
			t.Fatalf("child PID %s not reaped after cancellation: %v", p, e)
		}
	}
	t.Logf("HTTP_LIVE_CANCEL child_reaped=true db_released=true seconds=%.3f", time.Since(start).Seconds())
	start = time.Now()
	for {
		resp, e := client.Post(url, "application/json", bytes.NewReader(body))
		if e != nil {
			t.Fatal(e)
		}
		if resp.StatusCode == http.StatusServiceUnavailable && time.Now().Before(deadline) {
			resp.Body.Close()
			time.Sleep(10 * time.Millisecond)
			continue
		}
		var result scheduleResponse
		e = json.NewDecoder(resp.Body).Decode(&result)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || e != nil || result.ScheduledCount != c.fullDemand || result.UnscheduledCount != 0 {
			t.Fatalf("live retry HTTP=%d count=%d err=%v", resp.StatusCode, result.ScheduledCount, e)
		}
		result.ScheduledCount -= len(c.protected)
		if e := auditLinkedProtected(c, result); e != nil {
			t.Fatal(e)
		}
		t.Logf("HTTP_LIVE_RETRY placed=%d/%d seconds=%.3f", c.fullDemand, c.fullDemand, time.Since(start).Seconds())
		break
	}
	if calls.Load() != 2 || candidateDBFingerprint(t, db) != before {
		t.Fatal("live cancellation or retry changed calendar or admission count")
	}
}
