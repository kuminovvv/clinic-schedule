package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const shadowTestRunnerToken = "local_fixture_runner_token_only_00000000000001"
const shadowTestAuditorToken = "local_fixture_auditor_token_only_00000000000002"

func writeShadowTestAuth(t *testing.T) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "shadow-auth.json")
	content := shadowAuthFixtureJSON(shadowTestRunnerToken, shadowTestAuditorToken)
	if err := os.WriteFile(file, content, 0600); err != nil {
		t.Fatal(err)
	}
	return file
}

func shadowAuthFixtureJSON(runner, auditor string) []byte {
	runHash := sha256.Sum256([]byte(runner))
	auditHash := sha256.Sum256([]byte(auditor))
	data, _ := json.Marshal(map[string]any{
		"users": []shadowIdentity{
			{ID: "test_runner", Role: "preview_runner", SHA256: hex.EncodeToString(runHash[:])},
			{ID: "test_auditor", Role: "auditor", SHA256: hex.EncodeToString(auditHash[:])},
		},
	})
	return data
}

func TestShadowAuthFailClosed(t *testing.T) {
	if _, err := loadShadowAccessGuard(""); err == nil {
		t.Fatal("empty auth path accepted")
	}
	if _, err := loadShadowAccessGuard(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("missing auth accepted")
	}
	path := writeShadowTestAuth(t)
	if _, err := loadShadowAccessGuard(path); err != nil {
		t.Fatal(err)
	}
	cases := []string{
		`{"users":[]}`,
		`{"users":[{"id":"evil x","role":"preview_runner","token_sha256":"0123"}]}`,
		`{"users":[{"id":"test","role":"admin","token_sha256":"0123"}]}`,
		`{"users":[{"id":"test","role":"preview_runner","token_sha256":"0123"}]}`,
		`{"users":[{"id":"test","role":"preview_runner","token_sha256":"0123"}]}{}`,
	}
	for _, sample := range cases {
		if err := os.WriteFile(path, []byte(sample), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadShadowAccessGuard(path); err == nil {
			t.Fatalf("malformed auth accepted: %q", sample)
		}
	}
}

func TestShadowRBACAdmissionAndRedactedAudit(t *testing.T) {
	guard, err := loadShadowAccessGuard(writeShadowTestAuth(t))
	if err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	base := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if calls.Add(1) == 1 {
			close(entered)
			<-release
		}
		w.WriteHeader(http.StatusOK)
	})
	var audit bytes.Buffer
	oldWriter := log.Writer()
	log.SetOutput(&audit)
	defer log.SetOutput(oldWriter)
	server := guard.wrap(base)
	call := func(method, path, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, bytes.NewReader([]byte(`{"date":"2099-02-02","preview":true}`)))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		server.ServeHTTP(w, r)
		return w
	}
	if code := call("GET", "/healthz", "").Code; code != 204 {
		t.Fatalf("health: %d", code)
	}
	if code := call("POST", "/v1/schedules/generate", "").Code; code != 401 {
		t.Fatalf("unauthenticated preview: %d", code)
	}
	if code := call("POST", "/v1/schedules/generate", shadowTestAuditorToken).Code; code != 403 {
		t.Fatalf("auditor was granted preview: %d", code)
	}
	status := call("GET", "/v1/shadow/status", shadowTestAuditorToken)
	if status.Code != 200 || !strings.Contains(status.Body.String(), "overloaded") {
		t.Fatalf("auditor status: %d", status.Code)
	}
	if code := call("POST", "/v1/shadow/status", shadowTestRunnerToken).Code; code != 405 {
		t.Fatalf("status write: %d", code)
	}
	done := make(chan int, 1)
	go func() { done <- call("POST", "/v1/schedules/generate", shadowTestRunnerToken).Code }()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("preview did not start")
	}
	busy := call("POST", "/v1/schedules/generate", shadowTestRunnerToken)
	if busy.Code != http.StatusServiceUnavailable || busy.Header().Get("Retry-After") != "1" {
		t.Fatalf("overload was admitted: %d", busy.Code)
	}
	close(release)
	select {
	case code := <-done:
		if code != 200 {
			t.Fatalf("valid runner: %d", code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("preview not released")
	}
	if calls.Load() != 1 || guard.completed.Load() != 1 || guard.busy.Load() != 1 {
		t.Fatal("admission counters or active request incorrect")
	}
	if code := call("POST", "/v1/schedules/generate", shadowTestRunnerToken).Code; code != 200 {
		t.Fatalf("admission stuck after release: %d", code)
	}
	logs, err := io.ReadAll(&audit)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{shadowTestRunnerToken, shadowTestAuditorToken, "2099-02-02", "Bearer "} {
		if bytes.Contains(logs, []byte(secret)) {
			t.Fatal("secret or patient date leaked to audit")
		}
	}
	if !bytes.Contains(logs, []byte("actor=test_runner")) || !bytes.Contains(logs, []byte("status=503")) {
		t.Fatal("missing structured, redacted audit events")
	}
}
