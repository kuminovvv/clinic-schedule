package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPreviewOnlyServerConfigurationAndRoutes(t *testing.T) {
	previewOptimizer, err := configuredCoursePreviewOptimizer("adaptive-cp-sat")
	if err != nil {
		t.Fatal(err)
	}
	if enabled, err := configuredPreviewOnlyServer("", nil); err != nil || enabled {
		t.Fatalf("ordinary startup changed: enabled=%v err=%v", enabled, err)
	}
	if _, err := configuredPreviewOnlyServer("", previewOptimizer); err == nil {
		t.Fatal("preview optimizer must not be enabled on the ordinary writable server")
	}
	if _, err := configuredPreviewOnlyServer("1", nil); err == nil {
		t.Fatal("preview-only server must require an experimental optimizer")
	}
	if _, err := configuredPreviewOnlyServer("yes", previewOptimizer); err == nil {
		t.Fatal("unrecognized preview-only configuration accepted")
	}
	if enabled, err := configuredPreviewOnlyServer("1", previewOptimizer); err != nil || !enabled {
		t.Fatalf("valid preview-only mode rejected: enabled=%v err=%v", enabled, err)
	}
	previewServer := &server{previewOptimizer: previewOptimizer, previewOnly: true}
	mux := previewServer.routes()
	for _, request := range []struct {
		method, path string
	}{
		{"PUT", "/v1/appointments/test"},
		{"DELETE", "/v1/appointments/test"},
		{"PUT", "/v1/procedures"},
		{"DELETE", "/v1/procedures/test"},
		{"PUT", "/v1/day-plans"},
		{"PUT", "/v1/calendar-settings"},
		{"DELETE", "/v1/schedules"},
		{"POST", "/v1/patient-absences"},
		{"GET", "/v1/appointments"},
		{"GET", "/v1/day-plans"},
	} {
		req := httptest.NewRequest(request.method, request.path, nil)
		_, pattern := mux.Handler(req)
		if pattern != "" {
			t.Errorf("unexpected route %s %s: %s", request.method, request.path, pattern)
		}
	}
	// Reject generation without preview before any database access.
	req := httptest.NewRequest(http.MethodPost, "/v1/schedules/generate",
		bytes.NewBufferString(`{"date":"2099-02-02","preview":false}`))
	resp := httptest.NewRecorder()
	mux.ServeHTTP(resp, req)
	if resp.Code != http.StatusForbidden {
		t.Fatalf("preview-only endpoint accepted a write request: %d %s", resp.Code, resp.Body.String())
	}
	if _, pattern := mux.Handler(httptest.NewRequest(http.MethodPost, "/v1/schedules/generate", nil)); pattern == "" {
		t.Fatal("preview route is missing")
	}
	ordinary := (&server{}).routes()
	for _, request := range []struct{ method, path string }{
		{"GET", "/v1/day-plans"},
		{"PUT", "/v1/calendar-settings"},
		{"DELETE", "/v1/schedules"},
		{"POST", "/v1/patient-absences"},
	} {
		_, pattern := ordinary.Handler(httptest.NewRequest(request.method, request.path, nil))
		if pattern == "" {
			t.Errorf("ordinary route was removed: %s %s", request.method, request.path)
		}
	}
}
