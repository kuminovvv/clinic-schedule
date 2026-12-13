import {useEffect, useRef, useState} from "react"
import {useRouter} from "next/navigation"
import type {Procedure} from "@/entities/procedure"
import {BackendRequestError} from "@/shared/api/backend-client"
import {notify} from "@/shared/lib/notifications"
import type {PatientPlan} from "../model/types"
import {notifyGenerationResult, requestSchedule, useGenerationFeedback} from "./use-generation-feedback"
import {confirmationFeedback, shortPlanIssue} from "../model/generation-feedback"
import {useCourseVersion} from "./use-course-version"

type UseScheduleGenerationProps = {
  plans: PatientPlan[]
  procedureDrafts: Procedure[]
  saveProcedureDrafts: (procedures: Procedure[]) => Promise<boolean>
  selectedPatientNumber: number | null
  getPlanId: () => string
  validProcedures: boolean
  validPlans: boolean
  planIssue: string | null
  isGenerating: boolean
  setIsGenerating: (isGenerating: boolean) => void
  setSaveError: (hasError: boolean) => void
  planConflictRef: {current: boolean}
  setPlanConflict: (hasConflict: boolean) => void
  planSaveQueue: {current: Promise<void>}
  planSaveTimerRef: {current: number | null}
  savePlanDraft: (plans: PatientPlan[], patientNumber: number | null) => Promise<string>
}

export const useScheduleGeneration = (props: UseScheduleGenerationProps) => {
  const router = useRouter()
  const {
    plans, procedureDrafts, saveProcedureDrafts, selectedPatientNumber, getPlanId,
    validProcedures, validPlans, planIssue, isGenerating, setIsGenerating, setSaveError,
    planConflictRef, setPlanConflict,
    planSaveQueue, planSaveTimerRef, savePlanDraft,
  } = props
  const savedProcedures = procedureDrafts.map((procedure) => ({...procedure, name: procedure.name.trim()}))
  // A newly assigned server UUID is not an edit of the course content.
  const {version: courseVersion, currentVersion} = useCourseVersion(JSON.stringify({plans: plans.map(plan => {const content = {...plan}; delete content.courseId; return content}), procedureDrafts: savedProcedures}))
  const courseIdentityKey = JSON.stringify(plans.map(({patientNumber, courseId}) => [patientNumber, courseId ?? ""]))
  const activeRef = useRef(false)
  const mountedRef = useRef(false)
  const feedback = useGenerationFeedback(courseVersion, procedureDrafts.filter(item => item.isOptional).map(item => item.id), courseIdentityKey)
  const [selectedManualAppointmentIds, setSelectedManualAppointmentIds] = useState<string[]>([])
  const previewSelection = feedback.notice?.report.result?.preserveAppointmentIds ?? []
  const selectedManualSignature = [...selectedManualAppointmentIds].sort().join("\u0000")
  const previewManualSignature = [...previewSelection].sort().join("\u0000")
  const selectionReport = feedback.notice?.report
  const manualSelectionDirty = (selectionReport?.kind === "confirmation" || selectionReport?.kind === "incomplete") &&
    selectionReport.result?.operation === "replace" &&
    (selectionReport.result.selectionRequired === true || selectedManualSignature !== previewManualSignature)

  useEffect(() => {
    mountedRef.current = true
    return () => { mountedRef.current = false }
  }, [])

  const current = (version: number) => mountedRef.current && currentVersion.current === version && !planConflictRef.current
  const finishGeneration = async (version: number, preview: NonNullable<NonNullable<typeof feedback.notice>["report"]["result"]>) => {
    if (!current(version)) return
    try {
      if (!preview.snapshotToken) {
        feedback.present({kind: "error", title: "Предпросмотр устарел", description: "Не найден контрольный снимок расписания. Запустите проверку ещё раз.", warnings: []}, version)
        return
      }
      const result = await requestSchedule(false, getPlanId(), preview.snapshotToken,
        preview.operation === "replace" ? preview.preserveAppointmentIds ?? [] : undefined)
      if (!mountedRef.current) return
      if (result.unscheduledCount > 0) {
        feedback.presentIncomplete(result, version)
        return
      }
      notifyGenerationResult(result)
      feedback.clear()
      setSelectedManualAppointmentIds([])
      if (current(version)) router.push("/")
    } catch (error) {
      if (mountedRef.current) feedback.presentError(error, version, "save")
    }
  }

  const confirmGeneration = async () => {
    if (activeRef.current || isGenerating || !validPlans || !validProcedures || feedback.stale || manualSelectionDirty || feedback.notice?.report.kind !== "confirmation" || !current(courseVersion)) return
    const preview = feedback.notice.report.result
    if (!preview?.snapshotToken || preview.selectionRequired) {
      feedback.present({kind: "error", title: "Предпросмотр устарел", description: "Сформируйте новый предпросмотр перед применением изменений.", warnings: []})
      return
    }
    activeRef.current = true
    setIsGenerating(true)
    try {
      await finishGeneration(courseVersion, preview)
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
      await savePlanDraft(plans, selectedPatientNumber)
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

  const previewSchedule = async () => {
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
    let previewIdentityKey = courseIdentityKey
    try {
      try {
        if (!(await saveProcedureDrafts(savedProcedures))) {
          setSaveError(true)
          feedback.present({kind: "error", title: "Не удалось сохранить каталог", description: "Проверьте уведомления и повторите расчёт после сохранения каталога.", warnings: []})
          return
        }
        await planSaveQueue.current
        if (!current(courseVersion)) return
        previewIdentityKey = await savePlanDraft(plans, selectedPatientNumber)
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
      // Bind this preview to the UUIDs returned by the server-side plan save.
      const preview = await requestSchedule(true, getPlanId())
      if (!mountedRef.current) return
      setSelectedManualAppointmentIds(preview.preserveAppointmentIds ?? [])
      if (preview.unscheduledCount > 0) {
        feedback.presentIncomplete(preview, courseVersion, previewIdentityKey)
        return
      }
      if (!current(courseVersion)) {
        notify.constraint("Назначения изменились", "Проверьте курс и сформируйте новый предпросмотр.")
        return
      }
      if (!preview.snapshotToken) {
        feedback.present({kind: "error", title: "Не удалось проверить актуальность расписания", description: "Сервер не вернул контрольный снимок. Изменения не применены.", warnings: []}, courseVersion, previewIdentityKey)
        return
      }
      feedback.present(confirmationFeedback(preview), courseVersion, previewIdentityKey)
    } catch (error) {
      if (mountedRef.current) feedback.presentError(error, courseVersion, "preview")
    } finally {
      activeRef.current = false
      if (mountedRef.current) setIsGenerating(false)
    }
  }

  const changeManualSelection = (ids: string[]) => {
    setSelectedManualAppointmentIds([...new Set(ids)].sort())
  }

  const refreshManualPreview = async () => {
    const report = feedback.notice?.report
    if (!manualSelectionDirty || activeRef.current || isGenerating || feedback.stale ||
        !report || (report.kind !== "confirmation" && report.kind !== "incomplete") ||
        report.result?.operation !== "replace" ||
        !current(courseVersion)) return
    activeRef.current = true
    setIsGenerating(true)
    feedback.clear()
    try {
      const preview = await requestSchedule(true, getPlanId(), undefined, selectedManualAppointmentIds)
      if (!mountedRef.current) return
      if (preview.unscheduledCount > 0) {
        setSelectedManualAppointmentIds(preview.preserveAppointmentIds ?? selectedManualAppointmentIds)
        feedback.presentIncomplete(preview, courseVersion)
        feedback.setOpen(true)
        return
      }
      if (!current(courseVersion)) {
        notify.constraint("Назначения изменились", "Проверьте курс и сформируйте новый предпросмотр.")
        return
      }
      if (!preview.snapshotToken) {
        feedback.present({kind: "error", title: "Не удалось проверить актуальность расписания", description: "Сервер не вернул контрольный снимок. Изменения не применены.", warnings: []}, courseVersion)
        return
      }
      setSelectedManualAppointmentIds(preview.preserveAppointmentIds ?? selectedManualAppointmentIds)
      feedback.present(confirmationFeedback(preview), courseVersion)
      feedback.setOpen(true)
    } catch (error) {
      if (mountedRef.current) feedback.presentError(error, courseVersion, "preview")
    } finally {
      activeRef.current = false
      if (mountedRef.current) setIsGenerating(false)
    }
  }

  const submit = () => previewSchedule()

  return {flushPlanSaves, submit, feedback, confirmGeneration, selectedManualAppointmentIds, manualSelectionDirty, changeManualSelection, refreshManualPreview}
}
