import {useState} from "react"
import {BackendRequestError, sendBackendRequest} from "@/shared/api/backend-client"
import {explainApiError} from "@/shared/api/error-messages"
import {parseSchedulePreview, type SchedulePreview} from "@/shared/api/schedule-feedback"
import type {DraftSeed} from "@/shared/api/draft-placement"
import {notify} from "@/shared/lib/notifications"
import {incompleteFeedback, warningDetailsHint, type GenerationFeedback, type VersionedFeedback} from "../model/generation-feedback"

const path = "/v1/schedules/generate"
const resultNoticeId = "schedule-generation-result"

export const requestSchedule = async (date: string, preview: boolean): Promise<SchedulePreview> => {
  const response = await sendBackendRequest<unknown>(path, "POST", {date, ...(preview ? {preview: true} : {})}, {notifyOnError: false})
  const result = parseSchedulePreview(response)
  if (!result) {
    throw new BackendRequestError(200, "invalid response body", path)
  }
  return result
}

export const notifyGenerationResult = (result: SchedulePreview) => {
  const mandatory = `Обязательные сеансы: размещено ${result.scheduledCount} из ${result.scheduledCount}.`
  const optional = `\nДополнительные сеансы: размещено ${result.optionalScheduledCount ?? 0}, пропущено ${result.optionalSkippedCount ?? 0}.`
  notify.success("Расписание успешно составлено", mandatory + optional)
}

export const useGenerationFeedback = (courseVersion: number, optionalIds: string[]) => {
  const [notice, setNotice] = useState<VersionedFeedback | null>(null)
  const [open, setOpen] = useState(false)
  const stale = notice !== null && notice.version !== courseVersion
  const present = (report: GenerationFeedback, version = courseVersion) => {
    setNotice({version, report})
    if (report.kind === "incomplete") {
      notify.replace(resultNoticeId, "constraint", report.title, `Не размещено обязательных сеансов: ${report.result?.unscheduledCount ?? 0}. Расписание не сохранено.\n${warningDetailsHint}`)
    } else if (report.kind === "confirmation") {
      notify.replace(resultNoticeId, "constraint", report.title, `Есть предупреждения: ${report.warnings.length}. Требуется подтверждение.\n${warningDetailsHint}`)
    } else if (report.kind === "error") {
      notify.replace(resultNoticeId, "error", report.title, warningDetailsHint)
    } else {
      notify.replace(resultNoticeId, "constraint", report.title, `Исправьте назначения перед расчётом.\n${warningDetailsHint}`)
    }
  }
  const clear = () => { setNotice(null); setOpen(false); notify.dismiss(resultNoticeId) }
  const presentIncomplete = (result: SchedulePreview | NonNullable<BackendRequestError["scheduleReport"]>, version: number, draftSeed?: DraftSeed) => {
    // Older servers included optional rows in the mandatory remainder.
    const unscheduledDetails = (result.unscheduledDetails ?? []).filter(item => !item.procedureId || !optionalIds.includes(item.procedureId))
    present({...incompleteFeedback({...result, unscheduledDetails}), draftSeed}, version)
  }
  const presentError = (error: unknown, version: number, phase: "preview" | "save") => {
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
