import type {Appointment} from "@/entities/appointment"
import {getCourseSessionRuleError, sameAppointmentScope} from "@/entities/appointment"
import type {Procedure} from "@/entities/procedure"
import {canScheduleAt, clockMinutes, workDayForDate, type TimeStepMinutes, type WorkDay} from "@/entities/calendar-settings"
import {isAlignedToWorkDay} from "@/shared/lib/calendar-default-start"
import type {PatientCourseOption} from "./appointment-dialog-types"

type ValidateAppointmentDialogProps = {
    entryMode: "event" | "course-session"
    selectedCourse?: PatientCourseOption
    selectedProcedure?: Procedure
    procedures: Procedure[]
    date: string
    startTime: string
    endDate: string
    endTime: string
    title: string
    room: string
    effectivePatientNumber?: number
    appointment?: Appointment
    template?: Appointment
    appointments: Appointment[]
    workWeek: WorkDay[]
    timeStepMinutes: TimeStepMinutes
    allowAdditionalOutsideCourse?: boolean
    additionalProcedureAllowed?: boolean
    isAdditional?: boolean
}

export const validateAppointmentDialog = (props: ValidateAppointmentDialogProps): string | null => {
    const {
        entryMode, selectedCourse, selectedProcedure, procedures, date, startTime, endDate, endTime,
        title, room, effectivePatientNumber, appointment, template, appointments,
        workWeek, timeStepMinutes, allowAdditionalOutsideCourse = false, additionalProcedureAllowed = true, isAdditional = false,
    } = props
    if (entryMode === "course-session" && !selectedCourse) return "Выберите курс пациента."
    if (entryMode === "course-session" && !selectedProcedure) return "Выберите процедуру из каталога."
    if (entryMode === "course-session" && selectedCourse && (date < selectedCourse.arrivalDate || date > selectedCourse.departureDate) && !allowAdditionalOutsideCourse) {
        return `Дата сеанса должна попадать в период лечения ${selectedCourse.arrivalDate.split("-").reverse().join(".")} — ${selectedCourse.departureDate.split("-").reverse().join(".")}.`
    }
    if (entryMode === "course-session" && selectedCourse && (date < selectedCourse.arrivalDate || date > selectedCourse.departureDate) && allowAdditionalOutsideCourse && !additionalProcedureAllowed) return "Для дополнительного сеанса за пределами курса выберите процедуру, уже включённую в курс."
    if (new Date(`${endDate}T${endTime}`) <= new Date(`${date}T${startTime}`)) return "Время окончания должно быть позже времени начала."
    if (entryMode === "course-session" && selectedCourse && selectedProcedure) {
        const courseRuleError = getCourseSessionRuleError({
            appointments,
            scope: {
                patientNumber: selectedCourse.patientNumber,
                sourceCourseId: selectedCourse.courseId,
                sourcePlanId: selectedCourse.planId,
                sourcePlanDate: selectedCourse.planDate,
                severity: selectedCourse.severity,
                stayDays: selectedCourse.stayDays,
                procedureIds: selectedCourse.procedureIds,
                procedureCounts: selectedCourse.procedureCounts,
                procedurePrerequisites: selectedCourse.procedurePrerequisites,
                procedurePrerequisiteOverrides: selectedCourse.procedurePrerequisiteOverrides,
                procedurePrerequisiteAlternatives: selectedCourse.procedurePrerequisiteAlternatives,
            },
            procedure: selectedProcedure,
            procedures,
            startAt: `${date}T${startTime}`,
            endAt: `${endDate}T${endTime}`,
            isAdditional,
            excludeAppointmentId: appointment?.id,
        })
        if (courseRuleError) return courseRuleError
    }

    const startMinutes = Number(startTime.slice(0, 2)) * 60 + Number(startTime.slice(3, 5))
    const endMinutes = Number(endTime.slice(0, 2)) * 60 + Number(endTime.slice(3, 5))
    const workDay = workDayForDate(workWeek, new Date(`${date}T00:00:00`))
    const workStartMinutes = workDay ? clockMinutes(workDay.start) : Number.NaN
    const startTimeChanged = !appointment || appointment.startAt.slice(0, 16) !== `${date}T${startTime}`
    const endTimeChanged = !appointment || appointment.endAt.slice(0, 16) !== `${endDate}T${endTime}`
    if (workDay && ((startTimeChanged && !isAlignedToWorkDay(startMinutes, workStartMinutes, timeStepMinutes)) ||
        (entryMode !== "course-session" && endTimeChanged && !isAlignedToWorkDay(endMinutes, workStartMinutes, timeStepMinutes)))) {
        return "Выберите время, кратное шагу прилипания из настроек календаря."
    }
    if (!canScheduleAt(workWeek, new Date(`${date}T${startTime}`), new Date(`${endDate}T${endTime}`))) {
        return "Выберите рабочий день и время без перерывов. График можно изменить в настройках календаря."
    }

    const start = new Date(`${date}T${startTime}`)
    const end = new Date(`${endDate}T${endTime}`)
    const hasConflict = appointments.some((item) => {
        if (item.id === appointment?.id || item.status === "cancelled") return false
        const selectedScope = entryMode === "course-session" && selectedCourse
            ? {sourceCourseId: selectedCourse.courseId, sourcePlanId: selectedCourse.planId, sourcePlanDate: selectedCourse.planDate}
            : template ?? {}
        const sameCourse = sameAppointmentScope(selectedScope, item)
        const samePatientOrOrganization = effectivePatientNumber == null || item.patientNumber == null ||
            effectivePatientNumber === item.patientNumber && sameCourse
        const sameAssignedRoom = room.trim() !== "" && item.room?.trim().toLocaleLowerCase() === room.trim().toLocaleLowerCase()
        return (samePatientOrOrganization || sameAssignedRoom) && start < new Date(item.endAt) && end > new Date(item.startAt)
    })
    if (hasConflict) return "Это время пересекается с другой записью. Выберите свободный интервал."
    if (!title.trim()) return "Введите название записи."
    return null
}
