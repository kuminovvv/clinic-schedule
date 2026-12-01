import {isRecord, parseExactUnscheduledDetails, parseSchedulePreview, readCount} from "@/shared/api/schedule-feedback"
import {parseDraftAppointments} from "@/shared/api/draft-placement"
import type {ScheduleDraft} from "@/shared/api/schedule-draft"

export const parseDraftPublication = (value: unknown, draft: ScheduleDraft) => {
  if (!isRecord(value)) return undefined
  const optionalScheduled = readCount(value.optionalScheduledCount)
  const optionalRequested = readCount(value.optionalRequestedCount)
  const optionalSkipped = readCount(value.optionalSkippedCount)
  if (optionalScheduled === undefined || optionalRequested === undefined || optionalSkipped === undefined ||
      optionalScheduled + optionalSkipped !== optionalRequested || optionalRequested !== draft.result.optionalRequestedCount) return undefined
  // In an explicitly published incomplete graph, already protected extras
  // may survive if the server verified their gaps. Ordinary preview is stricter.
  const report = parseSchedulePreview({
    ...value,
    searchStatus: value.searchStatus === "manual_incomplete" ? "search_exhausted" : value.searchStatus,
    ...(draft.result.unscheduledCount ? {optionalScheduledCount: 0, optionalSkippedCount: optionalRequested} : {}),
  })
  if (!report || report.scheduledCount !== draft.result.scheduledCount || report.unscheduledCount !== draft.result.unscheduledCount) return undefined
  if (!parseExactUnscheduledDetails(value.unscheduledDetails, report.unscheduledCount)) return undefined
  const appointments = parseDraftAppointments(value.appointments)
  if (!appointments) return undefined
  const mandatory = appointments.filter(item => !item.optional)
  const expected = draft.result.appointments.filter(item => !item.optional)
  if (mandatory.length !== expected.length || expected.some(item => !mandatory.some(actual =>
    actual.id === item.id && actual.patientNumber === item.patientNumber && actual.procedureId === item.procedureId &&
    actual.startAt === item.startAt && actual.endAt === item.endAt && (actual.room ?? "") === (item.room ?? "") &&
    Boolean(actual.manuallyModified) === Boolean(item.manuallyModified)))) return undefined
  const addedOptional = appointments.length - mandatory.length
  if (addedOptional > optionalScheduled || (report.unscheduledCount > 0 && addedOptional > 0) ||
      optionalScheduled - addedOptional + report.scheduledCount - mandatory.length > draft.protectedIds.length) return undefined
  return {...report, optionalScheduledCount: optionalScheduled, optionalSkippedCount: optionalSkipped}
}
