import type {Appointment} from "@/entities/appointment"
import type {CalendarSettings} from "@/entities/calendar-settings"
import type {PatientCourseIdentity} from "@/features/manage-appointment/ui/appointment-dialog"

export type CourseIdentityFilter = PatientCourseIdentity
export type AvailabilitySearch = {
    source?: Appointment
    room?: string
    start?: Date
    duration?: number
    patientNumber?: number
    courseKey?: string
    courseIdentity?: CourseIdentityFilter
    planId?: string
    planDate?: string
    requireExplicitCourseSelection?: boolean
}
export type SlotPreview = {
    startAt: string
    endAt: string
    room: string
    source?: Appointment
    patientNumber?: number
    courseKey?: string
    courseIdentity?: CourseIdentityFilter
    planId?: string
    planDate?: string
    requireExplicitCourseSelection?: boolean
}
export type CalendarProps = {
    initialDateKey: string
    initialAppointments: Appointment[]
    initialSettings: CalendarSettings
}
