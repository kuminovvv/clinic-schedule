package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// scheduleAPIRequest models the production preview/apply contract for legacy
// integration tests that used to post a destructive generation in one step.
// Explicit previews and explicit snapshot-token applies remain untouched.
func scheduleAPIRequest(t *testing.T, method, path string, payload any, handler func(http.ResponseWriter, *http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	input, ok := payload.(scheduleRequest)
	if method != http.MethodPost || (path != "/v1/schedules/generate" && path != "/v1/schedules/supplement") || !ok || input.Preview || input.SnapshotToken != "" {
		return scheduleAPIRawRequest(t, method, path, payload, handler)
	}

	input.Preview = true
	preview := scheduleAPIRawRequest(t, method, path, input, handler)
	if preview.Code != http.StatusOK {
		return preview
	}
	var result scheduleResponse
	if err := json.Unmarshal(preview.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode schedule preview: %v", err)
	}
	if result.SnapshotToken == "" {
		t.Fatal("schedule preview did not return snapshotToken")
	}
	input.Preview = false
	input.SnapshotToken = result.SnapshotToken
	return scheduleAPIRawRequest(t, method, path, input, handler)
}

func scheduleAPIRawRequest(t *testing.T, method, path string, payload any, handler func(http.ResponseWriter, *http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	handler(response, httptest.NewRequest(method, path, bytes.NewReader(body)))
	return response
}
