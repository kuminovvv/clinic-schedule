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
}

export type SchedulePreview = ScheduleReport & {
  searchStatus: NonNullable<ScheduleReport["searchStatus"]>
  scheduledCount: number
  warnings: string[]
  optionalRequestedCount: number
  optionalScheduledCount: number
  optionalSkippedCount: number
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

export const parseSchedulePreview = (value: unknown): SchedulePreview | undefined => {
  if (!isRecord(value)) return undefined
  const searchStatus = readSearchStatus(value.searchStatus)
  const scheduledCount = readCount(value.scheduledCount)
  const unscheduledCount = readCount(value.unscheduledCount)
  const optionalRequestedCount = readCount(value.optionalRequestedCount)
  const optionalScheduledCount = readCount(value.optionalScheduledCount)
  const optionalSkippedCount = readCount(value.optionalSkippedCount)
  if (!searchStatus || scheduledCount === undefined || unscheduledCount === undefined ||
      optionalRequestedCount === undefined || optionalScheduledCount === undefined || optionalSkippedCount === undefined ||
      !Number.isSafeInteger(scheduledCount + unscheduledCount) || scheduledCount + unscheduledCount === 0 ||
      (searchStatus === "complete") !== (unscheduledCount === 0) ||
      optionalScheduledCount + optionalSkippedCount !== optionalRequestedCount ||
      (unscheduledCount > 0 && optionalScheduledCount !== 0) ||
      !Array.isArray(value.warnings)) return undefined
  const warnings = readWarnings(value.warnings)
  if (warnings.length !== value.warnings.length) return undefined
  const infeasibilityProof = typeof value.infeasibilityProof === "string" ? value.infeasibilityProof : undefined
  if (searchStatus === "infeasible" && !infeasibilityProof?.trim()) return undefined
  return {
    searchStatus, scheduledCount, unscheduledCount, warnings, infeasibilityProof,
    optionalRequestedCount, optionalScheduledCount, optionalSkippedCount,
    unscheduledDetails: readUnscheduledDetails(value.unscheduledDetails),
  }
}
