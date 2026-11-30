import {explainApiError} from "@/shared/api/error-messages"
import {notify} from "@/shared/lib/notifications"
import {readCount, readUnscheduledDetails, readWarnings, type ScheduleReport, type UnscheduledDetail} from "@/shared/api/schedule-feedback"

type RequestMethod = "GET" | "POST" | "PUT" | "DELETE"
type RequestOptions = {headers?: Record<string, string>; onResponse?: (response: Response) => void; notifyOnError?: boolean}

export class BackendRequestError extends Error {
  constructor(
    readonly status: number,
    readonly reason: string,
    readonly path: string,
    readonly unscheduledDetails: UnscheduledDetail[] = [],
    readonly unscheduledCount = 0,
    readonly searchStatus?: "complete" | "infeasible" | "search_exhausted",
    readonly infeasibilityProof?: string,
    readonly scheduleReport?: ScheduleReport,
  ) {
    super(`Backend request failed: ${status} at ${path}: ${reason}`)
    this.name = "BackendRequestError"
  }
}

const getErrorDetails = async (response: Response) => {
  try {
    const content = await response.json() as Record<string, unknown>
    const details = readUnscheduledDetails(content.unscheduledDetails)
    const searchStatus: BackendRequestError["searchStatus"] = content.searchStatus === "complete" || content.searchStatus === "infeasible" || content.searchStatus === "search_exhausted" ? content.searchStatus : undefined
    const count = readCount(content.unscheduledCount) ?? 0
    const infeasibilityProof = typeof content.infeasibilityProof === "string" ? content.infeasibilityProof : undefined
    const report: ScheduleReport = {searchStatus, infeasibilityProof, unscheduledCount: count, unscheduledDetails: details,
      scheduledCount: readCount(content.scheduledCount), warnings: readWarnings(content.warnings),
      optionalRequestedCount: readCount(content.optionalRequestedCount), optionalScheduledCount: readCount(content.optionalScheduledCount),
      optionalSkippedCount: readCount(content.optionalSkippedCount)}
    return {reason: typeof content.error === "string" ? content.error : "", details, count, searchStatus, infeasibilityProof, report}
  } catch {
    return {reason: "", details: [], count: 0}
  }
}

export const requestBackend = async <T>(
  path: string,
  method: RequestMethod = "GET",
  body?: unknown,
  options?: RequestOptions,
): Promise<T | null> => {
  try {
    const response = await fetch("/api/backend" + path, {
      method,
      headers: { ...(body === undefined ? {} : {"Content-Type": "application/json"}), ...options?.headers },
      body: body === undefined ? undefined : JSON.stringify(body),
      cache: "no-store",
    })
    if (!response.ok) {
      const {reason, details, count, searchStatus, infeasibilityProof, report} = await getErrorDetails(response)
      throw new BackendRequestError(response.status, reason, path, details, count, searchStatus, infeasibilityProof, report)
    }
    options?.onResponse?.(response)
    if (response.status === 204) return null
    try {
      return await response.json() as T
    } catch {
      throw new BackendRequestError(response.status, "invalid response body", path)
    }
  } catch (error) {
    if (options?.notifyOnError === false) throw error
    const issue = error instanceof BackendRequestError
      ? {status: error.status, reason: error.reason, path, method, unscheduledDetails: error.unscheduledDetails, unscheduledCount: error.unscheduledCount, searchStatus: error.searchStatus, infeasibilityProof: error.infeasibilityProof}
      : {path, method}
    const notice = explainApiError(issue)
    if (notice.type === "warning") notify.warning(notice.title, notice.description)
    else notify.error(notice.title, notice.description)
    throw error
  }
}

export const getClientData = async <T>(path: string): Promise<T> => {
  const data = await requestBackend<T>(path)
  return data as T
}

export const sendBackendRequest = <T>(
  path: string, method: Exclude<RequestMethod, "GET">, body?: unknown,
  options?: RequestOptions,
): Promise<T | null> => requestBackend<T>(path, method, body, options)
