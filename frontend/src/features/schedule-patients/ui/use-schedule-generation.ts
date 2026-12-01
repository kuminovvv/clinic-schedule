import {useEffect, useRef} from "react"
import {useRouter} from "next/navigation"
import type {Procedure} from "@/entities/procedure"
import {BackendRequestError} from "@/shared/api/backend-client"
import {createScheduleDraft} from "@/shared/api/schedule-draft-client"
import {notify} from "@/shared/lib/notifications"
import type {PatientPlan} from "../model/types"
import {notifyGenerationResult, requestSchedule, useGenerationFeedback} from "./use-generation-feedback"
import {shortPlanIssue} from "../model/generation-feedback"
import {useCourseVersion} from "./use-course-version"

type UseScheduleGenerationProps = {
  plans: PatientPlan[]
  procedureDrafts: Procedure[]
  saveProcedureDrafts: (procedures: Procedure[]) => Promise<boolean>
  selectedPatientNumber: number | null
  dateKey: string
  validProcedures: boolean
  validPlans: boolean
  planIssue: string | null
  isGenerating: boolean
  setIsGenerating: (isGenerating: boolean) => void
  setSaveError: (hasError: boolean) => void
  planConflictRef: {current: boolean}
  setPlanConflict: (hasConflict: boolean) => void
  flushProcedureSaves: () => Promise<boolean>
  procedureSaveFailed: {current: boolean}
  planSaveQueue: {current: Promise<void>}
  planSaveTimerRef: {current: number | null}
  lastSavedPlan: {current: string}
  savePlanDraft: (plans: PatientPlan[], patientNumber: number | null) => Promise<void>
}

export const useScheduleGeneration = (props: UseScheduleGenerationProps) => {
  const router = useRouter()
  const {
    plans, procedureDrafts, saveProcedureDrafts, selectedPatientNumber, dateKey,
    validProcedures, validPlans, planIssue, isGenerating, setIsGenerating, setSaveError,
    planConflictRef, setPlanConflict, flushProcedureSaves, procedureSaveFailed,
    planSaveQueue, planSaveTimerRef, lastSavedPlan, savePlanDraft,
  } = props
  const savedProcedures = procedureDrafts.map((procedure) => ({...procedure, name: procedure.name.trim()}))
  const {version: courseVersion, currentVersion} = useCourseVersion(JSON.stringify({dateKey, plans, procedureDrafts: savedProcedures}))
  const activeRef = useRef(false)
  const mountedRef = useRef(false)
  const feedback = useGenerationFeedback(courseVersion, procedureDrafts.filter(item => item.isOptional).map(item => item.id))

  useEffect(() => {
    mountedRef.current = true
    return () => { mountedRef.current = false }
  }, [])

  const current = (version: number) => mountedRef.current && currentVersion.current === version && !planConflictRef.current
  const finishGeneration = async (version: number) => {
    if (!current(version)) return
    try {
      const result = await requestSchedule(dateKey, false)
      if (!mountedRef.current) return
      if (result.unscheduledCount > 0) {
        feedback.presentIncomplete(result, version)
        return
      }
      notifyGenerationResult(result)
      feedback.clear()
      if (current(version)) router.push("/?date=" + dateKey)
    } catch (error) {
      if (mountedRef.current) feedback.presentError(error, version, "save")
    }
  }

  const confirmGeneration = async () => {
    if (activeRef.current || isGenerating || feedback.stale || feedback.notice?.report.kind !== "confirmation" || !current(courseVersion)) return
    activeRef.current = true
    setIsGenerating(true)
    try {
      await finishGeneration(courseVersion)
    } finally {
      activeRef.current = false
      if (mountedRef.current) setIsGenerating(false)
    }
  }

  const openDraft = async () => {
    const report = feedback.notice?.report
    if (activeRef.current || isGenerating || feedback.stale || !current(courseVersion) ||
        !validPlans || !validProcedures || !report?.draftSeed ||
        (report.kind !== "incomplete" && report.kind !== "confirmation")) return
    activeRef.current = true
    setIsGenerating(true)
    try {
      const {draft, resumed} = await createScheduleDraft(dateKey, report.draftSeed)
      if (current(courseVersion)) {
        feedback.clear()
        if (resumed) notify.info("Открыт существующий черновик", "Загружена последняя сохранённая версия. Предыдущий черновик не перезаписан.")
        router.push("/schedule/draft?date=" + encodeURIComponent(draft.date))
      }
    } catch (error) {
      if (mountedRef.current) feedback.presentError(error, courseVersion, "preview")
    } finally {
      activeRef.current = false
      if (mountedRef.current) setIsGenerating(false)
    }
  }

  const flushPlanSaves = async () => {
    if (planSaveTimerRef.current !== null) {
      window.clearTimeout(planSaveTimerRef.current)
      planSaveTimerRef.current = null
    }
    if (planConflictRef.current) return false
    if (planIssue) {
      notify.constraint("Сначала завершите назначение", shortPlanIssue(planIssue))
      return false
    }
    try {
      await planSaveQueue.current
      if (JSON.stringify({plans, selectedPatientNumber}) !== lastSavedPlan.current) await savePlanDraft(plans, selectedPatientNumber)
      setSaveError(false)
      return true
    } catch (error) {
      setSaveError(true)
      if (error instanceof BackendRequestError && error.status === 409) {
        planConflictRef.current = true
        setPlanConflict(true)
        notify.error("Данные изменились в другом окне", "Автосохранение остановлено, чтобы не потерять изменения. Обновите страницу.")
      }
      return false
    }
  }

  const changeCourseDate = async (nextDate: string) => {
    const date = new Date(`${nextDate}T00:00:00Z`)
    if (!/^\d{4}-\d{2}-\d{2}$/.test(nextDate) || Number.isNaN(date.getTime()) || date.toISOString().slice(0, 10) !== nextDate || nextDate === dateKey || isGenerating) return
    try {
      if (!(await flushProcedureSaves()) || procedureSaveFailed.current) return
      if (!(await flushPlanSaves())) return
      router.push(`/schedule/patients?date=${encodeURIComponent(nextDate)}`)
    } catch (error) {
      setSaveError(true)
      if (error instanceof BackendRequestError && error.status === 409) {
        planConflictRef.current = true
        setPlanConflict(true)
        notify.error("Данные изменились в другом окне", "Автосохранение остановлено, чтобы не потерять изменения. Обновите страницу.")
      }
    }
  }

  const submit = async () => {
    if (!validPlans) {
      feedback.present({kind: "validation", title: "Проверьте назначения пациентов",
        description: "Исправьте перечисленные пункты перед расчётом.", warnings: []})
      return
    }
    if (!validProcedures || planConflictRef.current || isGenerating || activeRef.current) return
    activeRef.current = true
    setIsGenerating(true)
    // A previous confirmation must never survive a new calculation.
    feedback.clear()
    if (planSaveTimerRef.current !== null) {
      window.clearTimeout(planSaveTimerRef.current)
      planSaveTimerRef.current = null
    }
    try {
      try {
        if (!(await saveProcedureDrafts(savedProcedures))) {
          setSaveError(true)
          feedback.present({kind: "error", title: "Не удалось сохранить каталог", description: "Проверьте уведомления и повторите расчёт после сохранения каталога.", warnings: []})
          return
        }
        await planSaveQueue.current
        if (!current(courseVersion)) return
        await savePlanDraft(plans, selectedPatientNumber)
        setSaveError(false)
      } catch (error) {
        setSaveError(true)
        if (error instanceof BackendRequestError && error.status === 409) {
          planConflictRef.current = true
          setPlanConflict(true)
        }
        if (mountedRef.current) feedback.presentError(error, courseVersion, "preview")
        return
      }
      if (!current(courseVersion) || !plans.some((plan) => plan.procedureIds.length)) return
      const preview = await requestSchedule(dateKey, true)
      if (!mountedRef.current) return
      if (preview.unscheduledCount > 0) {
        feedback.presentIncomplete(preview, courseVersion, preview.draftSeed)
        return
      }
      if (preview.warnings?.length) {
        feedback.present({kind: "confirmation", title: "Проверьте ограничения курса",
          description: "Предварительный расчёт завершён. Ознакомьтесь с предупреждениями перед сохранением.", result: preview, warnings: preview.warnings, draftSeed: preview.draftSeed}, courseVersion)
        return
      }
      if (!current(courseVersion)) {
        notify.constraint("Назначения изменились", "Проверьте курс и нажмите «Составить курс процедур» ещё раз.")
        return
      }
      await finishGeneration(courseVersion)
    } catch (error) {
      if (mountedRef.current) feedback.presentError(error, courseVersion, "preview")
    } finally {
      activeRef.current = false
      if (mountedRef.current) setIsGenerating(false)
    }
  }

  return {changeCourseDate, flushPlanSaves, submit, feedback, confirmGeneration, openDraft}
}
