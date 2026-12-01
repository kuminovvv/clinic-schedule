import {useEffect, useRef, useState} from "react"
import {useRouter} from "next/navigation"
import {BackendRequestError, sendBackendRequest} from "@/shared/api/backend-client"
import {explainApiError} from "@/shared/api/error-messages"
import {draftPath, draftReference, parseScheduleDraft, type DraftEdit, type ScheduleDraft} from "@/shared/api/schedule-draft"
import {loadScheduleDraft} from "@/shared/api/schedule-draft-client"
import {notify} from "@/shared/lib/notifications"
import {parseDraftPublication} from "./draft-publication"

type State =
  | {kind: "loading"}
  | {kind: "ready"; draft: ScheduleDraft}
  | {kind: "missing"; uncertain: boolean}
  | {kind: "unavailable"; draft?: ScheduleDraft}

const readState = async (date: string, uncertain = false): Promise<State> => {
  const draft = await loadScheduleDraft(date)
  return draft ? {kind: "ready", draft} : {kind: "missing", uncertain}
}

export const useScheduleDraft = (date: string) => {
  const router = useRouter()
  const [state, setState] = useState<State>({kind: "loading"})
  const [isBusy, setIsBusy] = useState(false)
  const active = useRef(false)
  const mounted = useRef(false)
  useEffect(() => {
    let current = true
    mounted.current = true
    readState(date).then(next => {
      if (current) setState(next)
    }).catch(() => {
      if (current) setState({kind: "unavailable"})
    })
    return () => {current = false; mounted.current = false}
  }, [date])

  useEffect(() => {
    if (!isBusy) return
    const warn = (event: BeforeUnloadEvent) => {event.preventDefault(); event.returnValue = ""}
    window.addEventListener("beforeunload", warn)
    return () => window.removeEventListener("beforeunload", warn)
  }, [isBusy])

  const begin = () => {
    if (active.current || !mounted.current) return false
    active.current = true
    setIsBusy(true)
    return true
  }
  const finish = () => {
    active.current = false
    if (mounted.current) setIsBusy(false)
  }
  const reload = async () => {
    if (!begin()) return
    try {
      const next = await readState(date, state.kind === "missing" && state.uncertain)
      if (mounted.current) setState(next)
    } catch {
      if (mounted.current) setState({kind: "unavailable", draft: "draft" in state ? state.draft : undefined})
    } finally {finish()}
  }

  const recover = async (error: unknown, draft: ScheduleDraft, method: "POST" | "DELETE", path: string, action: "edit" | "publish" | "discard") => {
    const known = error instanceof BackendRequestError
    const message = explainApiError(known ? {path, method, status: error.status, reason: error.reason} : {path, method})
    const definitive = known && (error.status === 400 || error.status === 422)
    const uncertain = !known || error.status < 400 || error.status >= 500
    if (!mounted.current) return
    if (definitive) {
      notify.warning(message.title, message.description)
      return
    }
    // Never replay a mutation on an uncertain response, even if it timed out.
    try {
      const next = await readState(date, action !== "edit" || uncertain)
      if (!mounted.current) return
      setState(next)
      if (next.kind === "missing") {
        notify.warning("Черновик больше не найден", "Проверьте сохранённый календарь перед повторным расчётом.")
      } else if (uncertain) {
        notify.warning("Ответ на изменение не получен", "Загружена последняя версия с сервера. Проверьте её перед следующим действием.")
      } else {
        notify.warning(message.title, message.description)
      }
    } catch {
      if (mounted.current) {
        setState({kind: "unavailable", draft})
        notify.error("Не удалось проверить сохранение", "Редактирование остановлено до загрузки актуальной версии черновика.")
      }
    }
  }

  const edit = async (change: DraftEdit, expectedRevision: number) => {
    if (state.kind !== "ready" || state.draft.stale || state.draft.revision !== expectedRevision || !begin()) return false
    const draft = state.draft
    const path = draftPath + "/edit"
    try {
      const value = await sendBackendRequest<unknown>(path, "POST", {...draftReference(draft), ...change}, {notifyOnError: false})
      const next = parseScheduleDraft(value, date)
      if (!next || next.id !== draft.id || next.revision !== draft.revision + 1 || next.stale ||
          next.result.scheduledCount + next.result.unscheduledCount !== draft.result.scheduledCount + draft.result.unscheduledCount ||
          next.result.scheduledCount !== draft.result.scheduledCount + (change.action === "place" ? 1 : change.action === "remove" ? -1 : 0)) {
        throw new BackendRequestError(200, "invalid response body", path)
      }
      if (!mounted.current) return false
      setState({kind: "ready", draft: next})
      if (draft.result.unscheduledCount && !next.result.unscheduledCount) {
        notify.success("Все обязательные сеансы размещены", "Дополнительные процедуры рассчитаны автоматически.")
      }
      return true
    } catch (error) {
      await recover(error, draft, "POST", path, "edit")
      return false
    } finally {finish()}
  }

  const publish = async (confirmIncomplete: boolean, expectedRevision: number) => {
    if (state.kind !== "ready" || state.draft.stale || state.draft.revision !== expectedRevision ||
        (state.draft.result.unscheduledCount > 0) !== confirmIncomplete || !begin()) return
    const draft = state.draft
    const path = draftPath + "/publish"
    try {
      const value = await sendBackendRequest<unknown>(path, "POST", {...draftReference(draft), confirmIncomplete}, {notifyOnError: false})
      const result = parseDraftPublication(value, draft)
      if (!result) throw new BackendRequestError(200, "invalid response body", path)
      if (!mounted.current) return
      setState({kind: "missing", uncertain: false})
      const details = `Обязательные: ${result.scheduledCount} из ${result.scheduledCount + result.unscheduledCount}. Дополнительные: размещено ${result.optionalScheduledCount}, пропущено ${result.optionalSkippedCount}.`
      if (result.unscheduledCount) notify.warning("Неполное расписание сохранено", details)
      else notify.success("Расписание успешно составлено", details)
      router.push("/?date=" + encodeURIComponent(date))
    } catch (error) {
      await recover(error, draft, "POST", path, "publish")
    } finally {finish()}
  }

  const discard = async (expectedRevision: number) => {
    if (state.kind !== "ready" || state.draft.revision !== expectedRevision || !begin()) return
    const draft = state.draft
    try {
      const value = await sendBackendRequest<unknown>(draftPath, "DELETE", draftReference(draft), {notifyOnError: false})
      if (value !== null) throw new BackendRequestError(200, "invalid response body", draftPath)
      if (!mounted.current) return
      setState({kind: "missing", uncertain: false})
      notify.success("Черновик отменён", "Сохранённое расписание не изменилось.")
      router.push("/?date=" + encodeURIComponent(date))
    } catch (error) {
      await recover(error, draft, "DELETE", draftPath, "discard")
    } finally {finish()}
  }
  return {state, isBusy, edit, publish, discard, reload}
}
