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
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Only invoked by the isolated synthetic PostgreSQL harness, with
// CLINIC_CP_RC_STANDALONE=1 and the test binary mounted into the RC image.
// No production DB, listeners or write-capable credentials are used by main().
func testCandidateStandaloneRC(t *testing.T, admin *pgxpool.Pool, role, password, schema string, c planted15Case, fingerprint string) {
	t.Helper()
	entrypoint := "/app/cpsat-preview-entrypoint.sh"
	if st, err := os.Stat(entrypoint); err != nil || st.IsDir() {
		t.Fatal("RC entrypoint not present: run this opt-in test inside the preview image")
	}
	parsed, err := url.Parse(os.Getenv("CLINIC_TEST_DATABASE_URL"))
	if err != nil || parsed.Scheme != "postgres" {
		t.Fatal("disposable test database URL is invalid")
	}
	parsed.User = url.UserPassword(role, password)
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	limitedDSN := parsed.String()
	runnerToken := "disposable-rc-runner-0000000000000000000000000001"
	auditorToken := "disposable-rc-auditor-000000000000000000000000002"
	fixture := shadowAuthFixtureJSON(runnerToken, auditorToken)
	authFile := t.TempDir() + "/shadow-auth.json"
	if err := os.WriteFile(authFile, fixture, 0600); err != nil {
		t.Fatal(err)
	}
	childEnv := []string{
		"PATH=/usr/local/bin:/usr/bin:/bin",
		"HOME=/tmp", "TZ=Asia/Omsk", "PYTHONDONTWRITEBYTECODE=1",
		"OPENBLAS_NUM_THREADS=1", "OMP_NUM_THREADS=1",
		"DATABASE_URL=" + limitedDSN,
		"CLINIC_TIMEZONE=Asia/Omsk",
		"CLINIC_PREVIEW_ONLY_SERVER=1",
		"CLINIC_COURSE_PREVIEW_OPTIMIZER=adaptive-cp-sat",
		"CLINIC_SHADOW_AUTH_FILE=" + authFile,
		"CLINIC_OPTIMIZER_SCRIPT=/app/optimizer/cpsat_compact.py",
		"CLINIC_OPTIMIZER_PYTHON=python3",
	}
	// Verify the image rejects a non-existent DB, rather than silently
	// continuing to run its HTTP API. Do not print child output or secrets.
	badCtx, badCancel := context.WithTimeout(context.Background(), 6*time.Second)
	bad := exec.CommandContext(badCtx, entrypoint)
	bad.Env = append(append([]string(nil), childEnv...),
		"DATABASE_URL=postgres://nobody:synthetic@127.0.0.1:1/absent?sslmode=disable")
	var badLog bytes.Buffer
	bad.Stdout, bad.Stderr = &badLog, &badLog
	badErr := bad.Run()
	badCancel()
	if badErr == nil || strings.Contains(badLog.String(), "synthetic") ||
		strings.Contains(badLog.String(), limitedDSN) {
		t.Fatal("RC missing-DB startup was accepted or credentials were logged")
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()
	ctx, cancel := context.WithCancel(context.Background())
	child := exec.CommandContext(ctx, entrypoint)
	child.Env = append(childEnv, "LISTEN_ADDR="+address)
	var output bytes.Buffer
	child.Stdout, child.Stderr = &output, &output
	if err := child.Start(); err != nil {
		cancel()
		t.Fatal("RC standalone entrypoint failed to start")
	}
	ended := make(chan error, 1)
	go func() { ended <- child.Wait() }()
	defer func() {
		cancel()
		select {
		case <-ended:
		case <-time.After(3 * time.Second):
			t.Error("standalone child did not exit after cancellation")
		}
		if strings.Contains(output.String(), password) || strings.Contains(output.String(), limitedDSN) ||
			strings.Contains(output.String(), runnerToken) || strings.Contains(output.String(), auditorToken) {
			t.Error("standalone process logged credentials or bearer token")
		}
	}()

	baseURL := "http://" + address
	client := &http.Client{Timeout: 36 * time.Second}
	ready := false
	for until := time.Now().Add(10 * time.Second); time.Now().Before(until); {
		select {
		case <-ended:
			t.Fatal("standalone RC exited before becoming healthy (logs withheld)")
		default:
		}
		resp, err := client.Get(baseURL + "/healthz")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusNoContent {
				ready = true
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !ready {
		t.Fatal("standalone RC health check did not succeed")
	}
	date := c.input.start.Format("2006-01-02")
	makePost := func(preview bool, token string) (int, []byte) {
		t.Helper()
		body, _ := json.Marshal(scheduleRequest{Date: date, Preview: preview})
		req, err := http.NewRequest(http.MethodPost, baseURL+"/v1/schedules/generate", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal("standalone RC preview request failed")
		}
		defer resp.Body.Close()
		payload, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		if err != nil {
			t.Fatal("standalone RC preview response read failed")
		}
		return resp.StatusCode, payload
	}
	if code, _ := makePost(true, ""); code != http.StatusUnauthorized {
		t.Fatalf("standalone RC accepted unauthenticated request: HTTP %d", code)
	}
	if code, _ := makePost(true, auditorToken); code != http.StatusForbidden {
		t.Fatalf("standalone RC granted preview to auditor: HTTP %d", code)
	}
	auditRequest, _ := http.NewRequest(http.MethodGet, baseURL+"/v1/shadow/status", nil)
	auditRequest.Header.Set("Authorization", "Bearer "+auditorToken)
	auditResponse, err := client.Do(auditRequest)
	if err != nil {
		t.Fatal("standalone auditor monitoring failed")
	}
	auditResponse.Body.Close()
	if auditResponse.StatusCode != http.StatusOK {
		t.Fatalf("standalone auditor monitoring: HTTP %d", auditResponse.StatusCode)
	}
	if code, _ := makePost(false, runnerToken); code != http.StatusForbidden {
		t.Fatalf("standalone RC allowed schedule write: HTTP %d", code)
	}
	request, _ := http.NewRequest(http.MethodPut, baseURL+"/v1/day-plans", bytes.NewReader([]byte(`{}`)))
	resp, err := client.Do(request)
	if err != nil {
		t.Fatal("standalone write-route check failed")
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("standalone RC exposes write route: HTTP %d", resp.StatusCode)
	}
	code, payload := makePost(true, runnerToken)
	if code != http.StatusOK {
		t.Fatalf("standalone RC preview failed: HTTP %d (body withheld)", code)
	}
	var result scheduleResponse
	if err := json.Unmarshal(payload, &result); err != nil {
		t.Fatal("standalone RC response is not valid JSON")
	}
	if result.ScheduledCount < len(c.protected) || result.ScheduledCount > c.fullDemand ||
		result.UnscheduledCount != c.fullDemand-result.ScheduledCount {
		t.Fatalf("standalone RC invalid placement counts: scheduled=%d unscheduled=%d demand=%d", result.ScheduledCount, result.UnscheduledCount, c.fullDemand)
	}
	placed := result.ScheduledCount
	result.ScheduledCount -= len(c.protected)
	if err := auditLinkedProtected(c, result); err != nil {
		t.Fatalf("standalone RC independent clinical audit failed: %v", err)
	}
	if candidateDBFingerprint(t, admin) != fingerprint {
		t.Fatal("standalone RC changed the synthetic database")
	}
	t.Logf("RC_STANDALONE_PASS HTTP=%d placed=%d/%d clinical_audit=PASS fingerprint=unchanged denied_write=true", code, placed, c.fullDemand)
}
