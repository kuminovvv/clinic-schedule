import {useState, type FormEvent} from "react"
import type {AppointmentColor} from "@/entities/appointment"
import {BackendRequestError} from "@/shared/api/backend-client"
import {explainApiError} from "@/shared/api/error-messages"
import {courseOptionKey, courseTitle, endAfterProcedure, getDefaultEndAt} from "./appointment-dialog-helpers"
import {validateAppointmentDialog} from "./appointment-dialog-validation"
import {isConfirmedAdditionalCourse, isOutsideCoursePeriod} from "./appointment-dialog-course-session"
import type {AppointmentDialogProps, PatientCourseOption} from "./appointment-dialog-types"

export const useAppointmentDialogForm = (props: AppointmentDialogProps) => {
    const {
        open, appointment, copyFrom, appointments, procedures, patientCourses,
        patientNumbers, timeStepMinutes, workWeek, initialStartAt, initialEndAt,
        initialEntryMode = "event", initialIsAdditional = false,
        initialRoom, initialProcedureId, initialPatientNumber, initialCourseKey, initialCourseIdentity,
        initialPlanId, requireExplicitCourseSelection = false, onClose, onSave,
        onAddCourseSession, patientCoursesLoading = false, patientCoursesError = false,
    } = props
    const template = appointment ?? copyFrom
    const defaultEndAt = getDefaultEndAt(initialStartAt, initialEndAt, timeStepMinutes)
    const [title, setTitle] = useState(template?.title ?? "")
    const [date, setDate] = useState(appointment?.startAt.slice(0, 10) ?? initialStartAt.slice(0, 10))
    const [startTime, setStartTime] = useState(appointment?.startAt.slice(11, 16) ?? initialStartAt.slice(11, 16))
    const [endDate, setEndDate] = useState(appointment?.endAt.slice(0, 10) ?? defaultEndAt.slice(0, 10))
    const [endTime, setEndTime] = useState(appointment?.endAt.slice(11, 16) ?? defaultEndAt.slice(11, 16))
    const [description, setDescription] = useState(template?.description ?? "")
    const [room, setRoom] = useState(template?.room ?? initialRoom ?? "")
    const [patientNumber, setPatientNumber] = useState<number | undefined>(template?.patientNumber ?? initialPatientNumber)
    const [color, setColor] = useState<AppointmentColor>(template?.color ?? (initialEntryMode === "course-session" ? "teal" : "blue"))
    const [error, setError] = useState("")
    const [entryMode, setEntryMode] = useState<"event" | "course-session">(initialEntryMode)
    const [selectedCourseKey, setSelectedCourseKey] = useState("")
    const [selectedProcedureId, setSelectedProcedureId] = useState("")
    const [savingCourseSession, setSavingCourseSession] = useState(false)
    const [previousSource, setPreviousSource] = useState({appointment, copyFrom, initialCourseKey, initialCourseIdentity, initialPlanId, initialProcedureId, requireExplicitCourseSelection, initialEndAt, initialEntryMode, initialIsAdditional, initialPatientNumber, initialStartAt, initialRoom, open, timeStepMinutes})

    if (previousSource.appointment !== appointment || previousSource.copyFrom !== copyFrom || previousSource.initialEndAt !== initialEndAt ||
        previousSource.initialPatientNumber !== initialPatientNumber || previousSource.initialStartAt !== initialStartAt || previousSource.open !== open ||
        previousSource.timeStepMinutes !== timeStepMinutes || previousSource.initialRoom !== initialRoom || previousSource.initialProcedureId !== initialProcedureId || previousSource.initialCourseKey !== initialCourseKey ||
        previousSource.initialPlanId !== initialPlanId || previousSource.initialEntryMode !== initialEntryMode || previousSource.initialIsAdditional !== initialIsAdditional || previousSource.requireExplicitCourseSelection !== requireExplicitCourseSelection ||
        previousSource.initialCourseIdentity?.courseId !== initialCourseIdentity?.courseId || previousSource.initialCourseIdentity?.planId !== initialCourseIdentity?.planId ||
        previousSource.initialCourseIdentity?.planDate !== initialCourseIdentity?.planDate) {
        setPreviousSource({appointment, copyFrom, initialCourseKey, initialCourseIdentity, initialPlanId, initialProcedureId, requireExplicitCourseSelection, initialEndAt, initialEntryMode, initialIsAdditional, initialPatientNumber, initialStartAt, initialRoom, open, timeStepMinutes})
        if (open) {
            setTitle(template?.title ?? "")
            setDate(appointment?.startAt.slice(0, 10) ?? initialStartAt.slice(0, 10))
            setStartTime(appointment?.startAt.slice(11, 16) ?? initialStartAt.slice(11, 16))
            setEndDate(appointment?.endAt.slice(0, 10) ?? defaultEndAt.slice(0, 10))
            setEndTime(appointment?.endAt.slice(11, 16) ?? defaultEndAt.slice(11, 16))
            setDescription(template?.description ?? "")
            setRoom(template?.room ?? initialRoom ?? "")
            setPatientNumber(template?.patientNumber ?? initialPatientNumber)
            setColor(template?.color ?? (initialEntryMode === "course-session" ? "teal" : "blue"))
            setEntryMode(initialEntryMode)
            setSelectedCourseKey(initialCourseKey ?? "")
            setSelectedProcedureId("")
            setSavingCourseSession(false)
            setError("")
        }
    }

    const handleClose = () => {
        if (savingCourseSession) return
        onClose()
    }
    const initialDurationMinutes = initialEndAt
        ? Math.round((new Date(initialEndAt).getTime() - new Date(initialStartAt).getTime()) / 60_000)
        : 0

    const resolveCourseSelection = () => {
        const preferredPatientNumber = patientNumber ?? initialPatientNumber
        const requestedCourse = initialCourseIdentity
            ? patientCourses.find(item => item.courseId === initialCourseIdentity.courseId && (!initialCourseIdentity.planId || item.planId === initialCourseIdentity.planId))
            : initialCourseKey ? patientCourses.find(item => courseOptionKey(item) === initialCourseKey) : undefined
        const hasRequestedCourseIdentity = Boolean(initialCourseIdentity || initialCourseKey)
        const requestedCourseMissing = hasRequestedCourseIdentity && !requestedCourse
        const matchingCourses = patientCourses.filter(item =>
            (preferredPatientNumber == null || item.patientNumber === preferredPatientNumber) &&
            (!initialPlanId || item.planId === initialPlanId) && item.arrivalDate <= date && item.departureDate >= date,
        )
        const course = requestedCourse ?? (!requestedCourseMissing && !requireExplicitCourseSelection && matchingCourses.length === 1 ? matchingCourses[0] : undefined)
        const errorMessage = course ? ""
            : patientCoursesError ? "Не удалось загрузить курсы пациентов. Повторите загрузку списка."
                : requestedCourseMissing ? "Выбранный курс больше недоступен. Обновите список и выберите курс вручную."
                    : requireExplicitCourseSelection ? "Для этой записи курс не определён однозначно. Выберите нужный курс вручную."
                        : matchingCourses.length > 1 ? "Для этого пациента найдено несколько курсов. Выберите нужный курс в списке."
                            : "Выберите курс, в период лечения которого добавляется сеанс."
        return {course, errorMessage}
    }

    const {course: suggestedCourse, errorMessage: courseSelectionError} = resolveCourseSelection()
    const initialCourseSelectionKey = initialCourseIdentity
        ? suggestedCourse ? courseOptionKey(suggestedCourse) : ""
        : suggestedCourse ? courseOptionKey(suggestedCourse) : initialCourseKey ?? ""
    const hasManualCourseSelection = Boolean(selectedCourseKey && selectedCourseKey !== (initialCourseKey ?? ""))
    const effectiveSelectedCourseKey = hasManualCourseSelection ? selectedCourseKey : initialCourseSelectionKey || selectedCourseKey
    const selectedCourse = patientCourses.find(course => courseOptionKey(course) === effectiveSelectedCourseKey)
    const allowAdditionalOutsideCourse = isConfirmedAdditionalCourse(initialIsAdditional, initialCourseIdentity, selectedCourse)
    const isAdditionalSession = allowAdditionalOutsideCourse && isOutsideCoursePeriod(date, selectedCourse)
    const normalizeRoom = (value: string | undefined) => value?.trim().toLocaleLowerCase("ru") ?? ""
    const durationMatches = procedures.filter(procedure => procedure.durationMinutes + procedure.preparationMinutes === initialDurationMinutes)
    const initialRoomKey = normalizeRoom(initialRoom)
    const exactRoomMatches = initialRoomKey
        ? durationMatches.filter(procedure => normalizeRoom(procedure.room) === initialRoomKey)
        : []
    const matchingInitialProcedures = exactRoomMatches.length
        ? exactRoomMatches
        : durationMatches.filter(procedure => !normalizeRoom(procedure.room))
    const inferredInitialProcedureId = matchingInitialProcedures.length === 1
        ? matchingInitialProcedures[0].id
        : ""
    const explicitInitialProcedureId = initialProcedureId && procedures.some(procedure => procedure.id === initialProcedureId)
        ? initialProcedureId
        : ""
    const resolvedInitialProcedureId = initialEntryMode === "course-session"
        ? initialProcedureId ? explicitInitialProcedureId : inferredInitialProcedureId
        : ""
    const effectiveSelectedProcedureId = selectedProcedureId || resolvedInitialProcedureId
    const selectedProcedure = procedures.find(procedure => procedure.id === effectiveSelectedProcedureId)
    const effectivePatientNumber = entryMode === "course-session" ? selectedCourse?.patientNumber : patientNumber
    const effectiveTitle = title || (entryMode === "course-session" && selectedCourse && selectedProcedure ? courseTitle(selectedCourse, selectedProcedure) : "")
    const effectiveDescription = description || (entryMode === "course-session" && selectedCourse && selectedProcedure
        ? `Дополнительный сеанс · ${selectedProcedure.durationMinutes} мин${selectedProcedure.preparationMinutes ? ` + ${selectedProcedure.preparationMinutes} мин подготовка` : ""}`
        : "")
    const displayedError = error || (entryMode === "course-session" && !selectedCourse && !patientCoursesLoading ? courseSelectionError : "")

    const applyProcedureDefaults = (course: PatientCourseOption, procedure: (typeof procedures)[number]) => {
        setTitle(courseTitle(course, procedure))
        setDescription(`Дополнительный сеанс · ${procedure.durationMinutes} мин${procedure.preparationMinutes ? ` + ${procedure.preparationMinutes} мин подготовка` : ""}`)
        setRoom(procedure.room?.trim() ? procedure.room : room)
        setColor("teal")
        const end = endAfterProcedure(date, startTime, procedure)
        setEndDate(end.slice(0, 10))
        setEndTime(end.slice(11, 16))
    }

    const handleEntryModeChange = (nextMode: "event" | "course-session") => {
        setEntryMode(nextMode)
        setError("")
        if (nextMode !== "course-session") {
            if (selectedCourse) setPatientNumber(selectedCourse.patientNumber)
            return
        }
        const {course, errorMessage} = resolveCourseSelection()
        const procedure = selectedProcedure ?? procedures[0]
        if (course) setSelectedCourseKey(courseOptionKey(course))
        else setSelectedCourseKey("")
        if (!selectedProcedure && procedure) setSelectedProcedureId(procedure.id)
        setError(errorMessage)
        if (course && procedure) applyProcedureDefaults(course, procedure)
    }

    const handleCourseChange = (key: string | null) => {
        if (!key) return
        setSelectedCourseKey(key)
        const course = patientCourses.find(item => courseOptionKey(item) === key)
        if (course && selectedProcedure) applyProcedureDefaults(course, selectedProcedure)
        setError("")
    }
    const handleProcedureChange = (procedureId: string | null) => {
        if (!procedureId) return
        setSelectedProcedureId(procedureId)
        const procedure = procedures.find(item => item.id === procedureId)
        if (selectedCourse && procedure) applyProcedureDefaults(selectedCourse, procedure)
        setError("")
    }
    const handleDateChange = (nextDate: string) => {
        setDate(nextDate)
        if (entryMode === "course-session" && selectedProcedure) {
            const end = endAfterProcedure(nextDate, startTime, selectedProcedure)
            setEndDate(end.slice(0, 10))
            setEndTime(end.slice(11, 16))
        } else if (endDate === date || endDate < nextDate) setEndDate(nextDate)
    }
    const handleStartTimeChange = (nextTime: string) => {
        setStartTime(nextTime)
        if (entryMode === "course-session" && selectedProcedure) {
            const end = endAfterProcedure(date, nextTime, selectedProcedure)
            setEndDate(end.slice(0, 10))
            setEndTime(end.slice(11, 16))
        }
    }

    const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
        event.preventDefault()
        const validationError = validateAppointmentDialog({
            entryMode, selectedCourse, selectedProcedure, procedures, date, startTime, endDate, endTime,
            title: effectiveTitle, room, effectivePatientNumber, appointment, template, appointments, workWeek, timeStepMinutes,
            allowAdditionalOutsideCourse, additionalProcedureAllowed: selectedCourse?.procedureIds === undefined || selectedCourse.procedureIds.includes(selectedProcedure?.id ?? ""),
            isAdditional: isAdditionalSession,
        })
        if (validationError) {
            setError(validationError)
            return
        }
        if (entryMode === "course-session" && selectedCourse && selectedProcedure) {
            setSavingCourseSession(true)
            setError("")
            try {
                await onAddCourseSession({
                    planId: selectedCourse.planId,
                    courseId: selectedCourse.courseId,
                    patientNumber: selectedCourse.patientNumber,
                    procedureId: selectedProcedure.id,
                    title: effectiveTitle.trim(),
                    startAt: `${date}T${startTime}`,
                    endAt: `${endDate}T${endTime}`,
                    description: effectiveDescription.trim(),
                    color,
                    room: room.trim(),
                    isAdditional: isAdditionalSession,
                })
                setSavingCourseSession(false)
                onClose()
            } catch (saveError) {
                const notice = saveError instanceof BackendRequestError
                    ? explainApiError({status: saveError.status, reason: saveError.reason, path: saveError.path, method: "POST"})
                    : explainApiError({path: "/v1/course-sessions", method: "POST"})
                setError(`${notice.title}. ${notice.description}`)
                setSavingCourseSession(false)
            }
            return
        }
        handleClose()
        onSave({
            title: effectiveTitle.trim(),
            startAt: `${date}T${startTime}`,
            endAt: `${endDate}T${endTime}`,
            description: effectiveDescription.trim(),
            color,
            room: room.trim(),
            patientNumber,
            status: "scheduled",
        }, appointment?.id)
    }

    const availablePatientNumbers = [...new Set([...patientNumbers, ...(patientNumber == null ? [] : [patientNumber])])]
        .sort((first, second) => first - second)

    return {
        title: effectiveTitle, setTitle, date, startTime, endDate, setEndDate, endTime, setEndTime,
        description: effectiveDescription, setDescription, room, setRoom, patientNumber, setPatientNumber, color, setColor,
        error: displayedError, entryMode, selectedCourseKey: effectiveSelectedCourseKey, selectedProcedureId: effectiveSelectedProcedureId, savingCourseSession,
        selectedCourse, selectedProcedure, availablePatientNumbers, isAdditionalSession,
        handleClose, handleSubmit, handleEntryModeChange, handleCourseChange,
        handleProcedureChange, handleDateChange, handleStartTimeChange,
    }
}
