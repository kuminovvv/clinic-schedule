export type UnscheduledDetail = {
  patientNumber: number
  procedureId?: string
  procedureName: string
  requestedCount: number
  scheduledCount?: number
  missingCount: number
  reasonCode?: string
  reason?: string
  recommendation?: string
}

export type ScheduleAppointmentPreview = {
  id: string
  title: string
  startAt: string
  endAt: string
  patientNumber?: number
  procedureId?: string
  room?: string
}

export type ScheduleReport = {
  searchStatus?: "complete" | "infeasible" | "search_exhausted"
  infeasibilityProof?: string
  scheduledCount?: number
  unscheduledCount: number
  unscheduledDetails?: UnscheduledDetail[]
  warnings?: string[]
  optionalRequestedCount?: number
  optionalScheduledCount?: number
  optionalSkippedCount?: number
  operation?: "replace" | "supplement"
  snapshotToken?: string
  addedCount?: number
  preservedCount?: number
  removedCount?: number
  appointments?: ScheduleAppointmentPreview[]
  preservedAppointments?: ScheduleAppointmentPreview[]
  removedAppointments?: ScheduleAppointmentPreview[]
  selectableAppointments?: ScheduleAppointmentPreview[]
  preserveAppointmentIds?: string[]
  selectionRequired?: boolean
  selectionConflict?: string
}

export type SchedulePreview = Omit<ScheduleReport, "operation" | "snapshotToken" | "addedCount" | "preservedCount" | "removedCount"> & {
  searchStatus: NonNullable<ScheduleReport["searchStatus"]>
  scheduledCount: number
  warnings: string[]
  optionalRequestedCount: number
  optionalScheduledCount: number
  optionalSkippedCount: number
  operation: NonNullable<ScheduleReport["operation"]>
  snapshotToken: string
  addedCount: number
  preservedCount: number
  removedCount: number
}

export const isRecord = (value: unknown): value is Record<string, unknown> =>
  value !== null && typeof value === "object" && !Array.isArray(value)

export const readCount = (value: unknown): number | undefined =>
  typeof value === "number" && Number.isSafeInteger(value) && value >= 0 ? value : undefined

export const readWarnings = (value: unknown): string[] => Array.isArray(value)
  ? value.filter((item): item is string => typeof item === "string" && Boolean(item.trim())) : []

export const readSearchStatus = (value: unknown): ScheduleReport["searchStatus"] =>
  value === "complete" || value === "infeasible" || value === "search_exhausted" ? value : undefined

export const readUnscheduledDetails = (value: unknown): UnscheduledDetail[] => {
  if (!Array.isArray(value)) return []
  return value.flatMap((item) => {
    if (!isRecord(item)) return []
    const patientNumber = readCount(item.patientNumber)
    const requestedCount = readCount(item.requestedCount)
    const missingCount = readCount(item.missingCount)
    if (!patientNumber || !requestedCount || !missingCount || missingCount > requestedCount || typeof item.procedureName !== "string") return []
    return [{patientNumber, requestedCount, missingCount, procedureName: item.procedureName,
      procedureId: typeof item.procedureId === "string" ? item.procedureId : undefined,
      scheduledCount: requestedCount - missingCount,
      reasonCode: typeof item.reasonCode === "string" ? item.reasonCode : undefined,
      reason: typeof item.reason === "string" ? item.reason : undefined,
      recommendation: typeof item.recommendation === "string" ? item.recommendation : undefined}]
  })
}

const readAppointmentPreviews = (value: unknown): ScheduleAppointmentPreview[] => {
  if (!Array.isArray(value)) return []
  return value.flatMap((item) => {
    if (!isRecord(item) || typeof item.id !== "string" || !item.id ||
        typeof item.title !== "string" || typeof item.startAt !== "string" || typeof item.endAt !== "string") return []
    return [{
      id: item.id,
      title: item.title,
      startAt: item.startAt,
      endAt: item.endAt,
      patientNumber: readCount(item.patientNumber),
      procedureId: typeof item.procedureId === "string" ? item.procedureId : undefined,
      room: typeof item.room === "string" ? item.room : undefined,
    }]
  })
}

export const parseSchedulePreview = (value: unknown, expectedOperation: NonNullable<ScheduleReport["operation"]>): SchedulePreview | undefined => {
  if (!isRecord(value)) return undefined
  const searchStatus = readSearchStatus(value.searchStatus)
  const scheduledCount = readCount(value.scheduledCount)
  const unscheduledCount = readCount(value.unscheduledCount)
  const optionalRequestedCount = readCount(value.optionalRequestedCount)
  const optionalScheduledCount = readCount(value.optionalScheduledCount)
  const optionalSkippedCount = readCount(value.optionalSkippedCount)
  const operation = value.operation === "replace" || value.operation === "supplement" ? value.operation : undefined
  const snapshotToken = typeof value.snapshotToken === "string" && value.snapshotToken ? value.snapshotToken : undefined
  const addedCount = readCount(value.addedCount)
  const preservedCount = readCount(value.preservedCount)
  const removedCount = readCount(value.removedCount)
  const appointments = readAppointmentPreviews(value.appointments)
  const preservedAppointments = readAppointmentPreviews(value.preservedAppointments)
  const removedAppointments = readAppointmentPreviews(value.removedAppointments)
  const selectableAppointments = readAppointmentPreviews(value.selectableAppointments)
  const preserveAppointmentIds = Array.isArray(value.preserveAppointmentIds)
    ? value.preserveAppointmentIds.filter((item): item is string => typeof item === "string" && Boolean(item.trim()))
    : []
  const selectionRequired = value.selectionRequired === true
  const selectionConflict = typeof value.selectionConflict === "string" ? value.selectionConflict : undefined
  const selectableIds = new Set(selectableAppointments.map(item => item.id))
  if (!searchStatus || !operation || operation !== expectedOperation || !snapshotToken ||
      addedCount === undefined || preservedCount === undefined || removedCount === undefined ||
      addedCount !== appointments.length || preservedCount !== preservedAppointments.length || removedCount !== removedAppointments.length ||
      (operation === "supplement" && (removedCount !== 0 || removedAppointments.length !== 0)) ||
      scheduledCount === undefined || unscheduledCount === undefined ||
      optionalRequestedCount === undefined || optionalScheduledCount === undefined || optionalSkippedCount === undefined ||
      !Number.isSafeInteger(scheduledCount + unscheduledCount) || (scheduledCount + unscheduledCount === 0 && !selectionRequired) ||
      (searchStatus === "complete") !== (unscheduledCount === 0) ||
      optionalScheduledCount + optionalSkippedCount !== optionalRequestedCount ||
      (unscheduledCount > 0 && optionalScheduledCount !== 0) ||
      (Array.isArray(value.selectableAppointments) && selectableAppointments.length !== value.selectableAppointments.length) ||
      (Array.isArray(value.preserveAppointmentIds) && preserveAppointmentIds.length !== value.preserveAppointmentIds.length) ||
      new Set(preserveAppointmentIds).size !== preserveAppointmentIds.length ||
      preserveAppointmentIds.some(id => !selectableIds.has(id)) ||
      (operation === "supplement" && preserveAppointmentIds.length > 0) ||
      (value.selectionRequired !== undefined && typeof value.selectionRequired !== "boolean") ||
      (selectionRequired && (operation !== "replace" || selectableAppointments.length === 0 || !selectionConflict?.trim())) ||
      !Array.isArray(value.warnings)) return undefined
  const warnings = readWarnings(value.warnings)
  if (warnings.length !== value.warnings.length) return undefined
  const infeasibilityProof = typeof value.infeasibilityProof === "string" ? value.infeasibilityProof : undefined
  if (searchStatus === "infeasible" && !infeasibilityProof?.trim()) return undefined
  return {
    searchStatus, scheduledCount, unscheduledCount, warnings, infeasibilityProof,
    optionalRequestedCount, optionalScheduledCount, optionalSkippedCount,
    unscheduledDetails: readUnscheduledDetails(value.unscheduledDetails),
    operation, snapshotToken, addedCount, preservedCount, removedCount,
    appointments, preservedAppointments, removedAppointments, selectableAppointments, preserveAppointmentIds, selectionRequired, selectionConflict,
  }
}
