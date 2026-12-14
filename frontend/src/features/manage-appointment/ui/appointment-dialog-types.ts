import type {Appointment, AppointmentColor, AppointmentInput} from "@/entities/appointment"
import type {Procedure} from "@/entities/procedure"
import type {TimeStepMinutes, WorkDay} from "@/entities/calendar-settings"

export type PatientCourseOption = {
    planId: string
    courseId: string
    planName: string
    planDate: string
    createdAt?: string
    patientNumber: number
    arrivalDate: string
    departureDate: string
    severity: string
    procedureIds?: string[]
    stayDays?: number
    procedureCounts?: Record<string, number>
    procedurePrerequisites?: Record<string, string>
    procedurePrerequisiteOverrides?: Record<string, string | null>
    procedurePrerequisiteAlternatives?: Record<string, string[]>
}

export type PatientCourseIdentity = {courseId: string; planId?: string; planDate?: string}

export type CourseSessionInput = {
    planId: string
    courseId: string
    patientNumber: number
    procedureId: string
    title: string
    startAt: string
    endAt: string
    description: string
    color: AppointmentInput["color"]
    room: string
    isAdditional: boolean
}

export type AppointmentDialogProps = {
    open: boolean
    appointment?: Appointment
    copyFrom?: Appointment
    appointments: Appointment[]
    procedures: Procedure[]
    patientCourses: PatientCourseOption[]
    patientCoursesLoading?: boolean
    patientCoursesError?: boolean
    onRetryPatientCourses?: () => void
    timeStepMinutes: TimeStepMinutes
    workWeek: WorkDay[]
    initialStartAt: string
    initialEndAt?: string
    initialEntryMode?: "event" | "course-session"
    initialIsAdditional?: boolean
    initialRoom?: string
    initialProcedureId?: string
    initialPatientNumber?: number
    initialCourseKey?: string
    initialCourseIdentity?: PatientCourseIdentity
    initialPlanId?: string
    requireExplicitCourseSelection?: boolean
    anchor?: DOMRect
    onClose: () => void
    onSave: (appointment: AppointmentInput, id?: string) => void
    onAddCourseSession: (input: CourseSessionInput) => Promise<void>
    patientNumbers: number[]
    onDelete: (id: string) => void
    onDuplicate: (appointment: Appointment) => void
    onFindMove: (appointment: Appointment) => void
}

export type AppointmentDialogColorOption = {value: AppointmentColor; label: string}
