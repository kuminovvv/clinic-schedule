import assert from "node:assert/strict"
import {parseSchedulePreview} from "../src/shared/api/schedule-feedback.ts"
import {isGenerationFeedbackStale} from "../src/features/schedule-patients/model/generation-feedback.ts"

assert.equal(isGenerationFeedbackStale({version:7,identityKey:"patient-7:course-a"},7,"patient-7:course-a"),false)
assert.equal(isGenerationFeedbackStale({version:7,identityKey:"patient-7:course-a"},7,"patient-7:course-b"),true)
assert.equal(isGenerationFeedbackStale({version:7,identityKey:"patient-7:course-a"},8,"patient-7:course-a"),true)

const appointment = (id) => ({id, title: `Запись ${id}`, startAt: "2026-12-14T09:00", endAt: "2026-12-14T09:30"})
const manual = {...appointment("manual-1"), patientNumber: 7, room: "Кабинет 2", generatedByPlanner: false}
const base = {
  searchStatus: "complete",
  scheduledCount: 2,
  unscheduledCount: 0,
  warnings: [],
  optionalRequestedCount: 0,
  optionalScheduledCount: 0,
  optionalSkippedCount: 0,
  snapshotToken: "sha256-preview-token",
  addedCount: 1,
  preservedCount: 1,
  removedCount: 1,
  appointments: [appointment("new")],
  preservedAppointments: [appointment("kept")],
  removedAppointments: [appointment("old")],
}

assert.equal(parseSchedulePreview({...base, operation: "replace"}, "replace")?.operation, "replace")
const manualPreview = parseSchedulePreview({...base, operation: "replace", selectableAppointments: [manual], preserveAppointmentIds: [manual.id]}, "replace")
assert.deepEqual(manualPreview?.selectableAppointments?.map(item=>item.id), [manual.id])
assert.deepEqual(manualPreview?.preserveAppointmentIds, [manual.id])
assert.equal(parseSchedulePreview({...base, operation: "replace", selectableAppointments: [manual], preserveAppointmentIds: [manual.id], selectionRequired: true, selectionConflict: "manual conflict"}, "replace")?.selectionRequired, true, "conflicting default manual selections must return a reviewable preview")
assert.deepEqual(parseSchedulePreview({...base, operation: "replace", selectableAppointments: [manual], preserveAppointmentIds: []}, "replace")?.preserveAppointmentIds, [], "an explicit empty selection must remain distinct from the default selection")
assert.equal(parseSchedulePreview({...base, operation: "replace", selectableAppointments: [manual], preserveAppointmentIds: ["unknown"]}, "replace"), undefined, "selected manual IDs must belong to the selectable set")
assert.equal(parseSchedulePreview({...base, operation: "replace", selectableAppointments: [manual], preserveAppointmentIds: [manual.id, manual.id]}, "replace"), undefined, "duplicate manual IDs must fail closed")
assert.equal(parseSchedulePreview({...base, operation: "supplement", removedCount: 0, removedAppointments: []}, "supplement")?.operation, "supplement")
assert.equal(parseSchedulePreview({...base, operation: "supplement", removedCount: 0, removedAppointments: [], selectableAppointments: [manual], preserveAppointmentIds: [manual.id]}, "supplement"), undefined, "supplement must not accept a manual replacement selection")
assert.equal(parseSchedulePreview({...base}, "replace"), undefined, "missing operation must fail closed")
assert.equal(parseSchedulePreview({...base, operation: "replace"}, "supplement"), undefined, "wrong operation must fail closed")
assert.equal(parseSchedulePreview({...base, operation: "replace", snapshotToken: ""}, "replace"), undefined, "missing snapshot token must fail closed")
assert.equal(parseSchedulePreview({...base, operation: "replace", addedCount: 2}, "replace"), undefined, "diff counts must match returned appointment lists")
assert.equal(parseSchedulePreview({...base, operation: "supplement"}, "supplement"), undefined, "supplement must never remove appointments")

// Match the server's wire format for the first calculation on an empty calendar.
const emptyCalendarBase = {...base}
delete emptyCalendarBase.preservedAppointments
delete emptyCalendarBase.removedAppointments
const firstPreview = {...emptyCalendarBase, scheduledCount: 1, preservedCount: 0, removedCount: 0}
for (const operation of ["replace", "supplement"]) {
  assert.equal(parseSchedulePreview({...firstPreview, operation}, operation)?.addedCount, 1)
  for (const field of ["addedCount", "preservedCount", "removedCount"]) {
    const missing = {...firstPreview, operation}
    delete missing[field]
    assert.equal(parseSchedulePreview(missing, operation), undefined, `missing ${field} must fail closed`)
  }
}
const alreadyComplete = {...base, operation: "supplement", addedCount: 0, appointments: [], removedCount: 0, removedAppointments: []}
assert.equal(parseSchedulePreview(alreadyComplete, "supplement")?.addedCount, 0)

console.log("schedule preview contract tests passed (operation, snapshot token, diff counts, manual selection identity, supplement safety)")
