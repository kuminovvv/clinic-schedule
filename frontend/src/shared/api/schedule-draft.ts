import {isDateKey, parseDraftAppointments, type DraftAppointment} from "./draft-placement"
import {isRecord, parseExactUnscheduledDetails, parseSchedulePreview, readCount, type SchedulePreview} from "./schedule-feedback"

export const draftPath = "/v1/schedule-drafts"

export type DraftReference = {date: string; id: string; revision: number}
export type DraftResult = Omit<SchedulePreview, "searchStatus" | "draftSeed"> & {
  searchStatus: SchedulePreview["searchStatus"] | "manual_incomplete"
  appointments: DraftAppointment[]
}
export type ScheduleDraft = DraftReference & {result: DraftResult; protectedIds: string[]; stale: boolean}
export type DraftSummary = {date: string; scheduledCount: number; unscheduledCount: number}
export type DraftEdit =
  | {action: "place"; patientNumber: number; procedureId: string; startAt: string}
  | {action: "move"; appointmentId: string; startAt: string}
  | {action: "remove"; appointmentId: string}

export const draftReference = (draft: ScheduleDraft): DraftReference => ({
  date: draft.date, id: draft.id, revision: draft.revision,
})

export const parseScheduleDraft = (value: unknown, date: string): ScheduleDraft | undefined => {
  if (!isRecord(value) || !isDateKey(value.date) || value.date !== date ||
      typeof value.id !== "string" || !value.id.trim() || typeof value.stale !== "boolean" ||
      !isRecord(value.result) || !Array.isArray(value.protectedIds)) return undefined
  const revision = readCount(value.revision)
  const protectedIds = value.protectedIds.filter((id): id is string => typeof id === "string" && Boolean(id.trim()))
  if (!revision || protectedIds.length !== value.protectedIds.length || new Set(protectedIds).size !== protectedIds.length) return undefined
  const isManual = value.result.searchStatus === "manual_incomplete"
  const report = parseSchedulePreview(isManual ? {...value.result, searchStatus: "search_exhausted"} : value.result)
  const appointments = parseDraftAppointments(value.result.appointments)
  if (!report || report.scheduledCount + report.unscheduledCount > 3000 || !appointments ||
      appointments.some(item => item.sourcePlanDate !== date || protectedIds.includes(item.id))) return undefined
  const mandatory = appointments.filter(item => !item.optional).length
  const optional = appointments.length - mandatory
  if (mandatory > report.scheduledCount || optional > report.optionalScheduledCount) return undefined
  const protectedCount = report.scheduledCount - mandatory + report.optionalScheduledCount - optional
  if (protectedCount > protectedIds.length || (!report.unscheduledCount && protectedCount !== protectedIds.length)) return undefined
  const details = parseExactUnscheduledDetails(value.result.unscheduledDetails, report.unscheduledCount)
  if (!details) return undefined
  const result: DraftResult = {...report, unscheduledDetails: details, searchStatus: isManual ? "manual_incomplete" : report.searchStatus, appointments}
  return {date, id: value.id, revision, stale: value.stale, protectedIds, result}
}

export const parseDraftSummaries = (value: unknown): DraftSummary[] | undefined => {
  if (!Array.isArray(value)) return undefined
  const summaries: DraftSummary[] = []
  for (const item of value) {
    if (!isRecord(item) || !isDateKey(item.date)) return undefined
    const scheduledCount = readCount(item.scheduledCount)
    const unscheduledCount = readCount(item.unscheduledCount)
    if (scheduledCount === undefined || unscheduledCount === undefined || !Number.isSafeInteger(scheduledCount + unscheduledCount) || scheduledCount + unscheduledCount === 0) return undefined
    summaries.push({date: item.date, scheduledCount, unscheduledCount})
  }
  return new Set(summaries.map(item => item.date)).size === summaries.length ? summaries : undefined
}
