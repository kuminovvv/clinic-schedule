import type {Dispatch, SetStateAction} from "react"
import type {Appointment, AppointmentInput} from "@/entities/appointment"
import type {CalendarSettings} from "@/entities/calendar-settings"
import type {Procedure} from "@/entities/procedure"
import type {CourseSessionInput, PatientCourseOption} from "@/features/manage-appointment/ui/appointment-dialog"
import type {CalendarDialogState, PendingAppointmentMove} from "./use-calendar-actions"
import type {AvailabilityPatientContext, AvailabilitySearch, SlotPreview} from "./calendar-types"
import type {PatientFilterOption, SelectedPatientContext} from "./use-calendar-patient-filter"
import type {CalendarPrintSnapshot} from "./calendar-print-report-types"

export type CalendarContentState = {
    selectedDate: Date
    selectedDay: Date
    viewMode: "day" | "week" | "agenda" | "rooms"
    selectedRoom: string | null
    appointments: Appointment[]
    visibleAppointments: Appointment[]
    patientFilterOptions: PatientFilterOption[]
    selectedPatientOption: PatientFilterOption | null
    selectedPatientContext: SelectedPatientContext
    assignablePatientNumbers: number[]
    procedures: Procedure[]
    proceduresLoading: boolean
    proceduresError: boolean
    relaxingProcedureIds: Set<string>
    rooms: string[]
    calendarSettings: CalendarSettings
    currentTime: Date | null
    isWeekLoading: boolean
    storageError: "read" | "write" | null
    patientCourses: PatientCourseOption[]
    patientCoursesLoading: boolean
    patientCoursesError: boolean
    dialog: CalendarDialogState | null
    pendingMove: PendingAppointmentMove | null
    clearDialogOpen: boolean
    availabilitySearch: AvailabilitySearch | null
    slotPreview: SlotPreview | null
    pendingAdditionalSession: SlotPreview | null
    possibleIntervals: {startAt: string; endAt: string}[]
    previewStillAvailable: boolean
    isExportingPdf: boolean
    isClearingSchedule: boolean
    isMovingAppointment: boolean
    printSnapshot: CalendarPrintSnapshot | null
}

export type CalendarContentActions = {
    setSelectedDate: Dispatch<SetStateAction<Date>>
    setSelectedDay: Dispatch<SetStateAction<Date>>
    setViewMode: Dispatch<SetStateAction<CalendarContentState["viewMode"]>>
    setSelectedRoom: Dispatch<SetStateAction<string | null>>
    setSelectedPatientKey: Dispatch<SetStateAction<string | null>>
    setSelectedPatientOptionSnapshot: Dispatch<SetStateAction<PatientFilterOption | null>>
    setDialog: Dispatch<SetStateAction<CalendarDialogState | null>>
    setPendingMove: Dispatch<SetStateAction<PendingAppointmentMove | null>>
    setClearDialogOpen: Dispatch<SetStateAction<boolean>>
    setAvailabilitySearch: Dispatch<SetStateAction<AvailabilitySearch | null>>
    setSlotPreview: Dispatch<SetStateAction<SlotPreview | null>>
    setPatientCoursesReloadVersion: Dispatch<SetStateAction<number>>
    setStorageError: Dispatch<SetStateAction<"read" | "write" | null>>
    setReloadVersion: Dispatch<SetStateAction<number>>
    openSearch: (search?: AvailabilitySearch) => void
    showSlot: (startAt: string, endAt: string, room: string, patientNumber?: number, procedureId?: string, patientContext?: AvailabilityPatientContext) => void
    chooseSlot: (slot: SlotPreview) => void
    confirmAdditionalSession: () => void
    cancelAdditionalSession: () => void
    handleCreate: () => void
    handleExportPdf: () => Promise<void>
    handleClearSchedule: () => Promise<void>
    handleSave: (input: AppointmentInput, id?: string) => Promise<void>
    handleAddCourseSession: (input: CourseSessionInput) => Promise<void>
    handleDelete: (id: string) => Promise<void>
    handleMoveAppointment: (id: string, start: Date, end: Date) => Promise<void>
    confirmMoveAppointment: () => Promise<void>
    handleDuplicate: (appointment: Appointment) => Promise<void>
}

export type CalendarContentProps = {
    state: CalendarContentState
    actions: CalendarContentActions
}
