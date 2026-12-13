import type {PointerEvent as ReactPointerEvent, RefObject} from "react"
import type {Appointment} from "@/entities/appointment"
import type {TimeStepMinutes, WorkDay} from "@/entities/calendar-settings"
import type {AppointmentMove, DragPreview} from "./week-grid-helpers"
import type {AppointmentCluster} from "./appointment-cluster-panel"

export type WeekGridProps = {
    viewMode: "day" | "week"
    date: Date
    selectedDay: Date
    appointments: Appointment[]
    highlightedSlot?: {startAt: string; endAt: string} | null
    availableIntervals?: {startAt: string; endAt: string}[]
    relaxingProcedureIds: Set<string>
    currentTime: Date | null
    onSelectTime: (date: Date, endAt: Date | undefined, anchor: DOMRect) => void
    onSelectDay: (date: Date) => void
    onSelectAppointment: (appointment: Appointment) => void
    onAssignProcedure: (appointment: Appointment, day: string) => void
    onMoveAppointment: (id: string, start: Date, end: Date) => void
    onInvalidSelection: (message: string) => void
    timeStepMinutes: TimeStepMinutes
    displayStartHour: number
    displayEndHour: number
    workWeek: WorkDay[]
    viewportRef: RefObject<HTMLDivElement | null>
    contentRef: RefObject<HTMLDivElement | null>
}

export type GridSelection = {dayKey: string; startMinutes: number; endMinutes: number}
export type SelectionOrigin = {dayKey: string; minutes: number; y: number; pointerId: number}
export type AppointmentLayout = {column: number; columns: number; groupId: string}
export type CrowdedAppointmentGroup = {id: string; appointments: Appointment[]; start: Date; end: Date}
export type AppointmentLayouts = Map<string, AppointmentLayout>
export type BeginAppointmentGestureAction = (
    event: ReactPointerEvent<Element>,
    appointment: Appointment,
    mode: AppointmentMove["mode"],
    hiddenDuration?: number,
    explicitGrabOffset?: number,
    captureTarget?: Element,
) => void

export type WeekGridDragState = {
    draggedAppointmentId: string | null
    dragPreview: DragPreview | null
    previewAppointment: Appointment | undefined
    selectedCluster: AppointmentCluster | null
    setSelectedCluster: (cluster: AppointmentCluster | null) => void
    gridRootRef: RefObject<HTMLDivElement | null>
    activeMove: RefObject<AppointmentMove | null>
    suppressAppointmentClick: RefObject<string | null>
    beginAppointmentGesture: BeginAppointmentGestureAction
    handleMovePointer: (event: ReactPointerEvent<HTMLDivElement>) => void
    finishMove: (event: ReactPointerEvent<HTMLDivElement>, cancel?: boolean) => void
}
