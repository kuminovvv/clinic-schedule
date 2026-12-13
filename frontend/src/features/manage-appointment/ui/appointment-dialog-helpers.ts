import type {Procedure} from "@/entities/procedure"
import type {TimeStepMinutes} from "@/entities/calendar-settings"
import {formatDateTimeLocal} from "@/shared/lib/calendar-date"
import type {AppointmentDialogColorOption, PatientCourseOption} from "./appointment-dialog-types"

export const colorOptions: AppointmentDialogColorOption[] = [
    {value: "blue", label: "Синий"},
    {value: "teal", label: "Бирюзовый"},
    {value: "orange", label: "Оранжевый"},
    {value: "purple", label: "Фиолетовый"},
]

export const getDefaultEndAt = (startAt: string, endAt: string | undefined, timeStepMinutes: TimeStepMinutes) => {
    if (endAt) return endAt
    const defaultEnd = new Date(startAt)
    defaultEnd.setMinutes(defaultEnd.getMinutes() + Math.ceil(50 / timeStepMinutes) * timeStepMinutes)
    return formatDateTimeLocal(defaultEnd)
}

export const courseOptionKey = (course: PatientCourseOption) => `${course.planId}:${course.courseId}`
export const formatShortDate = (date: string) => date.split("-").reverse().join(".")
export const courseOptionLabel = (course: PatientCourseOption) =>
    `Пациент ${course.patientNumber} · лечение ${formatShortDate(course.arrivalDate)} — ${formatShortDate(course.departureDate)}`
export const courseTitle = (course: PatientCourseOption, procedure: Procedure) =>
    `Пациент ${course.patientNumber} · ${procedure.name}${procedure.isOptional ? " (доп.)" : ""}`

export const endAfterProcedure = (date: string, startTime: string, procedure: Procedure) => {
    const end = new Date(`${date}T${startTime}:00`)
    end.setMinutes(end.getMinutes() + procedure.durationMinutes + procedure.preparationMinutes)
    return formatDateTimeLocal(end)
}
