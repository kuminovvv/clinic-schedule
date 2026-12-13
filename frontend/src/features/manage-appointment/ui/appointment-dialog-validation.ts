import type {Appointment} from "@/entities/appointment"
import {sameAppointmentScope} from "@/entities/appointment"
import type {Procedure} from "@/entities/procedure"
import {canScheduleAt, clockMinutes, workDayForDate, type TimeStepMinutes, type WorkDay} from "@/entities/calendar-settings"
import {isAlignedToWorkDay} from "@/shared/lib/calendar-default-start"
import type {PatientCourseOption} from "./appointment-dialog-types"

type ValidateAppointmentDialogProps = {
    entryMode: "event" | "course-session"
    selectedCourse?: PatientCourseOption
    selectedProcedure?: Procedure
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
}

export const validateAppointmentDialog = (props: ValidateAppointmentDialogProps): string | null => {
    const {
        entryMode, selectedCourse, selectedProcedure, date, startTime, endDate, endTime,
        title, room, effectivePatientNumber, appointment, template, appointments,
        workWeek, timeStepMinutes,
    } = props
    if (entryMode === "course-session" && !selectedCourse) return "Выберите курс пациента."
    if (entryMode === "course-session" && !selectedProcedure) return "Выберите процедуру из каталога."
    if (entryMode === "course-session" && selectedCourse && (date < selectedCourse.arrivalDate || date > selectedCourse.departureDate)) {
        return `Дата сеанса должна попадать в период лечения ${selectedCourse.arrivalDate.split("-").reverse().join(".")} — ${selectedCourse.departureDate.split("-").reverse().join(".")}.`
    }
    if (new Date(`${endDate}T${endTime}`) <= new Date(`${date}T${startTime}`)) return "Время окончания должно быть позже времени начала."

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
