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

export type SchedulePreview = ScheduleReport & {scheduledCount: number}

export const readCount = (value: unknown): number | undefined =>
  typeof value === "number" && Number.isSafeInteger(value) && value >= 0 ? value : undefined

export const readWarnings = (value: unknown): string[] => Array.isArray(value)
  ? value.filter((item): item is string => typeof item === "string" && Boolean(item.trim())) : []

export const readUnscheduledDetails = (value: unknown): UnscheduledDetail[] => {
  if (!Array.isArray(value)) return []
  return value.flatMap((item) => {
    if (!item || typeof item !== "object") return []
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
