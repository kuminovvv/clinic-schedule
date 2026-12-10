package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"math/rand"
	"sort"
	"time"
)

type courseSearchSeedSlot struct {
	StartAt        string `json:"startAt"`
	EndAt          string `json:"endAt"`
	PatientNumber  *int   `json:"patientNumber,omitempty"`
	ProcedureID    string `json:"procedureId,omitempty"`
	SourcePlanDate string `json:"sourcePlanDate,omitempty"`
	Room           string `json:"room,omitempty"`
}

// courseSearchRNG keeps equivalent inputs reproducible without relying on a
// fixed benchmark seed. A changed course, catalog, calendar or occupancy gets
// its own deterministic search sequence.
func courseSearchRNG(start time.Time, plans []patientPlan, procedures map[string]procedure,
	configuration settings, occupied []timeSlot, absences map[int]map[string]bool) *rand.Rand {
	orderedPlans := append([]patientPlan(nil), plans...)
	sort.SliceStable(orderedPlans, func(i, j int) bool {
		return orderedPlans[i].PatientNumber < orderedPlans[j].PatientNumber
	})

	orderedOccupied := make([]courseSearchSeedSlot, 0, len(occupied))
	for _, slot := range occupied {
		orderedOccupied = append(orderedOccupied, courseSearchSeedSlot{
			StartAt: slot.start.Format("2006-01-02T15:04"), EndAt: slot.end.Format("2006-01-02T15:04"),
			PatientNumber: slot.patient, ProcedureID: slot.procedureID,
			SourcePlanDate: slot.sourcePlanDate, Room: slot.room,
		})
	}
	sort.SliceStable(orderedOccupied, func(i, j int) bool {
		a, b := orderedOccupied[i], orderedOccupied[j]
		if a.StartAt != b.StartAt {
			return a.StartAt < b.StartAt
		}
		if a.EndAt != b.EndAt {
			return a.EndAt < b.EndAt
		}
		if a.Room != b.Room {
			return a.Room < b.Room
		}
		if a.ProcedureID != b.ProcedureID {
			return a.ProcedureID < b.ProcedureID
		}
		if a.SourcePlanDate != b.SourcePlanDate {
			return a.SourcePlanDate < b.SourcePlanDate
		}
		if a.PatientNumber == nil || b.PatientNumber == nil {
			return a.PatientNumber == nil && b.PatientNumber != nil
		}
		return *a.PatientNumber < *b.PatientNumber
	})

	courseKey := start.Format("2006-01-02")
	if len(orderedPlans) > 0 && orderedPlans[0].CourseKey != "" {
		courseKey = orderedPlans[0].CourseKey
	}
	seedInput := struct {
		StartDate  string                  `json:"startDate"`
		CourseKey  string                  `json:"courseKey"`
		Plans      []patientPlan           `json:"plans"`
		Procedures map[string]procedure    `json:"procedures"`
		Settings   settings                `json:"settings"`
		Occupied   []courseSearchSeedSlot  `json:"occupied"`
		Absences   map[int]map[string]bool `json:"absences"`
	}{
		StartDate: start.Format("2006-01-02"), CourseKey: courseKey,
		Plans: orderedPlans, Procedures: procedures, Settings: configuration,
		Occupied: orderedOccupied, Absences: absences,
	}
	encoded, _ := json.Marshal(seedInput)
	digest := sha256.Sum256(encoded)
	seed := int64(binary.LittleEndian.Uint64(digest[:8]) & 0x7fffffffffffffff)
	return rand.New(rand.NewSource(seed))
}
