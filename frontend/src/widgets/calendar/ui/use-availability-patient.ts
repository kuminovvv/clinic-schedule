import {useEffect, useState} from "react"
import type {Appointment} from "@/entities/appointment"
import type {PatientCourseIdentity, PatientCourseOption} from "@/features/manage-appointment/ui/appointment-dialog"
import {requestBackend} from "@/shared/api/backend-client"

export type AvailabilityPatientContext = {
    courseKey?: string
    courseIdentity?: PatientCourseIdentity
    planId?: string
    planDate?: string
    arrivalDate?: string
    departureDate?: string
    isAdditional?: boolean
    requireExplicitCourseSelection?: boolean
}

type PatientAbsence = {courseId: string; from: string; to: string}
type AbsenceState = {key: string; absences: PatientAbsence[]; error: boolean}
type UseAvailabilityPatientProps = {
    open: boolean
    patientNumber?: number
    initialPatientNumber?: number
    patientCourses: PatientCourseOption[]
    patientCoursesLoading: boolean
    patientCoursesError: boolean
    initialCourseKey?: string
    initialCourseIdentity?: PatientCourseIdentity
    initialPlanId?: string
    initialPlanDate?: string
    requireExplicitCourseSelection?: boolean
    source?: Appointment
}

const courseKey = (course: PatientCourseOption) => `${course.planId}:${course.courseId}`

export const useAvailabilityPatient = (props: UseAvailabilityPatientProps) => {
    const {
        open, patientNumber, initialPatientNumber, patientCourses, patientCoursesLoading,
        patientCoursesError, initialCourseKey, initialCourseIdentity, initialPlanId,
        initialPlanDate, requireExplicitCourseSelection = false, source,
    } = props
    const [manualSelection, setManualSelection] = useState<{patientNumber: number; key: string} | null>(null)
    const [absenceAttempt, setAbsenceAttempt] = useState(0)
    const [absenceState, setAbsenceState] = useState<AbsenceState | null>(null)
    const usesInitialContext = !source && patientNumber != null && patientNumber === initialPatientNumber
    const options = patientNumber == null ? [] : patientCourses.filter(course => course.patientNumber === patientNumber)
    const hasRequestedIdentity = Boolean(usesInitialContext && (initialCourseIdentity?.courseId || initialCourseKey || initialPlanId))
    const requestedCourse = usesInitialContext
        ? initialCourseIdentity
            ? options.find(course => course.courseId === initialCourseIdentity.courseId && (!initialCourseIdentity.planId || course.planId === initialCourseIdentity.planId))
            : initialCourseKey
                ? options.find(course => courseKey(course) === initialCourseKey)
                : initialPlanId
                    ? options.find(course => course.planId === initialPlanId)
                    : undefined
        : undefined
    const manualChoice = manualSelection?.patientNumber === patientNumber ? manualSelection : null
    const manuallySelectedCourse = manualChoice?.key ? options.find(course => courseKey(course) === manualChoice.key) : undefined
    const sourceCourse = source?.sourceCourseId
        ? patientCourses.find(course => course.courseId === source.sourceCourseId && (!source.sourcePlanId || course.planId === source.sourcePlanId))
        : source?.sourcePlanId && patientNumber != null
            ? options.find(course => course.planId === source.sourcePlanId)
            : undefined
    const staleSourceCourse = Boolean(source?.sourceCourseId && !patientCoursesLoading && !patientCoursesError && !sourceCourse)
    const staleRequestedCourse = hasRequestedIdentity && !requestedCourse && !manualChoice
    const selectedCourse = source ? sourceCourse : manualChoice ? manuallySelectedCourse : requestedCourse ??
        (!requireExplicitCourseSelection && !hasRequestedIdentity && options.length === 1 ? options[0] : undefined)
    const selectedCourseKey = selectedCourse ? courseKey(selectedCourse) : ""
    const absenceKey = selectedCourse ? `${selectedCourse.planId}:${selectedCourse.courseId}:${selectedCourse.patientNumber}` : ""
    const selectedPlanId = selectedCourse?.planId
    const selectedCourseId = selectedCourse?.courseId
    const selectedPatientNumber = selectedCourse?.patientNumber

    useEffect(() => {
        if (!open || !selectedPlanId || !selectedCourseId || selectedPatientNumber == null) return
        let active = true
        const key = `${selectedPlanId}:${selectedCourseId}:${selectedPatientNumber}`
        void requestBackend<PatientAbsence[] | {absences: PatientAbsence[]}>(
            `/v1/patient-absences?planId=${encodeURIComponent(selectedPlanId)}&patientNumber=${selectedPatientNumber}`,
            "GET", undefined, {notifyOnError: false},
        ).then(result => {
            if (!result) throw new Error("Empty patient absence response")
            const absences = Array.isArray(result) ? result : result.absences ?? []
            if (active) setAbsenceState({key, absences, error: false})
        }).catch(() => {
            if (active) setAbsenceState({key, absences: [], error: true})
        })
        return () => {active = false}
    }, [open, selectedPlanId, selectedCourseId, selectedPatientNumber, absenceAttempt])

    const absenceLoading = Boolean(open && selectedCourse && absenceState?.key !== absenceKey)
    const absenceError = Boolean(selectedCourse && absenceState?.key === absenceKey && absenceState.error)
    const absences = absenceState?.key === absenceKey ? absenceState.absences : []
    const blockedMessage = source?.sourceCourseId && patientCoursesLoading ? "Загружаем курс записи…"
        : source?.sourceCourseId && patientCoursesError ? "Не удалось загрузить курс записи. Повторите загрузку."
            : staleSourceCourse ? "Курс этой записи больше не активен. Перенос недоступен."
                : !patientNumber || source && !selectedCourse ? ""
        : patientCoursesLoading ? "Загружаем курсы пациента…"
            : patientCoursesError ? "Не удалось загрузить курсы пациента. Повторите загрузку."
                : staleRequestedCourse ? "Выбранный курс больше не активен. Выберите актуальный курс пациента."
                    : !selectedCourse && options.length > 1 ? "У пациента несколько курсов. Выберите курс, чтобы учесть его расписание."
                        : !selectedCourse && options.length === 1 ? "Выберите курс пациента, чтобы проверить его расписание."
                            : !selectedCourse ? "У пациента нет активного курса. Выберите курс или выполните поиск общей записи."
                                : absenceLoading ? "Проверяем отсутствия пациента…"
                                    : absenceError ? "Не удалось загрузить отсутствия пациента. Повторите проверку."
                                        : ""
    const isBlocked = Boolean(source?.sourceCourseId && (patientCoursesLoading || patientCoursesError || staleSourceCourse)) ||
        Boolean(patientNumber && !source && (patientCoursesLoading || patientCoursesError || !selectedCourse)) || absenceLoading || absenceError
    const context: AvailabilityPatientContext = selectedCourse ? {
        courseKey: courseKey(selectedCourse),
        courseIdentity: {courseId: selectedCourse.courseId, planId: selectedCourse.planId, planDate: selectedCourse.planDate},
        planId: selectedCourse.planId,
        planDate: selectedCourse.planDate,
        arrivalDate: selectedCourse.arrivalDate,
        departureDate: selectedCourse.departureDate,
    } : source ? {
        courseIdentity: source.sourceCourseId ? {courseId: source.sourceCourseId, planId: source.sourcePlanId, planDate: source.sourcePlanDate} : undefined,
        planId: source.sourcePlanId,
        planDate: source.sourcePlanDate,
    } : usesInitialContext ? {
        courseKey: initialCourseKey,
        courseIdentity: initialCourseIdentity,
        planId: initialPlanId,
        planDate: initialPlanDate,
        requireExplicitCourseSelection,
    } : {}

    const isOutsideCourse = (date: string) => Boolean(selectedCourse && (date < selectedCourse.arrivalDate || date > selectedCourse.departureDate))
    const isDateAllowed = (date: string, allowOutsideCourse = false) => {
        if (!selectedCourse) return true
        if (!allowOutsideCourse && isOutsideCourse(date)) return false
        return !absences.some(absence => absence.courseId === selectedCourse.courseId && absence.from <= date && absence.to >= date)
    }

    return {
        options,
        selectedCourse,
        selectedCourseKey,
        selectCourse: (key: string) => patientNumber != null && setManualSelection({patientNumber, key}),
        context,
        blockedMessage,
        isBlocked,
        isDateAllowed,
        isOutsideCourse,
        absenceError,
        retryAbsences: () => setAbsenceAttempt(value => value + 1),
    }
}
