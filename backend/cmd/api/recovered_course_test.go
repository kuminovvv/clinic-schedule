package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Recovered Excel schedule, rows 6–512 in original order. Tokens encode
// ten-minute offset from 09:00, patient number, and procedure code.
const recoveredSchedule = `11-30 003G 005J 065B 176I 203L 302E 375L
12-01 001G 005J 016I 043L 056F 061K 073D 091F 094J 121B 125A 126G 205L 306K 341D
12-02 001A 016K 032E 045D 046F 061K 091F 105B 121H 124A 135L 153G 176I 325A 383L
12-03 006I 014A 025C 041K 056G 062L 071A 074F 075D 093L 106F 123C 131G 134J 135A 136E 171F 215L 306K 324E 346A 351H 363K
12-04 001A 005L 012E 035C 061F 091D 102B 106A 123K 142L 153D 166I 175A 206F 303L 314A 336K 341H 381K 393C
12-07 003I 016K 031A 032J 043L 046I 065C 072L 073G 091K 096A 102B 121F 134E 152I 155A 156F 163K 181H 213C 215B 302A 304F 305D 336E 362C 364A 385L
12-08 001A 002E 005I 013L 053D 055L 061K 064A 091F 092I 121H 125A 132J 136I 143K 151G 172C 176F 183A 201I 206K 212L 303C 304F 306A 334H 353I 362A 385C
12-09 005A 006G 024J 031I 033K 046E 062L 063A 071K 074I 075C 101D 105L 114F 122A 133L 145I 154E 156K 161H 163D 182I 186A 191B 195J 301A 306H 322C 323I 334H 336F 345D 352J 364A 366I 383C
12-10 001A 006I 012E 015L 045D 046K 061H 063A 076G 084I 101F 123K 124A 131D 136F 142L 172C 184F 185A 191G 202I 206H 213C 302A 303I 315C 321K 345I 353L 354H 366A 381I
12-11 001A 004H 005L 026I 032C 034F 035J 043L 061I 062A 066H 073G 075B 084E 096F 121H 122I 126A 133K 151F 155C 162L 183C 184A 186K 205I 301K 303A 314I 316E 365A 373I 374J
12-14 001A 002E 003I 005C 061B 066A 073L 085D 091I 112L 123A 131F 142C 146I 182A 183C 184I 186K 205L 213K 216F 303D 304H 305A 312I 321K 334F 356H 364A 372J 375I 381H
12-15 001I 005A 043I 046K 061A 076F 083L 092I 094E 106H 123A 131G 132L 135C 136I 162C 171H 186A 192B 195I 201F 204H 302A 305L 316E 323C 324I 341K 355J 364A 373K
12-16 002E 003A 024I 026K 035C 063I 064F 065A 076G 091K 092B 104H 116F 121I 122A 123G 146H 161D 174J 175I 186A 202C 213K 301B 302L 303C 304A 332J 336I 345L 361A 372I 373L
12-17 004A 013L 022I 026K 043D 055L 056H 061I 062A 085J 094F 096E 103I 121A 124H 143K 145I 162L 184I 185B 186A 191G 192C 303A 305D 316G 331K 334E 361D 365A 366I
12-18 001A 005D 022I 054H 062A 063K 065B 086I 101F 123L 126A 131D 144I 152L 183A 184F 186K 192C 195I 216F 303G 304A 311I 312E 315L 316H 353I 365A 371K 384J
12-21 003K 005A 031I 034E 056H 062A 063D 071K 086F 101B 124I 126A 131F 162L 164H 165I 183A 186K 192J 194F 301A 303I 305D 314J 326E 364A 372I
12-22 001A 002E 005I 045J 061I 092A 123I 131F 152B 163A 174I 176H 191G 192L 214F 303K 304A 322I 366A 382J
12-23 024E 026A 033G 091I 092A 096F 103K 124F 126G 131B 133I 161F 162B 175I 192L 301D 306E 313A 344I 382I 385J
12-24 002E 006G 013I 045D 061I 092A 131D 153A 164I 204F 303D 304J 342J 345I 382I
12-25 001I 002A 004E 062I 071F 101D 155I 161G 203G 214F 303A 334I 336E 383I
12-28 001I 013D 045J 095I 152J 194J 324I 363A
12-29 004E 073D 094I 096E 134J 185J 372J`

// Historical catalog is unavailable: durations are reserved totals, frequency
// limits are the strictest compatible with observed rows, rooms are test rooms.
// Severity, prerequisites, absence and external occupancy remain unknown.
func TestRecoveredCourseWorkbook(t *testing.T) {
	names := []string{"АФК", "Ароматерапия", "БАК", "Бассейн", "Ванна", "Галакамера", "Дефектолог", "Магнитотерапия", "Массаж", "Монтессори", "Парафин", "Электрофорез"}
	durations := []int{60, 30, 30, 60, 90, 30, 40, 30, 40, 40, 30, 30}
	weekly := []int{5, 2, 5, 3, 3, 5, 2, 5, 5, 3, 5, 5}
	procedures := map[string]procedure{}
	rules := map[string]courseProcedureRule{}
	for i, name := range names {
		id := string(rune('A' + i))
		interval := 1
		if id == "E" {
			interval = 2
		}
		procedures[id] = procedure{ID: id, Name: name, Room: "Тест: " + name, DurationMinutes: durations[i], MinIntervalDays: interval, DefaultWeeklyCount: weekly[i]}
		rules[id] = courseProcedureRule{name: name, minDays: interval, weeklyLimit: weekly[i]}
	}
	config := settings{TimeStepMinutes: 10, WorkWeek: defaultWorkWeek()}
	start := time.Date(2026, 11, 30, 0, 0, 0, 0, time.Local)
	end := start.AddDate(0, 0, 30)
	var plans []patientPlan
	for i := 1; i <= 6; i++ {
		plans = append(plans, patientPlan{PatientNumber: i, Severity: "medium", StayDays: 30, ProcedureCounts: map[string]int{}})
	}
	type record struct {
		patient  int
		session  courseSession
		optional bool
		room     string
	}
	var records []record
	byPatient := map[int][]courseSession{}
	required, extra, row := 0, 0, 6
	for _, line := range strings.Split(recoveredSchedule, "\n") {
		parts := strings.Fields(line)
		day, err := time.ParseInLocation("2006-01-02", "2026-"+parts[0], time.Local)
		if err != nil {
			t.Fatal(err)
		}
		for _, token := range parts[1:] {
			if len(token) != 4 {
				t.Fatalf("invalid token %s", token)
			}
			offset, err := strconv.Atoi(token[:2])
			if err != nil {
				t.Fatal(err)
			}
			patient := int(token[2] - '0')
			id := token[3:]
			p, ok := procedures[id]
			if !ok || patient < 1 || patient > 6 {
				t.Fatalf("invalid token %s", token)
			}
			begin := day.Add(time.Duration(540+offset*10) * time.Minute)
			finish := begin.Add(time.Duration(p.DurationMinutes) * time.Minute)
			s := courseSession{id: fmt.Sprintf("Excel row %d", row), procedureID: id, start: begin, end: finish}
			if begin.Before(start) || !begin.Before(end) || !config.allowsAppointment(begin, finish) {
				t.Fatalf("invalid work window: %+v", s)
			}
			optional := id == "B" || id == "F"
			for _, other := range records {
				if (other.patient == patient || sameRoom(other.room, p.Room)) && begin.Before(other.session.end) && finish.After(other.session.start) {
					t.Fatalf("overlap: %s / %s", s.id, other.session.id)
				}
			}
			records = append(records, record{patient, s, optional, p.Room})
			byPatient[patient] = append(byPatient[patient], s)
			if optional {
				extra++
			} else {
				required++
				plan := &plans[patient-1]
				plan.ProcedureCounts[id]++
			}
			row++
		}
	}
	if required != 444 || extra != 63 {
		t.Fatalf("counts %d/%d", required, extra)
	}
	for patient, sessions := range byPatient {
		if err := validateCourseSessions(patient, rules, sessions); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range records {
		if !r.optional {
			continue
		}
		before, after := false, false
		for _, other := range records {
			if other.optional || other.patient != r.patient || !sameCalendarDate(r.session.start, other.session.start) {
				continue
			}
			before = before || !other.session.end.After(r.session.start)
			after = after || !other.session.start.Before(r.session.end)
		}
		if !before || !after {
			t.Fatalf("extra outside gap: %s", r.session.id)
		}
	}
	for i := range plans {
		for j := range names {
			id := string(rune('A' + j))
			if plans[i].ProcedureCounts[id] > 0 {
				plans[i].ProcedureIDs = append(plans[i].ProcedureIDs, id)
			}
		}
	}
	t.Logf("Workbook: %d mandatory + %d optional sessions pass reconstructed constraints", required, extra)
	// Diagnostic only; this is not a reproduction of the historical course.
	result, err := createCourseScheduleFast(start, plans, procedures, config, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("Fast scheduler on reconstructed mandatory input: scheduled=%d missing=%d patients=%v", result.ScheduledCount, result.UnscheduledCount, result.UnscheduledPatients)
	result, err = finishMandatoryCourseSearch(context.Background(), start, plans, procedures, config, nil, nil, result)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("Global: %d/444", result.ScheduledCount)
	if result.ScheduledCount != 444 || result.UnscheduledCount != 0 || result.SearchStatus != "complete" {
		t.Fatalf("expected 444 mandatory sessions, got %d", result.ScheduledCount)
	}
	if err := validateGeneratedCourse(start, plans, procedures, config, nil, nil, result); err != nil {
		t.Fatal(err)
	}
}
