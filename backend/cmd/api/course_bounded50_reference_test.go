package main

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"
)

// Test-only, frozen generator. No scheduler is used to construct either
// witness or bound. Each pair shares a new deterministic synthetic workload.
type bounded50Proof struct {
	Kind        string `json:"kind"`
	Patient     int    `json:"patient,omitempty"`
	Procedure   string `json:"procedure,omitempty"`
	Room        string `json:"room,omitempty"`
	GroupDemand int    `json:"groupDemand"`
	GroupUpper  int    `json:"groupUpper"`
	RoomMinutes int    `json:"roomMinutes,omitempty"`
	Explanation string `json:"explanation"`
}

type bounded50Meta struct {
	Case               string         `json:"case"`
	Pair               int            `json:"pair"`
	Overloaded         bool           `json:"overloaded"`
	InputSHA256        string         `json:"inputSHA256"`
	Patients           int            `json:"patients"`
	Mandatory          int            `json:"mandatory"`
	Upper              int            `json:"upperBound"`
	WitnessCount       int            `json:"witnessCount"`
	UnavoidableMissing int            `json:"unavoidableMissing"`
	Protected          int            `json:"protected"`
	Proof              bounded50Proof `json:"proof"`
}

func bounded50Plan(c *planted15Case, n, stay int, severity string) patientPlan {
	return patientPlan{PatientNumber: n, Severity: severity, StayDays: stay,
		ArrivalDate:   c.input.start.Format("2006-01-02"),
		DepartureDate: c.input.start.AddDate(0, 0, stay-1).Format("2006-01-02"),
		CourseKey:     c.input.start.Format("2006-01-02"), ProcedureCounts: map[string]int{},
		ProcedurePrerequisites: map[string]string{}, ProcedurePrerequisiteAlternatives: map[string][]string{}}
}

func bounded50AppendPlan(c *planted15Case, p patientPlan) {
	c.input.plans = append(c.input.plans, p)
	c.fullPlans = append(c.fullPlans, p)
}

func bounded50Appointment(c *planted15Case, p *patientPlan, pid string, at time.Time) {
	pr := c.input.procedures[pid]
	n := p.PatientNumber
	if p.ProcedureCounts[pid] == 0 {
		p.ProcedureIDs = append(p.ProcedureIDs, pid)
	}
	p.ProcedureCounts[pid]++
	c.witness.Appointments = append(c.witness.Appointments, appointment{
		ID:            fmt.Sprintf("bounded-%s-%d-%d", pid, n, len(c.witness.Appointments)),
		PatientNumber: &n, ProcedureID: pid, Room: pr.Room,
		StartAt: at.Format("2006-01-02T15:04"),
		EndAt:   at.Add(time.Duration(pr.DurationMinutes+pr.PreparationMinutes) * time.Minute).Format("2006-01-02T15:04"),
		Status:  "scheduled", GeneratedByPlanner: true, SourcePlanDate: p.CourseKey})
}

// Return actual calendar dates in isolation. Ignoring competition can
// only increase a series' capacity. Exhaustive date subsets (<=16 days)
// prove the exact calendar bound without invoking CP-SAT or its bound code.
func bounded50DateMaximum(in referenceInput, p patientPlan, pr procedure) []int {
	dates := []int{}
	for d := p.StartOffset; d < p.StartOffset+p.StayDays; d++ {
		date := in.start.AddDate(0, 0, d)
		if in.absences[p.PatientNumber][date.Format("2006-01-02")] {
			continue
		}
		for _, w := range courseWorkWindows(in.cfg.dayAt(date)) {
			if w.end-w.start >= pr.DurationMinutes+pr.PreparationMinutes {
				dates = append(dates, d)
				break
			}
		}
	}
	best := []int{}
	for mask := 0; mask < (1 << len(dates)); mask++ {
		chosen := []int{}
		valid := true
		for i, d := range dates {
			if mask&(1<<i) == 0 {
				continue
			}
			k := len(chosen)
			if (k > 0 && d-chosen[k-1] < pr.MinIntervalDays) ||
				(k >= pr.DefaultWeeklyCount && d-chosen[k-pr.DefaultWeeklyCount] < 7) {
				valid = false
				break
			}
			chosen = append(chosen, d)
		}
		if valid && len(chosen) > len(best) {
			best = chosen
		}
	}
	return best
}

func bounded50FirstStart(in referenceInput, d, duration int) time.Time {
	date := in.start.AddDate(0, 0, d)
	for _, w := range courseWorkWindows(in.cfg.dayAt(date)) {
		if w.end-w.start >= duration {
			return date.Add(time.Duration(w.start) * time.Minute)
		}
	}
	return time.Time{}
}

// Reserve all working time in the synthetic bottleneck room except one
// duration-sized opening on each selected date. These are external bookings.
func bounded50RoomWindows(c *planted15Case, room string, stay, duration int, open map[int]bool) {
	for d := 0; d < stay; d++ {
		date := c.input.start.AddDate(0, 0, d)
		for i, w := range courseWorkWindows(c.input.cfg.dayAt(date)) {
			a := w.start
			if i == 0 && open[d] {
				a += duration
			}
			if a < w.end {
				other := 98000 + d
				c.input.occupied = append(c.input.occupied, timeSlot{room: room, patient: &other, sourcePlanDate: "2026-01-01",
					start: date.Add(time.Duration(a) * time.Minute), end: date.Add(time.Duration(w.end) * time.Minute)})
			}
		}
	}
}

// Independently recompute the available room minutes, subtracting the UNION
// of all bookings (not double-counting overlaps). A minute-volume relaxation
// is sound even if actual permissible starts are a smaller grid.
func bounded50RoomMinutes(in referenceInput, room string, horizon int) int {
	total := 0
	for d := 0; d < horizon; d++ {
		date := in.start.AddDate(0, 0, d)
		for _, w := range courseWorkWindows(in.cfg.dayAt(date)) {
			for m := w.start; m < w.end; m++ {
				a := date.Add(time.Duration(m) * time.Minute)
				b := a.Add(time.Minute)
				free := true
				for _, s := range in.occupied {
					if (s.patient == nil || sameRoom(s.room, room)) && a.Before(s.end) && s.start.Before(b) {
						free = false
						break
					}
				}
				if free {
					total++
				}
			}
		}
	}
	return total
}

// Bounds depend only on actual input, not the planted witness's size.
// All other mandatory requests are bounded by their prescribed counts.
func bounded50CheckProof(in referenceInput, proof bounded50Proof) (bounded50Proof, error) {
	proof.GroupDemand, proof.GroupUpper, proof.RoomMinutes = 0, 0, 0
	if proof.Kind == "weekly" || proof.Kind == "spacing" || proof.Kind == "absence" {
		for _, p := range in.plans {
			if p.PatientNumber != proof.Patient {
				continue
			}
			pr, ok := in.procedures[proof.Procedure]
			if !ok || pr.IsOptional || p.StayDays > 16 || pr.DefaultWeeklyCount < 1 || pr.MinIntervalDays < 1 || p.ProcedureCounts[proof.Procedure] < 1 {
				return proof, fmt.Errorf("invalid series proof")
			}
			proof.GroupDemand = p.ProcedureCounts[proof.Procedure]
			proof.GroupUpper = min(proof.GroupDemand, len(bounded50DateMaximum(in, p, pr)))
			proof.Explanation = "Maximum over every subset of open, non-absent dates, respecting minimum spacing and rolling seven-day frequency; other competition ignored."
			return proof, nil
		}
		return proof, fmt.Errorf("proof patient missing")
	}
	if proof.Kind != "room" && proof.Kind != "preparation" {
		return proof, fmt.Errorf("unknown proof kind")
	}
	roomCount, shortest, horizon := 0, 1441, 0
	preps := map[string]bool{}
	for _, p := range in.plans {
		for _, pid := range p.ProcedureIDs {
			pr := in.procedures[pid]
			if pr.IsOptional || !sameRoom(pr.Room, proof.Room) {
				continue
			}
			if proof.Kind == "preparation" && (p.PatientNumber != proof.Patient || !pr.IsRelaxing) {
				return proof, fmt.Errorf("unexpected preparation room consumer")
			}
			roomCount += p.ProcedureCounts[pid]
			shortest = min(shortest, pr.DurationMinutes+pr.PreparationMinutes)
			horizon = max(horizon, p.StartOffset+p.StayDays)
			preps[pid] = true
		}
	}
	if roomCount < 1 || shortest < 1 || shortest > 1440 {
		return proof, fmt.Errorf("empty room proof")
	}
	proof.RoomMinutes = bounded50RoomMinutes(in, proof.Room, horizon)
	capacity := min(roomCount, proof.RoomMinutes/shortest)
	proof.GroupDemand, proof.GroupUpper = roomCount, capacity
	proof.Explanation = "Available room minutes minus the union of immutable bookings, divided by the shortest demanded session including preparation time."
	if proof.Kind == "preparation" {
		targets := 0
		for _, p := range in.plans {
			if p.PatientNumber != proof.Patient {
				continue
			}
			if p.Severity != "high" {
				return proof, fmt.Errorf("preparation not enforced")
			}
			// No protected preparation can supply an extra target.
			for _, s := range in.occupied {
				if s.patient != nil && *s.patient == p.PatientNumber && (s.sourcePlanDate == "" || s.sourcePlanDate == p.CourseKey) {
					return proof, fmt.Errorf("fixed preparation not covered")
				}
			}
			for _, pid := range p.ProcedureIDs {
				if preps[pid] || in.procedures[pid].IsOptional {
					continue
				}
				options := prerequisiteChoices(p)[pid]
				if len(options) == 0 {
					continue
				}
				for _, id := range options {
					if !preps[id] {
						return proof, fmt.Errorf("unbounded preparation alternative")
					}
				}
				targets += p.ProcedureCounts[pid]
			}
		}
		if targets < 1 {
			return proof, fmt.Errorf("missing targets")
		}
		proof.GroupDemand += targets
		proof.GroupUpper += min(targets, capacity)
		proof.Explanation += " Each linked target needs a distinct earlier preparation on the same day; thus targets are also bounded by preparation capacity."
	}
	return proof, nil
}

func makeBounded50Case(index int, overloaded bool) (planted15Case, bounded50Meta, error) {
	meta := bounded50Meta{Pair: index, Overloaded: overloaded}
	if index < 1 || index > 25 {
		return planted15Case{}, meta, fmt.Errorf("invalid pair")
	}
	spec := independent15Specs[(index-1)%len(independent15Specs)]
	// Do not protect a single session of a prerequisite chain. The base
	// generator's one-session protection is intended for unlinked courses.
	// Linked preparation cases remain fully generated here; other base
	// cases still exercise immutable appointments.
	if spec.prep {
		spec.protected = false
	}
	start := time.Date(2030, 2, 4, 0, 0, 0, 0, time.Local).AddDate(0, 0, 7*(index-1))
	c, err := makePlantedSpec(300+index, spec, start, rand.New(rand.NewSource(int64(1847009+index*104729))))
	if err != nil {
		return c, meta, err
	}
	// Fragment some core rooms without changing the constructive witness.
	c, err = addReferencePressure(c, 300+index, index, 1+index%min(3, spec.rooms))
	if err != nil {
		return c, meta, err
	}
	variant := (index - 1) % 5
	kind := []string{"weekly", "spacing", "absence", "room", "preparation"}[(index-1)/5]
	prefix := fmt.Sprintf("bound50-%02d", index)
	room := prefix + "-room"
	pid := prefix + "-p"
	duration := 20 + 10*variant
	proof := bounded50Proof{Kind: kind, Room: room}
	n := len(c.input.plans) + 1
	proc := procedure{ID: pid, Name: "Synthetic capacity procedure", Room: room, DurationMinutes: duration - 10, PreparationMinutes: 10, MinIntervalDays: 1, DefaultWeeklyCount: 7}
	c.input.procedures[pid] = proc
	if kind == "weekly" || kind == "spacing" || kind == "absence" {
		stay := 7
		if kind == "weekly" {
			proc.DefaultWeeklyCount = 1 + variant%3
		}
		if kind == "spacing" {
			stay = 12 + variant
			proc.MinIntervalDays = 3 + variant%3
		}
		if kind == "absence" {
			stay = 10 + variant
		}
		p := bounded50Plan(&c, n, stay, "medium")
		if kind == "absence" {
			c.input.absences[n] = map[string]bool{}
			for d := 0; d < stay; d++ {
				if (d+variant)%3 != 0 {
					c.input.absences[n][start.AddDate(0, 0, d).Format("2006-01-02")] = true
				}
			}
		}
		// Prefer a real shared room of the core when all required dates
		// have an unoccupied slot; otherwise use the dedicated synthetic room.
		dates := bounded50DateMaximum(c.input, p, proc)
		if len(dates) == 0 {
			return c, meta, fmt.Errorf("empty calendar bound")
		}
		rooms := map[string]bool{}
		for _, pr := range c.input.procedures {
			if pr.Room != room {
				rooms[roomKey(pr.Room)] = true
			}
		}
		names := []string{}
		for r := range rooms {
			if r != "" {
				names = append(names, r)
			}
		}
		sort.Strings(names)
		times := []time.Time{}
		for _, r := range names {
			try := []time.Time{}
			for _, d := range dates {
				date := start.AddDate(0, 0, d)
				var chosen time.Time
				for _, w := range courseWorkWindows(c.input.cfg.dayAt(date)) {
					for m := w.start; m+duration <= w.end; m += 10 {
						a := date.Add(time.Duration(m) * time.Minute)
						b := a.Add(time.Duration(duration) * time.Minute)
						free := true
						for _, s := range c.input.occupied {
							if (s.patient == nil || sameRoom(s.room, r)) && a.Before(s.end) && s.start.Before(b) {
								free = false
								break
							}
						}
						if !free {
							continue
						}
						for _, w := range c.witness.Appointments {
							if sameRoom(w.Room, r) && a.Format("2006-01-02T15:04") < w.EndAt && w.StartAt < b.Format("2006-01-02T15:04") {
								free = false
								break
							}
						}
						if free {
							chosen = a
							break
						}
					}
					if !chosen.IsZero() {
						break
					}
				}
				if chosen.IsZero() {
					break
				}
				try = append(try, chosen)
			}
			if len(try) == len(dates) {
				proc.Room = r
				times = try
				break
			}
		}
		if len(times) == 0 {
			for _, d := range dates {
				times = append(times, bounded50FirstStart(c.input, d, duration))
			}
		}
		c.input.procedures[pid] = proc
		for _, at := range times {
			bounded50Appointment(&c, &p, pid, at)
		}
		if overloaded {
			p.ProcedureCounts[pid] += 1 + variant
		}
		bounded50AppendPlan(&c, p)
		proof.Patient, proof.Procedure, proof.Room = n, pid, proc.Room
	} else {
		stay := 10 + variant
		open := map[int]bool{}
		dates := []int{}
		for d := 0; d < stay && len(dates) < 3+variant; d++ {
			if !bounded50FirstStart(c.input, d, 2*duration).IsZero() {
				open[d] = true
				dates = append(dates, d)
			}
		}
		if len(dates) < 3 {
			return c, meta, fmt.Errorf("insufficient bottleneck openings")
		}
		bounded50RoomWindows(&c, room, stay, duration, open)
		if kind == "room" {
			ps := []patientPlan{bounded50Plan(&c, n, stay, "medium"), bounded50Plan(&c, n+1, stay, "low"), bounded50Plan(&c, n+2, stay, "medium")}
			for i, d := range dates {
				bounded50Appointment(&c, &ps[i%len(ps)], pid, bounded50FirstStart(c.input, d, duration))
			}
			if overloaded {
				for i := 0; i <= variant; i++ {
					ps[i%len(ps)].ProcedureCounts[pid]++
				}
			}
			for _, p := range ps {
				bounded50AppendPlan(&c, p)
			}
		} else {
			p := bounded50Plan(&c, n, stay, "high")
			proc.IsRelaxing = true
			c.input.procedures[pid] = proc
			alt := proc
			alt.ID = prefix + "-alt"
			c.input.procedures[alt.ID] = alt
			target := procedure{ID: prefix + "-target", Name: "Synthetic linked target", Room: prefix + "-target-room", DurationMinutes: duration, MinIntervalDays: 1, DefaultWeeklyCount: 7}
			c.input.procedures[target.ID] = target
			p.ProcedurePrerequisiteAlternatives[target.ID] = []string{pid, alt.ID}
			for i, d := range dates {
				at := bounded50FirstStart(c.input, d, 2*duration)
				prep := pid
				if i%2 == 1 {
					prep = alt.ID
				}
				bounded50Appointment(&c, &p, prep, at)
				bounded50Appointment(&c, &p, target.ID, at.Add(time.Duration(duration)*time.Minute))
			}
			if overloaded {
				p.ProcedureCounts[pid] += 1 + variant
				p.ProcedureCounts[target.ID] += 1 + variant
			}
			bounded50AppendPlan(&c, p)
			proof.Patient = n
		}
	}
	for _, p := range c.input.plans {
		if err := validateCoursePrerequisites(p, c.input.procedures); err != nil {
			return c, meta, err
		}
	}
	c.fullDemand = mandatoryDemand(c.input.plans, c.input.procedures) + len(c.protected)
	c.witness.ScheduledCount = len(c.witness.Appointments)
	c.witness.UnscheduledCount = c.fullDemand - len(c.protected) - c.witness.ScheduledCount
	c.patients = len(c.input.plans)
	proof, err = bounded50CheckProof(c.input, proof)
	if err != nil {
		return c, meta, err
	}
	meta.Case = fmt.Sprintf("bounded50-full-%02d", index)
	if overloaded {
		meta.Case = fmt.Sprintf("bounded50-error-%02d", index)
	}
	meta.Patients = c.patients
	meta.Mandatory = c.fullDemand
	meta.Protected = len(c.protected)
	meta.Upper = c.fullDemand - proof.GroupDemand + proof.GroupUpper
	meta.WitnessCount = c.witness.ScheduledCount + len(c.protected)
	meta.UnavoidableMissing = meta.Mandatory - meta.Upper
	meta.Proof = proof
	meta.InputSHA256, err = c.input.fingerprint()
	if err != nil {
		return c, meta, err
	}
	if meta.Upper != meta.WitnessCount || (meta.UnavoidableMissing > 0) != overloaded {
		return c, meta, fmt.Errorf("bound/witness mismatch: %+v", meta)
	}
	if err = referenceValidate(c.input, c.witness); err != nil {
		return c, meta, err
	}
	if len(c.protected) > 0 {
		if err = auditLinkedProtected(c, c.witness); err != nil {
			return c, meta, err
		}
	}
	return c, meta, nil
}

func bounded50Write(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	_, e := f.Write(append(raw, '\n'))
	z := f.Close()
	if e != nil {
		return e
	}
	return z
}

func TestBounded50Export(t *testing.T) {
	dir := os.Getenv("CLINIC_BOUNDED50_EXPORT_DIR")
	if dir == "" {
		t.Skip("explicit export required")
	}
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{"inputs", "certificates", "metadata"} {
		if err := os.Mkdir(filepath.Join(dir, sub), 0755); err != nil {
			t.Fatal(err)
		}
	}
	rows := []bounded50Meta{}
	for i := 1; i <= 25; i++ {
		for _, bad := range []bool{false, true} {
			c, m, err := makeBounded50Case(i, bad)
			if err != nil {
				t.Fatalf("pair %d error=%v: %v", i, bad, err)
			}
			payload := courseOptimizerPayload(c.input.start, c.input.plans, c.input.procedures, c.input.cfg, c.input.occupied, c.input.absences, nil)
			if err = bounded50Write(filepath.Join(dir, "inputs", m.Case+".json"), payload); err != nil {
				t.Fatal(err)
			}
			if err = bounded50Write(filepath.Join(dir, "metadata", m.Case+".json"), map[string]any{"case": m, "fullPlans": c.fullPlans, "protected": c.protected}); err != nil {
				t.Fatal(err)
			}
			if err = cp30WriteCertificate(filepath.Join(dir, "certificates"), c.input, m.Case, c.witness); err != nil {
				t.Fatal(err)
			}
			rows = append(rows, m)
			t.Logf("%s demand=%d upper=%d witness=%d missing=%d", m.Case, m.Mandatory, m.Upper, m.WitnessCount, m.UnavoidableMissing)
		}
	}
	if err := bounded50Write(filepath.Join(dir, "manifest.json"), rows); err != nil {
		t.Fatal(err)
	}
}

// Re-open files in a separate process, recompute proof from exported input,
// regenerate the deterministic case and independently audit saved witness.
func TestBounded50Verify(t *testing.T) {
	dir := os.Getenv("CLINIC_BOUNDED50_VERIFY_DIR")
	if dir == "" {
		t.Skip("explicit verification required")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []bounded50Meta
	if err = json.Unmarshal(raw, &rows); err != nil || len(rows) != 50 {
		t.Fatalf("bad manifest: %v", err)
	}
	seen := map[string]bool{}
	pairs := map[int][]bounded50Meta{}
	for _, m := range rows {
		c, want, err := makeBounded50Case(m.Pair, m.Overloaded)
		if err != nil {
			t.Fatal(err)
		}
		if m != want || seen[m.InputSHA256] {
			t.Fatalf("metadata mismatch/duplicate: %s", m.Case)
		}
		seen[m.InputSHA256] = true
		raw, err = os.ReadFile(filepath.Join(dir, "inputs", m.Case+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var payload optimizerPayload
		if err = json.Unmarshal(raw, &payload); err != nil {
			t.Fatal(err)
		}
		expected := courseOptimizerPayload(c.input.start, c.input.plans, c.input.procedures, c.input.cfg, c.input.occupied, c.input.absences, nil)
		a, _ := json.Marshal(payload)
		b, _ := json.Marshal(expected)
		if string(a) != string(b) {
			t.Fatalf("export mismatch %s", m.Case)
		}
		in := referenceInput{start: c.input.start, plans: payload.Plans, procedures: payload.Procedures, cfg: payload.Settings, absences: payload.Absences}
		for i := range in.plans {
			in.plans[i].CourseKey = payload.CourseKey
		}
		for _, s := range payload.Occupied {
			x, e := time.ParseInLocation("2006-01-02T15:04", s.StartAt, time.Local)
			if e != nil {
				t.Fatal(e)
			}
			z, e := time.ParseInLocation("2006-01-02T15:04", s.EndAt, time.Local)
			if e != nil {
				t.Fatal(e)
			}
			in.occupied = append(in.occupied, timeSlot{start: x, end: z, patient: s.PatientNumber, room: s.Room, procedureID: s.ProcedureID, sourcePlanDate: s.SourcePlanDate})
		}
		proof, err := bounded50CheckProof(in, m.Proof)
		if err != nil || proof != m.Proof {
			t.Fatalf("export proof mismatch %s: %v", m.Case, err)
		}
		if mandatoryDemand(in.plans, in.procedures)+m.Protected-proof.GroupDemand+proof.GroupUpper != m.Upper {
			t.Fatal("export upper mismatch")
		}
		got, err := cp30ReadCertificate(filepath.Join(dir, "certificates", m.Case+".certificate.json"), c.input, m.Case, m.Mandatory-m.Protected)
		if err != nil || got.ScheduledCount+m.Protected != m.Upper {
			t.Fatalf("certificate %s: %v", m.Case, err)
		}
		if len(c.protected) > 0 {
			if err = auditLinkedProtected(c, got); err != nil {
				t.Fatal(err)
			}
		}
		pairs[m.Pair] = append(pairs[m.Pair], m)
		t.Logf("BOUND_VERIFIED %s %d/%d upper=%d", m.Case, m.WitnessCount, m.Mandatory, m.Upper)
	}
	if len(pairs) != 25 {
		t.Fatal("wrong number of pairs")
	}
	for i, ps := range pairs {
		if len(ps) != 2 || ps[0].Overloaded || !ps[1].Overloaded || ps[0].Upper != ps[1].Upper || ps[0].Mandatory >= ps[1].Mandatory {
			t.Fatalf("bad pair %d", i)
		}
	}
}
