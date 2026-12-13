import type {Appointment, AppointmentColor} from "@/entities/appointment"
import {Button} from "@/shared/ui/shadcn/button"
import {AppointmentTitle} from "./appointment-title"
import {getPatientColorStyle} from "./patient-colors"
import {timeLabel, type DragPreview} from "./week-grid-helpers"
import type {AppointmentCluster} from "./appointment-cluster-panel"
import type {AppointmentLayouts, BeginAppointmentGestureAction, CrowdedAppointmentGroup} from "./week-grid-types"

export const eventColors: Record<AppointmentColor, string> = {
    blue: "bg-blue-100 text-blue-950 hover:bg-blue-200",
    teal: "bg-teal-100 text-teal-950 hover:bg-teal-200",
    orange: "bg-orange-100 text-orange-950 hover:bg-orange-200",
    purple: "bg-violet-100 text-violet-950 hover:bg-violet-200",
}

type WeekGridAppointmentLayerProps = {
    dayKey: string
    dayStart: Date
    dayEnd: Date
    dayAppointments: Appointment[]
    appointmentLayouts: AppointmentLayouts
    crowdedGroups: CrowdedAppointmentGroup[]
    viewMode: "day" | "week"
    displayStartHour: number
    displayEndHour: number
    hourHeight: number
    maxDayLanes: number
    draggedAppointmentId: string | null
    dragPreview: DragPreview | null
    relaxingProcedureIds: Set<string>
    consumeSuppressedAppointmentClick: (appointmentId: string) => boolean
    beginAppointmentGesture: BeginAppointmentGestureAction
    onSelectAppointment: (appointment: Appointment) => void
    setSelectedCluster: (cluster: AppointmentCluster | null) => void
}

export const WeekGridAppointmentLayer = (props: WeekGridAppointmentLayerProps) => {
    const {
        dayKey, dayStart, dayEnd, dayAppointments, appointmentLayouts, crowdedGroups,
        viewMode, displayStartHour, displayEndHour, hourHeight, maxDayLanes,
        draggedAppointmentId, dragPreview, relaxingProcedureIds, consumeSuppressedAppointmentClick,
        beginAppointmentGesture, onSelectAppointment, setSelectedCluster,
    } = props
    const visibleGroups = viewMode === "week" ? crowdedGroups : []
    const crowdedIds = new Set(visibleGroups.map(group => group.id))

    return <>
        {dayAppointments.map(appointment => {
            const start = new Date(appointment.startAt)
            const end = new Date(appointment.endAt)
            const visibleStart = start < dayStart ? dayStart : start
            const visibleEnd = end > dayEnd ? dayEnd : end
            if (visibleEnd <= visibleStart) return null
            const startMinutes = visibleStart.getHours() * 60 + visibleStart.getMinutes()
            const endMinutes = visibleEnd.getTime() === dayEnd.getTime()
                ? displayEndHour * 60
                : visibleEnd.getHours() * 60 + visibleEnd.getMinutes()
            const top = Math.max(0, ((startMinutes - displayStartHour * 60) / 60) * hourHeight)
            const bottom = Math.min((displayEndHour - displayStartHour) * hourHeight, ((endMinutes - displayStartHour * 60) / 60) * hourHeight)
            const height = Math.max(26, bottom - top - 3)
            const layout = appointmentLayouts.get(appointment.id) ?? {column: 0, columns: 1, groupId: appointment.id}
            if (crowdedIds.has(layout.groupId)) return null
            const width = 100 / (viewMode === "day" ? maxDayLanes : layout.columns)
            const isMoving = draggedAppointmentId === appointment.id && dragPreview?.appointmentId === appointment.id
            const displayedStart = isMoving ? dragPreview.start : visibleStart
            const displayedEnd = isMoving ? dragPreview.end : visibleEnd
            const hasPatientColor = appointment.patientNumber !== undefined
            const isRelaxing = (appointment.procedureId && relaxingProcedureIds.has(appointment.procedureId)) || (appointment.generatedByPlanner && appointment.color === "teal")
            return <Button
                aria-hidden={isMoving || undefined}
                className={`[@container-type:size] [container-name:appointment-card] absolute z-10 group flex-col items-start justify-start touch-none overflow-hidden rounded-lg border-0 px-2 py-1 text-left text-xs transition ${isRelaxing ? "bg-teal-100 text-teal-950 ring-2 ring-inset ring-teal-500 hover:bg-teal-200" : hasPatientColor ? "text-slate-950 hover:brightness-95" : eventColors[appointment.color]} ${appointment.status === "cancelled" ? "opacity-60 grayscale" : "cursor-grab active:cursor-grabbing"} ${isMoving ? "invisible" : ""}`}
                key={appointment.id}
                data-appointment-card
                title={`${appointment.title} · ${timeLabel(start)}–${timeLabel(end)}${appointment.room ? ` · Каб. ${appointment.room}` : ""}`}
                onPointerDown={event => beginAppointmentGesture(event, appointment, "move", start < dayStart ? (dayStart.getTime() - start.getTime()) / 60_000 : 0)}
                onClick={event => {
                    if (consumeSuppressedAppointmentClick(appointment.id)) {
                        event.preventDefault()
                        event.stopPropagation()
                        return
                    }
                    event.stopPropagation()
                    onSelectAppointment(appointment)
                }}
                style={{top, height, left: `calc(${layout.column * width}% + 4px)`, width: `calc(${width}% - 8px)`, ...(hasPatientColor && !isRelaxing ? getPatientColorStyle(appointment.patientNumber!) : {})}}
                type="button"
                variant="ghost"
            >
                <span className="flex w-full min-w-0 flex-col items-start justify-start gap-0 [@container_appointment-card_(max-height:34px)]:flex-row [@container_appointment-card_(max-height:34px)]:items-center [@container_appointment-card_(max-height:34px)]:gap-1 [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:flex-col [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:items-start [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:gap-0">
                    <AppointmentTitle appointment={appointment}/>
                    <span className="block w-full min-w-0 overflow-hidden text-ellipsis whitespace-nowrap tabular-nums opacity-75 [@container_appointment-card_(max-height:34px)]:max-w-[45%] [@container_appointment-card_(max-height:34px)]:flex-none [@container_appointment-card_(max-height:34px)]:text-right [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:hidden">
                        {timeLabel(displayedStart)} – {timeLabel(displayedEnd)}
                    </span>
                    {appointment.room && <span className="block truncate text-[10px] opacity-80">Каб. {appointment.room}</span>}
                </span>
                {appointment.status !== "cancelled" && <>
                    <span aria-hidden="true" className="absolute inset-x-0 top-0 z-20 h-2 cursor-ns-resize opacity-0 transition-opacity group-hover:opacity-100 before:absolute before:left-1/2 before:top-1 before:h-0.5 before:w-6 before:-translate-x-1/2 before:rounded-full before:bg-current before:opacity-50 hover:opacity-100" onPointerDown={event => beginAppointmentGesture(event, appointment, "resize-start")}/>
                    <span aria-hidden="true" className="absolute inset-x-0 bottom-0 z-20 h-2 cursor-ns-resize opacity-0 transition-opacity group-hover:opacity-100 before:absolute before:bottom-1 before:left-1/2 before:h-0.5 before:w-6 before:-translate-x-1/2 before:rounded-full before:bg-current before:opacity-50 hover:opacity-100" onPointerDown={event => beginAppointmentGesture(event, appointment, "resize-end")}/>
                </>}
            </Button>
        })}
        {visibleGroups.map(group => {
            const visibleStart = group.start < dayStart ? dayStart : group.start
            const visibleEnd = group.end > dayEnd ? dayEnd : group.end
            if (visibleEnd <= visibleStart) return null
            const startMinute = visibleStart.getHours() * 60 + visibleStart.getMinutes()
            const endMinute = visibleEnd.getTime() === dayEnd.getTime() ? displayEndHour * 60 : visibleEnd.getHours() * 60 + visibleEnd.getMinutes()
            const height = Math.max(27, (endMinute - startMinute) * hourHeight / 60 - 4)
            return <Button
                key={group.id}
                data-appointment-cluster
                aria-label={`${group.appointments.length} сеансов, ${dayKey}, с ${timeLabel(visibleStart)} по ${timeLabel(visibleEnd)}. ${group.appointments.map(appointment => appointment.title).join("; ")}. Показать список`}
                className="absolute z-10 flex-col items-start justify-start overflow-visible rounded-lg border-0 bg-blue-50 px-2 py-1 text-left text-xs text-blue-950 shadow-sm transition-colors hover:bg-blue-100 focus-visible:ring-2 focus-visible:ring-blue-500"
                style={{top: (startMinute - displayStartHour * 60) * hourHeight / 60, height, left: 4, right: 4, width: "calc(100% - 8px)"}}
                type="button"
                variant="ghost"
                onClick={event => {
                    event.stopPropagation()
                    const bounds = event.currentTarget.getBoundingClientRect()
                    const panelWidth = Math.min(336, window.innerWidth - 32)
                    const left = bounds.right + panelWidth + 12 <= window.innerWidth ? bounds.right + 8 : Math.max(16, bounds.left - panelWidth - 8)
                    const panelMaxHeight = Math.min(560, window.innerHeight - 32)
                    const top = Math.max(16, Math.min(bounds.top, window.innerHeight - panelMaxHeight - 16))
                    setSelectedCluster({day: dayKey, appointments: group.appointments, left, top})
                }}
            >
                <span className="block w-full truncate font-semibold">{group.appointments.length} сеансов</span>
                {height >= 48 && <span className="block truncate tabular-nums">{timeLabel(visibleStart)}–{timeLabel(visibleEnd)}</span>}
                {height >= 76 && <span className="block truncate text-blue-700">Открыть список</span>}
            </Button>
        })}
    </>
}
