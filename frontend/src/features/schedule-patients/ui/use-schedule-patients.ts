"use client"

import {useCallback, useEffect, useRef, useState} from "react"
import type {Procedure} from "@/entities/procedure"
import {BackendRequestError, sendBackendRequest} from "@/shared/api/backend-client"
import {notify} from "@/shared/lib/notifications"
import type {PatientPlan, SavedDayPlan, Severity} from "../model/types"
import {inclusiveDayCount} from "@/shared/lib/date-range"
import {useScheduleGeneration} from "./use-schedule-generation"
import {useProcedureCatalog} from "./use-procedure-catalog"
import {applyCatalogPrerequisites, getPatientPlanIssues, initialProcedureSessionCount, requiredRelaxingSessions} from "../model/patient-plan-rules"
import {shortPlanIssue} from "../model/generation-feedback"

const planContentKey = (plans: PatientPlan[], selectedPatientNumber: number | null) =>
    JSON.stringify({plans: plans.map((plan) => {const content = {...plan}; delete content.courseId; return content}), selectedPatientNumber})

const courseIdentityKey = (plans: PatientPlan[]) => JSON.stringify(
    plans.map(({patientNumber, courseId}) => [patientNumber, courseId ?? ""]),
)

export const useSchedulePatients = ({procedures, catalogRevision, initialPlan}: {procedures: Procedure[]; catalogRevision: number; initialPlan: SavedDayPlan}) => {
    const [plans, setPlans] = useState<PatientPlan[]>(initialPlan.plans)
    const planId = initialPlan.planId ?? ""
    const planIdRef = useRef(planId)
    const planName = "Рабочий план"
    const {procedureDrafts, procedureSaveError, procedureSaving, catalogConflict,
        validProcedures, updateProcedure, addProcedure, removeProcedure, flushProcedureSaves, retryProcedureSave, saveProcedureDrafts} = useProcedureCatalog(procedures, catalogRevision, plans, setPlans)
    const [selectedPatientNumber, setSelectedPatientNumber] = useState<number | null>(initialPlan.selectedPatientNumber)
    const [saveError, setSaveError] = useState(false)
    const [planConflict, setPlanConflict] = useState(false)
    const [isGenerating, setIsGenerating] = useState(false)
    const planRevision = useRef(initialPlan.revision)
    const lastSavedPlan = useRef(planContentKey(initialPlan.plans, initialPlan.selectedPatientNumber))
    const planSaveQueue = useRef(Promise.resolve())
    const planSaveTimer = useRef<number | null>(null)
    const planConflictRef = useRef(false)
    const planIssues = getPatientPlanIssues(plans, procedureDrafts)
    const planIssue = planIssues[0] ?? null
    const previousIssueRef = useRef(planIssue)

    useEffect(() => {
        const previousIssue = previousIssueRef.current
        previousIssueRef.current = planIssue
        if (!planIssue || planIssue === previousIssue || planIssue.includes("выберите корректные даты поступления и выезда")) return
        // Wait for rapid changes in number inputs to settle before notifying.
        const timer = window.setTimeout(() => notify.constraint("Проверьте назначения пациента", shortPlanIssue(planIssue)), 650)
        return () => window.clearTimeout(timer)
    }, [planIssue])

    const savePlanDraft = useCallback(async (draftPlans: PatientPlan[], draftSelectedPatientNumber: number | null): Promise<string> => {
        const contentKey = planContentKey(draftPlans, draftSelectedPatientNumber)
        if (contentKey === lastSavedPlan.current || planConflictRef.current) return courseIdentityKey(draftPlans)
        if (!planIdRef.current) throw new Error("The active treatment workspace ID is missing")
        const saved = await sendBackendRequest<SavedDayPlan>("/v1/day-plans/active", "PUT", {
            revision: planRevision.current,
            selectedPatientNumber: draftSelectedPatientNumber,
            plans: draftPlans,
        })
        if (!saved) throw new Error("Backend returned an empty saved treatment plan")
        planRevision.current = saved.revision
        const courseIds = new Map(saved.plans.map((plan) => [plan.patientNumber, plan.courseId]))
        const savedPlans = draftPlans.map((plan) => {
            const courseId = courseIds.get(plan.patientNumber) ?? plan.courseId
            return courseId && courseId !== plan.courseId ? {...plan, courseId} : plan
        })
        setPlans((current) => current.map((plan) => {
            const savedPlan = savedPlans.find((candidate) => candidate.patientNumber === plan.patientNumber)
            return savedPlan && savedPlan.courseId !== plan.courseId ? {...plan, courseId: savedPlan.courseId} : plan
        }))
        lastSavedPlan.current = contentKey
        return courseIdentityKey(savedPlans)
    }, [])

    useEffect(() => {
        if (planContentKey(plans, selectedPatientNumber) === lastSavedPlan.current || planConflictRef.current || planIssue) return
        planSaveTimer.current = window.setTimeout(() => {
            planSaveTimer.current = null
            planSaveQueue.current = planSaveQueue.current.then(async () => {
                if (planConflictRef.current) return
                try {
                    await savePlanDraft(plans, selectedPatientNumber)
                    setSaveError(false)
                } catch (error) {
                    setSaveError(true)
                    if (error instanceof BackendRequestError && error.status === 409) {
                        planConflictRef.current = true
                        setPlanConflict(true)
                        notify.error("Данные изменились в другом окне", "Автосохранение остановлено, чтобы не потерять изменения. Обновите страницу.")
                    }
                }
            })
        }, 300)
        return () => {
            if (planSaveTimer.current !== null) window.clearTimeout(planSaveTimer.current)
        }
    }, [plans, selectedPatientNumber, savePlanDraft, planIssue])

    const addPatient = () => {
        const patientNumber = Math.max(0, ...plans.map((item) => item.patientNumber)) + 1
        setSelectedPatientNumber(patientNumber)
        setPlans((all) => [...all, {patientNumber, severity: "medium", arrivalDate: "", departureDate: "", stayDays: 0, procedureIds: [], procedureCounts: {}, procedurePrerequisites: {}}])
    }
    const removePatient = (patientNumber: number) => {
        const remaining = plans.filter((plan) => plan.patientNumber !== patientNumber)
        setPlans(remaining)
        if (selectedPatientNumber === patientNumber) setSelectedPatientNumber(remaining[0]?.patientNumber ?? null)
    }
    const changeSeverity = (patientNumber: number, severity: Severity) =>
        setPlans((all) => all.map((plan) => plan.patientNumber === patientNumber
            ? applyCatalogPrerequisites({...plan, severity, procedurePrerequisiteOverrides: severity === "high" ? plan.procedurePrerequisiteOverrides : {}}, procedureDrafts)
            : plan))
    const changeTreatmentRange = (patientNumber: number, arrivalDate: string, departureDate: string) => {
        const stayDays = inclusiveDayCount(arrivalDate, departureDate)
        if (!Number.isInteger(stayDays) || stayDays < 1 || stayDays > 365) return
        setPlans((all) => all.map((plan) => {
            if (plan.patientNumber !== patientNumber) return plan
            // Changing dates must not silently replace explicitly assigned
            // sessions with new catalog defaults.
            return applyCatalogPrerequisites({...plan, arrivalDate, departureDate, stayDays}, procedureDrafts)
        }))
    }
    const changeProcedureCount = (patientNumber: number, procedureId: string, count: number) => {
        if (!Number.isInteger(count) || count < 1 || count > 365) return
        setPlans((all) => all.map((plan) => {
            if (plan.patientNumber !== patientNumber || count < (requiredRelaxingSessions(plan)[procedureId] ?? 0)) return plan
            return applyCatalogPrerequisites({...plan, procedureCounts: {...plan.procedureCounts, [procedureId]: count}}, procedureDrafts)
        }))
    }
    const changeProcedurePrerequisite = (patientNumber: number, procedureId: string, prerequisiteId: string | string[] | null) => {
        setPlans((all) => all.map((plan) => {
            if (plan.patientNumber !== patientNumber) return plan
            const procedurePrerequisites = {...plan.procedurePrerequisites}
            const procedurePrerequisiteOverrides = {...plan.procedurePrerequisiteOverrides}
            const procedurePrerequisiteAlternatives = {...plan.procedurePrerequisiteAlternatives}
            delete procedurePrerequisites[procedureId]
            delete procedurePrerequisiteAlternatives[procedureId]
            if (prerequisiteId === "catalog") {
                delete procedurePrerequisiteOverrides[procedureId]
            } else if (Array.isArray(prerequisiteId)) {
                delete procedurePrerequisiteOverrides[procedureId]
                procedurePrerequisiteAlternatives[procedureId] = prerequisiteId
            } else {
                procedurePrerequisiteOverrides[procedureId] = prerequisiteId
            }
            return applyCatalogPrerequisites({...plan, procedurePrerequisites, procedurePrerequisiteOverrides, procedurePrerequisiteAlternatives}, procedureDrafts)
        }))
    }
    const toggleProcedure = (procedureId: string, checked: boolean) => {
        const selectedPlan = plans.find(plan => plan.patientNumber === selectedPatientNumber)
        if (!checked && selectedPlan && Object.values(selectedPlan.procedurePrerequisiteAlternatives ?? {}).some(ids => ids.includes(procedureId))) {
            notify.warning("Процедура входит в альтернативную подготовку", "Сначала измените список допустимых расслабляющих процедур у связанного назначения.")
            return
        }
        setPlans((all) => all.map((plan) => {
        if (plan.patientNumber !== selectedPatientNumber) return plan
        const procedureIds = checked ? [...plan.procedureIds, procedureId] : plan.procedureIds.filter((id) => id !== procedureId)
        const procedureCounts = {...plan.procedureCounts}
        const removedLinkedTargets = !checked ? Object.entries(plan.procedurePrerequisites ?? {})
            .filter(([, prerequisiteId]) => prerequisiteId === procedureId)
            .map(([targetId]) => targetId) : []
        const procedurePrerequisites = Object.fromEntries(Object.entries(plan.procedurePrerequisites ?? {}).filter(([targetId, prerequisiteId]) => checked || targetId !== procedureId && prerequisiteId !== procedureId))
        const procedurePrerequisiteOverrides = {...plan.procedurePrerequisiteOverrides}
        const procedurePrerequisiteAlternatives = {...plan.procedurePrerequisiteAlternatives}
        if (!checked) {
            delete procedurePrerequisiteOverrides[procedureId]
            delete procedurePrerequisiteAlternatives[procedureId]
            for (const targetId of removedLinkedTargets) procedurePrerequisiteOverrides[targetId] = null
        }
        if (checked) {
            const procedure = procedureDrafts.find((item) => item.id === procedureId)
            procedureCounts[procedureId] = initialProcedureSessionCount(procedure, plan.stayDays)
        } else delete procedureCounts[procedureId]
        return applyCatalogPrerequisites({...plan, procedureIds, procedureCounts, procedurePrerequisites, procedurePrerequisiteOverrides, procedurePrerequisiteAlternatives}, procedureDrafts)
        }))
    }
    const validPlans = planIssue === null
    const {flushPlanSaves, submit, feedback, confirmGeneration, selectedManualAppointmentIds, manualSelectionDirty, changeManualSelection, refreshManualPreview} = useScheduleGeneration({
        plans, procedureDrafts, saveProcedureDrafts, selectedPatientNumber, getPlanId: () => planIdRef.current,
        validProcedures, validPlans, planIssue, isGenerating, setIsGenerating, setSaveError,
        planConflictRef, setPlanConflict,
        planSaveQueue, planSaveTimerRef: planSaveTimer, savePlanDraft,
    })

    return {plans, planId, planName, procedureDrafts, selectedPatientNumber, setSelectedPatientNumber, saveError: saveError || procedureSaveError, procedureSaveError, procedureSaving, catalogConflict, retryProcedureSave, planIssue, planIssues, planConflict, isGenerating, addPatient, removePatient, changeSeverity, changeTreatmentRange, changeProcedureCount, changeProcedurePrerequisite, toggleProcedure, updateProcedure, addProcedure, removeProcedure, validProcedures, validPlans, flushProcedureSaves, flushPlanSaves, submit, feedback, confirmGeneration, selectedManualAppointmentIds, manualSelectionDirty, changeManualSelection, refreshManualPreview}
}
