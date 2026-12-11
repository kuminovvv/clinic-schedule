package main

import (
	"fmt"
	"math/rand"
	"testing"
	"time"
)

// Frozen before any evaluation. New seeds and workloads, not selected from
// previous solver successes. Protect whole pairs from a constructive witness.
var linkedProtectedSpecs = [...]planted15Spec{
	{name: "Scalar protected pairs", patients: 8, days: 21, kinds: 8, rooms: 4, daily: 3, prep: true},
	{name: "Alternative protected pairs", patients: 10, days: 25, kinds: 9, rooms: 4, daily: 4, prep: true, alternatives: true, absent: true},
	{name: "Staggered protected admissions", patients: 12, days: 28, kinds: 10, rooms: 5, daily: 4, prep: true, stagger: true, mixed: true},
	{name: "Fragmented protected workdays", patients: 14, days: 30, kinds: 11, rooms: 4, daily: 4, prep: true, alternatives: true, short: true, external: true},
	{name: "Protected pairs with optional demand", patients: 16, days: 35, kinds: 12, rooms: 5, daily: 4, prep: true, alternatives: true, absent: true, optional: true, mixed: true},
	{name: "Dense protected long courses", patients: 18, days: 40, kinds: 13, rooms: 5, daily: 4, prep: true, alternatives: true, external: true, short: true, stagger: true, mixed: true},
	// Holdouts added before the first evaluation, leaving cases 1..6 unchanged.
	{name: "Short admission protected holdout", patients: 11, days: 19, kinds: 10, rooms: 4, daily: 3, prep: true, alternatives: true, absent: true, stagger: true},
	{name: "Busy mixed protected holdout", patients: 15, days: 29, kinds: 12, rooms: 5, daily: 4, prep: true, alternatives: true, external: true, short: true, mixed: true},
	{name: "Extended optional protected holdout", patients: 17, days: 37, kinds: 11, rooms: 5, daily: 4, prep: true, alternatives: true, absent: true, optional: true, stagger: true, mixed: true},
}

func makeLinkedProtectedCase(index int) (planted15Case, error) {
	if index < 1 || index > len(linkedProtectedSpecs) {
		return planted15Case{}, fmt.Errorf("invalid linked protected case %d", index)
	}
	spec := linkedProtectedSpecs[index-1]
	rng := rand.New(rand.NewSource(int64(913007 + index*104729)))
	start := time.Date(2029, 2, 5, 0, 0, 0, 0, time.Local).AddDate(0, 0, 7*index)
	c, err := makePlantedSpec(200+index, spec, start, rng)
	if err != nil {
		return c, err
	}
	chosen := map[string]bool{}
	for i := range c.input.plans {
		p := &c.input.plans[i]
		choices := prerequisiteChoices(*p)
		// Keep residual targets and preparations in every protected series.
		// Select at most two pairs per patient in witness order.
		pairs := 0
		for _, target := range c.witness.Appointments {
			if pairs >= 1+index%2 || *target.PatientNumber != p.PatientNumber || p.ProcedureCounts[target.ProcedureID] < 2 {
				continue
			}
			for _, prep := range c.witness.Appointments {
				if *prep.PatientNumber != p.PatientNumber || chosen[prep.ID] || p.ProcedureCounts[prep.ProcedureID] < 2 ||
					prep.StartAt[:10] != target.StartAt[:10] || prep.EndAt > target.StartAt {
					continue
				}
				allowed := false
				for _, id := range choices[target.ProcedureID] {
					allowed = allowed || id == prep.ProcedureID
				}
				if !allowed {
					continue
				}
				for _, a := range []appointment{prep, target} {
					a.ManuallyModified = true
					slot, e := appointmentSlot(a, p.CourseKey)
					if e != nil {
						return c, e
					}
					slot.id = a.ID
					c.input.occupied = append(c.input.occupied, slot)
					c.protected = append(c.protected, a)
					chosen[a.ID] = true
					p.ProcedureCounts[a.ProcedureID]--
				}
				pairs++
				break
			}
		}
	}
	if len(chosen) < 2 {
		return c, fmt.Errorf("no protected pair")
	}
	rows := []appointment{}
	for _, a := range c.witness.Appointments {
		if !chosen[a.ID] {
			rows = append(rows, a)
		}
	}
	c.witness.Appointments = rows
	c.witness.ScheduledCount = len(rows)
	c, err = addReferencePressure(c, 200+index, index, min(spec.rooms, 1+index%4))
	if err != nil {
		return c, err
	}
	if err := auditLinkedProtected(c, c.witness); err != nil {
		return c, err
	}
	if !previewSegmentFixedTrialEligible(c.input.start, c.input.plans, c.input.procedures, c.input.occupied, true) ||
		previewSegmentFixedEligible(c.input.start, c.input.plans, c.input.procedures, c.input.occupied) {
		return c, fmt.Errorf("incorrect linked eligibility")
	}
	c.name = fmt.Sprintf("LinkedProtected-%02d: %s", index, spec.name)
	return c, nil
}

func auditLinkedProtected(c planted15Case, result scheduleResponse) error {
	if err := referenceValidate(c.input, result); err != nil {
		return err
	}
	if err := validateProtectedCourseAppointments(c.input.start, c.fullPlans, c.input.procedures, c.input.cfg, c.input.occupied, c.input.absences, c.protected); err != nil {
		return err
	}
	full := result
	full.ScheduledCount += len(c.protected)
	if err := validateFinalCourse(c.input.start, c.fullPlans, c.input.procedures, c.input.cfg, c.input.occupied, c.input.absences, c.protected, full); err != nil {
		return err
	}
	// Independent audit of BOTH protected and new appointments together.
	plans, _, err := mandatoryCoursePlans(catalogOptionalPlans(c.fullPlans, c.input.procedures))
	if err != nil {
		return err
	}
	full.Appointments = append(append([]appointment(nil), c.protected...), result.Appointments...)
	return jointAudit(c.input.start, plans, c.input.procedures, c.input.cfg, withoutCourseAppointments(c.input.occupied, c.protected), c.input.absences, full)
}

func TestLinkedProtectedWitnessValidity(t *testing.T) {
	for i := range linkedProtectedSpecs {
		c, err := makeLinkedProtectedCase(i + 1)
		if err != nil {
			t.Fatalf("case %d: %v", i+1, err)
		}
		t.Logf("LINKED_PROTECTED case=%d demand=%d fixed=%d", i+1, c.fullDemand, len(c.protected))
	}
}
