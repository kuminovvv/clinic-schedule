import type {Dispatch, MouseEvent as ReactMouseEvent, PointerEvent as ReactPointerEvent, SetStateAction} from "react"
import type {Appointment} from "@/entities/appointment"
import {Button} from "@/shared/ui/shadcn/button"
import {canScheduleAt, clockMinutes, type WorkDay, type TimeStepMinutes} from "@/entities/calendar-settings"
import {formatDateKey} from "@/shared/lib/calendar-date"
import {timeLabel, type DragPreview} from "./week-grid-helpers"
import type {AppointmentCluster} from "./appointment-cluster-panel"
import {WeekGridAppointmentLayer} from "./week-grid-appointment-layer"
import type {AppointmentLayouts, BeginAppointmentGestureAction, CrowdedAppointmentGroup, GridSelection} from "./week-grid-types"

type WeekGridDayProps = {
    day: Date
    dayRule: WorkDay | undefined
    dayAppointments: Appointment[]
    appointmentLayouts: AppointmentLayouts
    crowdedGroups: CrowdedAppointmentGroup[]
    hours: number[]
    hourHeight: number
    viewMode: "day" | "week"
    workWeek: WorkDay[]
    displayStartHour: number
    displayEndHour: number
    timeStepMinutes: TimeStepMinutes
    availableIntervals?: {startAt: string; endAt: string}[]
    highlightedSlot?: {startAt: string; endAt: string} | null
    selection: GridSelection | null
    onDayPointerDown: (dayKey: string, event: ReactPointerEvent<HTMLDivElement>) => void
    onDayPointerMove: (dayKey: string, event: ReactPointerEvent<HTMLDivElement>) => void
    onDayPointerUp: (day: Date, dayKey: string, event: ReactPointerEvent<HTMLDivElement>) => void
    onDayPointerCancel: (event: ReactPointerEvent<HTMLDivElement>) => void
    onSlotClick: (slot: Date, event: ReactMouseEvent<HTMLButtonElement>) => void
    maxDayLanes: number
    isToday: boolean
    nowTop: number
    isCurrentTimeVisible: boolean
    draggedAppointmentId: string | null
    dragPreview: DragPreview | null
    relaxingProcedureIds: Set<string>
    consumeSuppressedAppointmentClick: (appointmentId: string) => boolean
    beginAppointmentGesture: BeginAppointmentGestureAction
    onSelectAppointment: (appointment: Appointment) => void
    setSelectedCluster: Dispatch<SetStateAction<AppointmentCluster | null>>
}

export const WeekGridDay = (props: WeekGridDayProps) => {
    const {
        day, dayRule, dayAppointments, appointmentLayouts, crowdedGroups, hours, hourHeight,
        viewMode, workWeek, displayStartHour, displayEndHour, timeStepMinutes,
        availableIntervals, highlightedSlot, selection, onDayPointerDown, onDayPointerMove,
        onDayPointerUp, onDayPointerCancel, onSlotClick, maxDayLanes, isToday, nowTop,
        isCurrentTimeVisible, draggedAppointmentId, dragPreview, relaxingProcedureIds,
        consumeSuppressedAppointmentClick, beginAppointmentGesture, onSelectAppointment, setSelectedCluster,
    } = props
    const dayKey = formatDateKey(day)
    const dayStart = new Date(day)
    dayStart.setHours(displayStartHour, 0, 0, 0)
    const dayEnd = new Date(day)
    dayEnd.setHours(displayEndHour, 0, 0, 0)

    return <div
        className="relative grid grid-flow-row bg-slate-200"
        data-calendar-day={dayKey}
        style={{gridTemplateRows: `repeat(${hours.length}, ${hourHeight - 1}px)`, rowGap: 1, paddingBottom: 1}}
        onPointerDown={event => onDayPointerDown(dayKey, event)}
        onPointerMove={event => onDayPointerMove(dayKey, event)}
        onPointerUp={event => onDayPointerUp(day, dayKey, event)}
        onPointerCancel={onDayPointerCancel}
        onLostPointerCapture={onDayPointerCancel}
    >
        {hours.map(hour => {
            const slot = new Date(day)
            slot.setHours(hour, 0, 0, 0)
            const slotMinutes = hour * 60
            const unavailable = !Array.from({length: Math.ceil(60 / timeStepMinutes)}, (_, index) => {
                const start = new Date(slot)
                start.setMinutes(index * timeStepMinutes)
                return canScheduleAt(workWeek, start, new Date(start.getTime() + 50 * 60_000))
            }).some(Boolean)
            return <Button
                data-calendar-slot={slotMinutes}
                aria-label={`Создать запись: ${dayKey}, ${timeLabel(slot)}`}
                className={`block w-full rounded-none border-0 text-left transition-colors ${unavailable ? "cursor-not-allowed bg-slate-50 disabled:opacity-100" : "bg-white hover:bg-blue-50/70"}`}
                disabled={unavailable}
                key={hour}
                onClick={event => onSlotClick(slot, event)}
                style={{height: "100%"}}
                type="button"
                variant="ghost"
            />
        })}
        {availableIntervals?.filter(interval => interval.startAt.slice(0, 10) === dayKey).map(interval => {
            const start = Math.max(new Date(interval.startAt).getTime(), dayStart.getTime())
            const end = Math.min(new Date(interval.endAt).getTime(), dayEnd.getTime())
            return start < end && <div key={interval.startAt} aria-hidden="true" className="pointer-events-none absolute inset-x-1 z-[1] rounded-md border border-emerald-200 bg-emerald-50/80" style={{top: (start - dayStart.getTime()) / 3_600_000 * hourHeight, height: (end - start) / 3_600_000 * hourHeight}}/>
        })}
        {highlightedSlot?.startAt.slice(0, 10) === dayKey && (() => {
            const start = new Date(highlightedSlot.startAt)
            const end = new Date(highlightedSlot.endAt)
            const visibleStart = Math.max(start.getTime(), dayStart.getTime())
            const visibleEnd = Math.min(end.getTime(), dayEnd.getTime())
            if (visibleStart >= visibleEnd) return null
            return <div data-testid="highlighted-availability" className="pointer-events-none absolute inset-x-1 z-30 overflow-hidden rounded-lg border-2 border-dashed border-emerald-600 bg-emerald-100/90 px-2 py-1 text-xs font-medium text-emerald-950" style={{top: (visibleStart - dayStart.getTime()) / 3_600_000 * hourHeight, height: (visibleEnd - visibleStart) / 3_600_000 * hourHeight}}>
                {highlightedSlot.startAt.slice(11, 16)}–{highlightedSlot.endAt.slice(11, 16)} · Выбранное окно
            </div>
        })()}
        {selection?.dayKey === dayKey && <div className="pointer-events-none absolute z-30 overflow-hidden rounded-lg bg-blue-100/95 px-2 py-1 text-xs text-blue-950" style={{top: (selection.startMinutes - displayStartHour * 60) * hourHeight / 60, height: Math.max(28, (selection.endMinutes - selection.startMinutes) * hourHeight / 60), left: 5, right: 5}}>
            <strong className="block truncate">Новая запись</strong>
            <span>{String(Math.floor(selection.startMinutes / 60)).padStart(2, "0")}:{String(selection.startMinutes % 60).padStart(2, "0")} – {String(Math.floor(selection.endMinutes / 60)).padStart(2, "0")}:{String(selection.endMinutes % 60).padStart(2, "0")}</span>
        </div>}
        {dayRule?.open && dayRule.breaks.map(item => {
            const begin = clockMinutes(item.start)
            const finish = clockMinutes(item.end)
            const visibleBegin = Math.max(begin, displayStartHour * 60)
            const visibleEnd = Math.min(finish, displayEndHour * 60)
            if (visibleBegin >= visibleEnd) return null
            return <div aria-label={`${item.name}: ${item.start}–${item.end}`} className="pointer-events-none absolute z-[5] overflow-hidden rounded-md bg-teal-100 px-1.5 py-1 text-xs text-teal-950" key={item.id} style={{top: (visibleBegin - displayStartHour * 60) / 60 * hourHeight + 2, height: Math.max(1, (visibleEnd - visibleBegin) / 60 * hourHeight - 4), left: 3, right: 3}}>
                <strong className="block truncate">{item.name}</strong>
                <span className="block truncate tabular-nums">{item.start}–{item.end}</span>
            </div>
        })}
        {!dayRule?.open && <div className="pointer-events-none absolute inset-0 z-[4] flex items-center justify-center bg-slate-100/65"><span className="-rotate-90 text-xs font-medium text-slate-400">Выходной</span></div>}
        <WeekGridAppointmentLayer
            dayKey={dayKey}
            dayStart={dayStart}
            dayEnd={dayEnd}
            dayAppointments={dayAppointments}
            appointmentLayouts={appointmentLayouts}
            crowdedGroups={crowdedGroups}
            viewMode={viewMode}
            displayStartHour={displayStartHour}
            displayEndHour={displayEndHour}
            hourHeight={hourHeight}
            maxDayLanes={maxDayLanes}
            draggedAppointmentId={draggedAppointmentId}
            dragPreview={dragPreview}
            relaxingProcedureIds={relaxingProcedureIds}
            consumeSuppressedAppointmentClick={consumeSuppressedAppointmentClick}
            beginAppointmentGesture={beginAppointmentGesture}
            onSelectAppointment={onSelectAppointment}
            setSelectedCluster={setSelectedCluster}
        />
        {isToday && isCurrentTimeVisible && <div className="pointer-events-none absolute left-0 right-0 z-10 border-t-2 border-red-500" style={{top: nowTop}}><span className="absolute -left-1 -top-[5px] size-2.5 rounded-full bg-red-500"/></div>}
    </div>
}
