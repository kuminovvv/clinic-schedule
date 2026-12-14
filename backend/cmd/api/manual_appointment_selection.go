package main

import "fmt"

// selectableManualAppointment identifies a scheduled, patient-linked manual
// session that can either remain fixed or be removed and regenerated. Rows
// without a reliable patient/procedure mapping are deliberately not selectable:
// they remain protected rather than risking deletion of an unrelated booking.
func selectableManualAppointment(item appointment, plans map[int]patientPlan, procedures map[string]procedure) bool {
	if item.Status != "scheduled" || (item.GeneratedByPlanner && !item.ManuallyModified) || item.PatientNumber == nil {
		return false
	}
	patient, exists := plans[*item.PatientNumber]
	if !exists {
		return false
	}
	if item.SourceCourseID != "" && item.SourceCourseID != patient.CourseID {
		return false
	}
	if item.ProcedureID != "" {
		return true
	}
	for _, procedureID := range patient.ProcedureIDs {
		procedure, exists := procedures[procedureID]
		if exists && item.Title == fmt.Sprintf("Пациент %d · %s", patient.PatientNumber, procedure.Name) {
			return true
		}
	}
	return false
}

func manualSelectionRequiredResponse(
	result scheduleResponse,
	snapshotToken string,
	preserved, removed, selectable []appointment,
	selectedIDs []string,
	optionalRequested int,
	conflict error,
) scheduleResponse {
	result.Operation = "replace"
	result.SnapshotToken = snapshotToken
	result.PreservedAppointments = preserved
	result.PreservedCount = len(preserved)
	result.RemovedAppointments = removed
	result.RemovedCount = len(removed)
	result.SelectableAppointments = selectable
	result.PreserveAppointmentIDs = selectedIDs
	result.SelectionRequired = true
	if conflict != nil {
		result.SelectionConflict = conflict.Error()
		result.Warnings = append(result.Warnings, "Измените выбор ручных назначений: "+conflict.Error())
	}
	result.OptionalRequestedCount = optionalRequested
	if result.OptionalScheduledCount > optionalRequested {
		result.OptionalScheduledCount = optionalRequested
	}
	result.OptionalSkippedCount = optionalRequested - result.OptionalScheduledCount
	if result.UnscheduledCount > 0 {
		result.SearchStatus = "infeasible"
		if result.InfeasibilityProof == "" && conflict != nil {
			result.InfeasibilityProof = conflict.Error()
		}
	} else {
		result.SearchStatus = "complete"
		result.InfeasibilityProof = ""
	}
	result.AddedCount = len(result.Appointments)
	return result
}
