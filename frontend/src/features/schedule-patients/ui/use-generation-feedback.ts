import {useState} from "react"
import {BackendRequestError, sendBackendRequest} from "@/shared/api/backend-client"
import {explainApiError} from "@/shared/api/error-messages"
import {readCount, readUnscheduledDetails, readWarnings, type SchedulePreview} from "@/shared/api/schedule-feedback"
import {notify} from "@/shared/lib/notifications"
import {incompleteFeedback, type GenerationFeedback, type VersionedFeedback} from "../model/generation-feedback"

const path = "/v1/schedules/generate"

export const requestSchedule = async (date: string, preview: boolean): Promise<SchedulePreview> => {
  const result = await sendBackendRequest<SchedulePreview>(path, "POST", {date, ...(preview ? {preview: true} : {})}, {notifyOnError: false})
  if (!result || readCount(result.scheduledCount) === undefined || readCount(result.unscheduledCount) === undefined ||
      (result.searchStatus === "complete" && result.unscheduledCount > 0) ||
      ((result.searchStatus === "search_exhausted" || result.searchStatus === "infeasible") && result.unscheduledCount === 0)) {
    throw new BackendRequestError(200, "invalid response body", path)
  }
  return {...result, unscheduledDetails: readUnscheduledDetails(result.unscheduledDetails), warnings: readWarnings(result.warnings)}
}

export const notifyGenerationResult = (result: SchedulePreview) => {
  const mandatory = `Обязательные сеансы: размещено ${result.scheduledCount} из ${result.scheduledCount}.`
  const optional = `\nДополнительные сеансы: размещено ${result.optionalScheduledCount ?? 0}, пропущено ${result.optionalSkippedCount ?? 0}.`
  notify.success("Расписание успешно составлено", mandatory + optional)
}

export const useGenerationFeedback = (courseVersion: string, optionalIds: string[]) => {
  const [notice, setNotice] = useState<VersionedFeedback | null>(null)
  const [open, setOpen] = useState(false)
  const stale = notice !== null && notice.version !== courseVersion
  const present = (report: GenerationFeedback, version = courseVersion) => {
    setNotice({version, report})
    setOpen(true)
  }
  const clear = () => { setNotice(null); setOpen(false) }
  const presentIncomplete = (result: SchedulePreview | NonNullable<BackendRequestError["scheduleReport"]>, version: string) => {
    // Older servers included optional rows in the mandatory remainder.
    const unscheduledDetails = (result.unscheduledDetails ?? []).filter(item => !item.procedureId || !optionalIds.includes(item.procedureId))
    present(incompleteFeedback({...result, unscheduledDetails}), version)
  }
  const presentError = (error: unknown, version: string, phase: "preview" | "save") => {
    if (error instanceof BackendRequestError && error.status === 422 && error.scheduleReport && error.unscheduledCount > 0) {
      presentIncomplete(error.scheduleReport, version)
      return
    }
    const message = explainApiError(error instanceof BackendRequestError
      ? {status: error.status, reason: error.reason, path: error.path, method: "POST"}
      : {path, method: "POST"})
    // A disconnected client cannot know whether a save committed on the server.
    const uncertain = phase === "save" && (!(error instanceof BackendRequestError) || error.status < 400 || error.status >= 500)
    present({kind: "error", title: message.title,
      description: message.description + (uncertain ? " Перед повторным расчётом проверьте сохранённый календарь." : ""), warnings: []}, version)
  }
  return {notice, stale, open, setOpen, present, presentIncomplete, presentError, clear}
}
