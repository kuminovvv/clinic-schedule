import type {ApiFailure} from "./error-message-types"

export type ApiErrorContext = Omit<ApiFailure, "reason" | "unscheduledCount"> & {
    reason: string
    message: string
    unscheduledCount: number
    isProcedure: boolean
    isPlan: boolean
    isSchedule: boolean
    isScheduleReport: boolean
    isAppointment: boolean
    isCourseSession: boolean
    isSettings: boolean
    isAbsence: boolean
}

export const createApiErrorContext = (failure: ApiFailure): ApiErrorContext => {
    const reason = failure.reason ?? ""
    const message = reason.toLowerCase()
    const {path} = failure
    return {
        ...failure,
        reason,
        message,
        unscheduledCount: failure.unscheduledCount ?? 0,
        isProcedure: path.startsWith("/v1/procedures"),
        isPlan: path.startsWith("/v1/day-plans"),
        isSchedule: path.startsWith("/v1/schedules"),
        isScheduleReport: path.startsWith("/v1/schedule-report"),
        isAppointment: path.startsWith("/v1/appointments"),
        isCourseSession: path.startsWith("/v1/course-sessions"),
        isSettings: path.startsWith("/v1/calendar-settings"),
        isAbsence: path.startsWith("/v1/patient-absences"),
    }
}
