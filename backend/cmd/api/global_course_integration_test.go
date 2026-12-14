package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"
	"time"
)

func TestDecember653GlobalGenerationIntegration(t *testing.T) {
	plans, procedures := decemberCourseFixture()
	testGlobalGenerationIntegration(t, plans, procedures, 653, false)
}

func TestLinked618GlobalGenerationIntegration(t *testing.T) {
	plans, procedures := linkedCourseFixture()
	testGlobalGenerationIntegration(t, plans, procedures, 618, true)
}

func testGlobalGenerationIntegration(t *testing.T, plans []patientPlan, procedures map[string]procedure, expected int, allExtras bool) {
	t.Helper()
	previousZone := time.Local
	time.Local = time.FixedZone("Clinic UTC+6", 6*60*60)
	t.Cleanup(func() { time.Local = previousZone })
	db := isolatedScheduleDatabase(t)
	api := &server{db: db}
	ctx := context.Background()
	call := func(method, path string, payload any, handler func(http.ResponseWriter, *http.Request)) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		if path == "/v1/procedures" {
			req = catalogMutationRequest(t, api, method, path, bytes.NewReader(body))
		}
		if path == "/v1/schedules/generate" || path == "/v1/schedules/supplement" {
			response := scheduleAPIRequest(t, method, path, payload, handler)
			if response.Code != http.StatusOK {
				t.Fatalf("%s %s: %d %s", method, path, response.Code, response.Body.String())
			}
			return response
		}
		response := httptest.NewRecorder()
		handler(response, req)
		if response.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", method, path, response.Code, response.Body.String())
		}
		return response
	}
	catalog := make([]procedure, 0, len(procedures))
	for _, p := range procedures {
		p.IsOptional = p.ID == "aroma" || p.ID == "halo"
		catalog = append(catalog, p)
	}
	sort.Slice(catalog, func(i, j int) bool { return catalog[i].Position < catalog[j].Position })
	call(http.MethodPut, "/v1/procedures", catalog, api.saveProcedures)
	call(http.MethodPut, "/v1/calendar-settings", settings{TimeStepMinutes: 10, DisplayStartHour: 8, DisplayEndHour: 18, WorkWeek: defaultWorkWeek()}, api.saveSettings)
	date := plans[0].CourseKey
	call(http.MethodPut, "/v1/day-plans", dayPlan{Date: date, Plans: plans}, api.saveDayPlan)
	generate := func(preview bool) scheduleResponse {
		t.Helper()
		response := call(http.MethodPost, "/v1/schedules/generate", scheduleRequest{Date: date, Preview: preview}, api.generate)
		var result scheduleResponse
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.SearchStatus != "complete" || result.ScheduledCount != expected || result.UnscheduledCount != 0 {
			t.Fatalf("expected all %d, got %s %d placed, %d missing", expected, result.SearchStatus, result.ScheduledCount, result.UnscheduledCount)
		}
		return result
	}
	checkRows := func(want int) {
		t.Helper()
		var count int
		if err := db.QueryRow(ctx, "SELECT count(*) FROM appointments WHERE source_plan_date=$1 AND NOT is_optional AND status='scheduled'", date).Scan(&count); err != nil || count != want {
			t.Fatalf("mandatory persisted rows %d, expected %d: %v", count, want, err)
		}
	}
	baseline := generate(true)
	checkRows(0)
	generate(false)
	checkRows(expected)
	loaded, err := loadDayPlan(ctx, db, date)
	if err != nil {
		t.Fatal(err)
	}
	extraRequested := 0
	for i := range loaded.Plans {
		if i > 0 && !allExtras {
			break
		}
		loaded.Plans[i].ProcedureIDs = append(loaded.Plans[i].ProcedureIDs, "aroma", "halo")
		loaded.Plans[i].ProcedureCounts["aroma"] = 6
		loaded.Plans[i].ProcedureCounts["halo"] = 15
		extraRequested += 21
	}
	call(http.MethodPut, "/v1/day-plans", loaded, api.saveDayPlan)
	withOptional := generate(true)
	if withOptional.OptionalRequestedCount != extraRequested {
		t.Fatalf("wrong optional count: %d", withOptional.OptionalRequestedCount)
	}
	mandatoryKeys := func(items []appointment) []string {
		keys := []string{}
		for _, a := range items {
			if !a.Optional {
				keys = append(keys, a.Title+"|"+a.ProcedureID+"|"+a.StartAt+"|"+a.EndAt+"|"+a.Room)
			}
		}
		sort.Strings(keys)
		return keys
	}
	before, after := mandatoryKeys(baseline.Appointments), mandatoryKeys(withOptional.Appointments)
	if len(before) != len(after) {
		t.Fatal("mandatory count changed")
	}
	for i := range before {
		if before[i] != after[i] {
			t.Fatalf("mandatory schedule changed after adding optional procedures: %s / %s", before[i], after[i])
		}
	}
	checkRows(expected)
	generate(false)
	checkRows(expected)
	generate(false)
	checkRows(expected)
	t.Logf("%d/%d through preview, save and repeat; optional %d/%d, unchanged mandatory appointments", expected, expected, withOptional.OptionalScheduledCount, withOptional.OptionalRequestedCount)
}
