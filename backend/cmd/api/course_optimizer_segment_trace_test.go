package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSegmentTraceSamplesAllowOnlyAggregateSearchCounters(t *testing.T) {
	lines := []string{
		`SEGMENT_TRACE {"event":"model","days":20,"options":16867,"elapsedSeconds":0.55}`,
		`SEGMENT_TRACE {"event":"master","round":1,"stage":"count","status":"UNKNOWN","budgetSeconds":1.5,"elapsedSeconds":2.05,"cuts":0}`,
		`SEGMENT_TRACE {"event":"fallback","stage":"optimize","elapsedSeconds":2.05}`,
		`SEGMENT_TRACE {"event":"master","round":1,"stage":"optimize","status":"FEASIBLE","budgetSeconds":6.1,"elapsedSeconds":8.4,"cuts":0}`,
		`SEGMENT_TRACE {"event":"selection","round":1,"selected":803,"upper":805}`,
		`SEGMENT_TRACE {"event":"validation","round":1,"verified":799,"failed":1,"cuts":1,"elapsedSeconds":8.8}`,
		`SEGMENT_TRACE {"event":"master","round":1,"stage":"optimize","status":"FEASIBLE","budgetSeconds":6.1,"elapsedSeconds":8.4,"cuts":0,"patientNumber":42}`,
		`SEGMENT_TRACE {"event":"model","days":2,"options":14,"patient":"private"}`,
		`SEGMENT_TRACE {"event":"master","round":1,"stage":"private-case-name","status":"OPTIMAL","budgetSeconds":1.0}`,
		`SEGMENT_TRACE {"event":"master","round":1,"stage":"optimize","status":"OPTIMAL","budgetSeconds":-1}`,
		`SEGMENT_TRACE {"event":"validation","round":1,"verified":799} {"private":"extra-json"}`,
		`SEGMENT_TRACE {"event":"master","round":1,"status":"OPTIMAL","budgetSeconds":1.0}`,
		`SEGMENT_MEMORY before-master 0 8 4 1024 2048`,
		`patientNumber: 42 Procedure: private`,
	}
	got := segmentTraceSamples([]byte(strings.Join(lines, "\n") + "\n"))
	if len(got) != 6 {
		t.Fatalf("accepted untrusted trace contents: got %d entries: %+v", len(got), got)
	}
	if got[0].Days != 20 || got[1].Status != "UNKNOWN" || got[2].Event != "fallback" ||
		got[3].BudgetSeconds != 6.1 || got[4].Selected != 803 || got[5].Verified != 799 {
		t.Fatalf("unexpected allowlisted diagnostic fields: %+v", got)
	}
	encoded, err := json.Marshal(got)
	if err != nil || strings.Contains(string(encoded), "patient") || strings.Contains(string(encoded), "private") {
		t.Fatalf("clinical diagnostic content leaked: %q, %v", encoded, err)
	}
}

func TestSegmentTraceSamplesAcceptConfiguredLongBudget(t *testing.T) {
	line := []byte("SEGMENT_TRACE {\"event\":\"master\",\"round\":2,\"stage\":\"optimize\",\"status\":\"FEASIBLE\",\"budgetSeconds\":110,\"elapsedSeconds\":95}\n")
	got := segmentTraceSamples(line)
	if len(got) != 1 || got[0].BudgetSeconds != 110 || got[0].ElapsedSeconds != 95 {
		t.Fatalf("long master round was not accepted: %+v", got)
	}
	tooLong := []byte("SEGMENT_TRACE {\"event\":\"master\",\"round\":2,\"stage\":\"optimize\",\"status\":\"FEASIBLE\",\"budgetSeconds\":121,\"elapsedSeconds\":95}\n")
	if got := segmentTraceSamples(tooLong); len(got) != 0 {
		t.Fatalf("trace exceeded the supported solver budget: %+v", got)
	}
}
