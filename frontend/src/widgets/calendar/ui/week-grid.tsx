import type {Appointment, AppointmentColor} from "@/entities/appointment"
import {canScheduleAt, clockMinutes, workDayForDate, type TimeStepMinutes, type WorkDay} from "@/entities/calendar-settings"
import {useEffect, useLayoutEffect, useRef, useState, type PointerEvent as ReactPointerEvent, type RefObject} from "react"
import {createPortal} from "react-dom"
import {
    formatDateKey,
    getWeekDays,
    HOUR_HEIGHT,
} from "@/shared/lib/calendar-date"
import {Button} from "@/shared/ui/shadcn/button"
import {AppointmentClusterPanel, type AppointmentCluster} from "./appointment-cluster-panel"
import {getPatientColorStyle} from "./patient-colors"

type WeekGridProps = {
    draftMode?: {
        canEdit: (appointment: Appointment) => boolean
        onDropRemainder: (key: string, start: Date) => void
        isBusy: boolean
    }
    date: Date
    selectedDay: Date
    appointments: Appointment[]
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

const weekdayFormatter = new Intl.DateTimeFormat("ru-RU", {weekday: "short"})

const eventColors: Record<AppointmentColor, string> = {
    blue: "bg-blue-100 text-blue-950 hover:bg-blue-200",
    teal: "bg-teal-100 text-teal-950 hover:bg-teal-200",
    orange: "bg-orange-100 text-orange-950 hover:bg-orange-200",
    purple: "bg-violet-100 text-violet-950 hover:bg-violet-200",
}

type DragPreview = {appointmentId: string; dayKey: string; start: Date; end: Date; left: number; top: number; width: number; height: number}
type AppointmentMove = {appointmentId: string; pointerId: number; initialX: number; initialY: number; grabOffsetMinutes: number; mode: "move" | "resize-start" | "resize-end"; hasMoved: boolean}

function timeLabel(date: Date) {
    return `${String(date.getHours()).padStart(2, "0")}:${String(date.getMinutes()).padStart(2, "0")}`
}

function AppointmentTitle({appointment}: {appointment: Appointment}) {
    const separatorIndex = appointment.title.indexOf(" · ")
    const hasProcedureLabel = appointment.patientNumber != null && appointment.procedureId && separatorIndex >= 0
    const cancelledPrefix = appointment.status === "cancelled" ? "Отменено · " : ""

    if (!hasProcedureLabel) {
        return <span className="calendar-appointment-title font-semibold">{cancelledPrefix}{appointment.title}</span>
    }

    return (
        <span className="calendar-appointment-title font-semibold">
            <span className="calendar-appointment-patient">{cancelledPrefix}{appointment.title.slice(0, separatorIndex)}</span>
            <span className="calendar-appointment-procedure">{appointment.title.slice(separatorIndex + 3)}</span>
        </span>
    )
}

function layoutOverlappingAppointments(appointments: Appointment[]) {
    const sortedAppointments = [...appointments].sort(
        (first, second) => new Date(first.startAt).getTime() - new Date(second.startAt).getTime(),
    )
    const layouts = new Map<string, { column: number; columns: number; groupId: string }>()
    const crowdedGroups: {id: string; appointments: Appointment[]; start: Date; end: Date}[] = []
    let group: Appointment[] = []
    let groupEnd = 0

    const placeGroup = () => {
        const columnEnds: number[] = []
        const placements: { id: string; column: number }[] = []

        group.forEach((appointment) => {
            const start = new Date(appointment.startAt).getTime()
            const end = new Date(appointment.endAt).getTime()
            let column = columnEnds.findIndex((columnEnd) => columnEnd <= start)
            if (column === -1) column = columnEnds.length
            columnEnds[column] = end
            placements.push({id: appointment.id, column})
        })

        const groupId = group[0].id
        placements.forEach(({id, column}) =>
            layouts.set(id, {column, columns: columnEnds.length, groupId}),
        )
        if (columnEnds.length >= 4) {
            crowdedGroups.push({
                id: groupId,
                appointments: [...group],
                start: new Date(group[0].startAt),
                end: new Date(Math.max(...group.map((item) => new Date(item.endAt).getTime()))),
            })
        }
        group = []
    }

    sortedAppointments.forEach((appointment) => {
        const start = new Date(appointment.startAt).getTime()
        const end = new Date(appointment.endAt).getTime()
        if (group.length > 0 && start >= groupEnd) placeGroup()
        group.push(appointment)
        groupEnd = Math.max(groupEnd, end)
    })
    if (group.length > 0) placeGroup()

    return {layouts, crowdedGroups}
}

export function WeekGrid({
                             draftMode,
                             date,
                             selectedDay,
                             appointments,
                             relaxingProcedureIds,
                             currentTime,
                             onSelectTime,
                             onSelectDay,
                             onSelectAppointment,
                             onAssignProcedure,
                             onMoveAppointment,
                             onInvalidSelection,
                             timeStepMinutes,
                             displayStartHour,
                             displayEndHour,
                             workWeek,
                             viewportRef,
                             contentRef,
                         }: WeekGridProps) {
    const hours = Array.from({length: displayEndHour - displayStartHour}, (_, index) => displayStartHour + index)
    const [selection, setSelection] = useState<{dayKey: string; startMinutes: number; endMinutes: number} | null>(null)
    const [draggedAppointmentId, setDraggedAppointmentId] = useState<string | null>(null)
    const [dragPreview, setDragPreview] = useState<DragPreview | null>(null)
    const [selectedCluster, setSelectedCluster] = useState<AppointmentCluster | null>(null)
    const activeMove = useRef<AppointmentMove | null>(null)
    const dragPreviewRef = useRef<DragPreview | null>(null)
    const suppressAppointmentClick = useRef<string | null>(null)
    const selectionOrigin = useRef<{dayKey: string; minutes: number; y: number; pointerId: number} | null>(null)
    const ignoreNextSlotClick = useRef(false)
    const gridRootRef = useRef<HTMLDivElement | null>(null)
    const headerRef = useRef<HTMLDivElement | null>(null)
    const [visibleGridHeight, setVisibleGridHeight] = useState(0)

    // The page-scroll hook controls the sticky panel, but its first measurement
    // can precede the final flex layout. Measure the actual grid space directly
    // so a short workday always fills the panel instead of leaving a white gap.
    useLayoutEffect(() => {
        const root = gridRootRef.current
        const header = headerRef.current
        const viewport = viewportRef.current
        if (!root || !header || !viewport) return

        const measure = () => {
            const available = Math.max(viewport.clientHeight, root.clientHeight - header.offsetHeight)
            setVisibleGridHeight((previous) => previous === available ? previous : available)
        }
        const observer = new ResizeObserver(measure)
        observer.observe(root)
        observer.observe(header)
        observer.observe(viewport)
        window.addEventListener("resize", measure)
        measure()
        return () => {
            observer.disconnect()
            window.removeEventListener("resize", measure)
        }
    }, [viewportRef])

    const hourHeight = visibleGridHeight > 0
        ? Math.max(48, visibleGridHeight / hours.length)
        : HOUR_HEIGHT

    useEffect(() => {
        const clearTransientInteractions = () => {
            if (activeMove.current?.hasMoved) {
                suppressAppointmentClick.current = activeMove.current.appointmentId
                window.setTimeout(() => { suppressAppointmentClick.current = null }, 0)
            }
            activeMove.current = null
            dragPreviewRef.current = null
            selectionOrigin.current = null
            setDraggedAppointmentId(null)
            setDragPreview(null)
            setSelection(null)
        }
        const handleVisibilityChange = () => {
            if (document.visibilityState === "hidden") clearTransientInteractions()
        }

        window.addEventListener("blur", clearTransientInteractions)
        document.addEventListener("visibilitychange", handleVisibilityChange)
        return () => {
            window.removeEventListener("blur", clearTransientInteractions)
            document.removeEventListener("visibilitychange", handleVisibilityChange)
        }
    }, [])

    const days = getWeekDays(date)
    // The browser timezone can differ from the server; show it only after hydration.
    const timezone = currentTime === null ? "" :
        new Intl.DateTimeFormat("ru-RU", {timeZoneName: "short"})
            .formatToParts(date)
            .find((part) => part.type === "timeZoneName")?.value ?? ""
    const nowMinutes = currentTime ? currentTime.getHours() * 60 + currentTime.getMinutes() : -1
    const isCurrentTimeVisible =
        currentTime !== null && nowMinutes >= displayStartHour * 60 && nowMinutes < displayEndHour * 60
    const nowTop = ((nowMinutes - displayStartHour * 60) / 60) * hourHeight

    const beginAppointmentGesture = (
        event: ReactPointerEvent<Element>,
        appointment: Appointment,
        mode: AppointmentMove["mode"],
        hiddenDuration = 0,
        explicitGrabOffset?: number,
        captureTarget: Element = event.currentTarget,
    ) => {
        if (appointment.status === "cancelled" || event.button !== 0 ||
            (draftMode && (draftMode.isBusy || !draftMode.canEdit(appointment) || mode !== "move"))) return
        event.preventDefault()
        event.stopPropagation()
        const bounds = event.currentTarget.getBoundingClientRect()
        const appointmentBounds = event.currentTarget.closest("[data-appointment-card]")?.getBoundingClientRect() ?? bounds
        const pointerOffset = (event.clientY - appointmentBounds.top) / hourHeight * 60
        const grabOffsetMinutes = explicitGrabOffset ?? (mode === "resize-end"
            ? (event.clientY - appointmentBounds.bottom) / hourHeight * 60
            : pointerOffset + hiddenDuration)
        activeMove.current = {
            appointmentId: appointment.id,
            pointerId: event.pointerId,
            initialX: event.clientX,
            initialY: event.clientY,
            grabOffsetMinutes,
            mode,
            hasMoved: false,
        }
        captureTarget.setPointerCapture(event.pointerId)
    }

    const handleMovePointer = (event: ReactPointerEvent<HTMLDivElement>) => {
        const move = activeMove.current
        if (!move || move.pointerId !== event.pointerId) return
        if (!move.hasMoved && Math.hypot(event.clientX - move.initialX, event.clientY - move.initialY) < 6) return
        move.hasMoved = true
        const dayElement = document.elementFromPoint(event.clientX, event.clientY)?.closest<HTMLElement>("[data-calendar-day]")
        const dayKey = dayElement?.dataset.calendarDay
        const targetDay = days.find((item) => formatDateKey(item) === dayKey)
        const appointment = appointments.find((item) => item.id === move.appointmentId)
        if (!dayElement || !targetDay || !appointment) {
            setDraggedAppointmentId(move.appointmentId)
            dragPreviewRef.current = null
            setDragPreview(null)
            return
        }
        const bounds = dayElement.getBoundingClientRect()
        const originalStart = new Date(appointment.startAt)
        const originalEnd = new Date(appointment.endAt)
        const originalStartMinutes = originalStart.getHours() * 60 + originalStart.getMinutes()
        const originalEndMinutes = originalEnd.getHours() * 60 + originalEnd.getMinutes()
        const originalDuration = originalEnd.getTime() - originalStart.getTime()
        const targetDayKey = formatDateKey(targetDay)
        const originalDayKey = formatDateKey(originalStart)
        const originalRule = workDayForDate(workWeek, originalStart)
        const targetRule = workDayForDate(workWeek, targetDay)
        if (!targetRule?.open || !originalRule) {
            dragPreviewRef.current = null
            setDragPreview(null)
            return
        }
        if (move.mode !== "move" && targetDayKey !== originalDayKey) {
            dragPreviewRef.current = null
            setDragPreview(null)
            return
        }

        const pointerMinutes = displayStartHour * 60 + ((event.clientY - bounds.top) / hourHeight) * 60
        const rawEdgeMinutes = pointerMinutes - move.grabOffsetMinutes
        let start: Date
        let end: Date

        if (move.mode === "resize-start") {
            const previousAppointments = appointments
                .filter((item) => item.id !== appointment.id && item.status !== "cancelled" && (appointment.patientNumber == null || item.patientNumber == null || (appointment.patientNumber === item.patientNumber && (!appointment.sourcePlanDate || !item.sourcePlanDate || appointment.sourcePlanDate === item.sourcePlanDate))) && formatDateKey(new Date(item.startAt)) === originalDayKey)
                .map((item) => new Date(item.endAt))
                .filter((itemEnd) => itemEnd.getHours() * 60 + itemEnd.getMinutes() <= originalStartMinutes)
            const lowerBound = Math.max(clockMinutes(originalRule.start), ...previousAppointments.map((itemEnd) => itemEnd.getHours() * 60 + itemEnd.getMinutes()))
            const minimumStart = Math.ceil(lowerBound / timeStepMinutes) * timeStepMinutes
            const maximumStart = Math.floor((originalEndMinutes - timeStepMinutes) / timeStepMinutes) * timeStepMinutes
            if (minimumStart > maximumStart) {
                dragPreviewRef.current = null
                setDragPreview(null)
                return
            }
            const snappedStart = Math.round(rawEdgeMinutes / timeStepMinutes) * timeStepMinutes
            const startMinutes = Math.max(minimumStart, Math.min(maximumStart, snappedStart))
            start = new Date(originalStart)
            start.setHours(0, startMinutes, 0, 0)
            end = originalEnd
        } else if (move.mode === "resize-end") {
            const nextAppointments = appointments
                .filter((item) => item.id !== appointment.id && item.status !== "cancelled" && (appointment.patientNumber == null || item.patientNumber == null || (appointment.patientNumber === item.patientNumber && (!appointment.sourcePlanDate || !item.sourcePlanDate || appointment.sourcePlanDate === item.sourcePlanDate))) && formatDateKey(new Date(item.startAt)) === originalDayKey)
                .map((item) => new Date(item.startAt))
                .filter((itemStart) => itemStart.getHours() * 60 + itemStart.getMinutes() >= originalEndMinutes)
            const upperBound = Math.min(clockMinutes(originalRule.end), ...nextAppointments.map((itemStart) => itemStart.getHours() * 60 + itemStart.getMinutes()))
            const minimumEnd = Math.ceil((originalStartMinutes + timeStepMinutes) / timeStepMinutes) * timeStepMinutes
            const maximumEnd = Math.floor(upperBound / timeStepMinutes) * timeStepMinutes
            if (minimumEnd > maximumEnd) {
                dragPreviewRef.current = null
                setDragPreview(null)
                return
            }
            const snappedEnd = Math.round(rawEdgeMinutes / timeStepMinutes) * timeStepMinutes
            const endMinutes = Math.max(minimumEnd, Math.min(maximumEnd, snappedEnd))
            start = originalStart
            end = new Date(originalEnd)
            end.setHours(0, endMinutes, 0, 0)
        } else {
            const durationSteps = Math.ceil(originalDuration / (timeStepMinutes * 60_000)) * timeStepMinutes
            const latestStart = Math.max(clockMinutes(targetRule.start), clockMinutes(targetRule.end) - durationSteps)
            const snappedMinutes = Math.round(rawEdgeMinutes / timeStepMinutes) * timeStepMinutes
            const startMinutes = Math.max(clockMinutes(targetRule.start), Math.min(latestStart, snappedMinutes))
            start = new Date(targetDay)
            start.setHours(0, startMinutes, 0, 0)
            end = new Date(start.getTime() + originalDuration)
        }
        if (!canScheduleAt(workWeek, start, end)) {
            dragPreviewRef.current = null
            setDragPreview(null)
            return
        }
        const startMinutes = start.getHours() * 60 + start.getMinutes()
        const preview: DragPreview = {
            appointmentId: appointment.id,
            dayKey: targetDayKey,
            start,
            end,
            left: bounds.left + 4,
            top: bounds.top + ((startMinutes - displayStartHour * 60) / 60) * hourHeight,
            width: bounds.width - 8,
            height: Math.max(26, ((end.getTime() - start.getTime()) / 60_000) * hourHeight / 60 - 3),
        }
        setDraggedAppointmentId(appointment.id)
        dragPreviewRef.current = preview
        setDragPreview(preview)
    }

    const finishMove = (event: ReactPointerEvent<HTMLDivElement>, cancel = false) => {
        const move = activeMove.current
        if (!move || move.pointerId !== event.pointerId) return
        const preview = dragPreviewRef.current
        if (!cancel && move.hasMoved) {
            suppressAppointmentClick.current = move.appointmentId
            window.setTimeout(() => { suppressAppointmentClick.current = null }, 0)
            if (preview?.appointmentId === move.appointmentId) {
                onMoveAppointment(move.appointmentId, preview.start, preview.end)
                setSelectedCluster(null)
            } else {
                onInvalidSelection("Не получилось перенести сеанс. Отпустите его внутри рабочего времени выбранного дня.")
            }
        }
        activeMove.current = null
        dragPreviewRef.current = null
        setDraggedAppointmentId(null)
        setDragPreview(null)
    }

    const previewAppointment = dragPreview
        ? appointments.find((appointment) => appointment.id === dragPreview.appointmentId)
        : undefined

    return (
        <>
        <div
            className="h-full overflow-x-auto overflow-y-hidden bg-white"
            ref={gridRootRef}
            onLostPointerCapture={(event) => finishMove(event, true)}
            onPointerCancel={(event) => finishMove(event, true)}
            onPointerMove={handleMovePointer}
            onPointerUp={(event) => {
                if (activeMove.current?.pointerId === event.pointerId) handleMovePointer(event)
                finishMove(event)
            }}
        >
            <div className="flex h-full min-w-245 flex-col">
                <div
                    className="sticky top-0 z-20 grid shrink-0 grid-cols-[58px_repeat(7,minmax(0,1fr))] gap-x-px border-b border-slate-200 bg-slate-200"
                    ref={headerRef}>
                    <div
                        className="flex items-end justify-center bg-white pb-3 text-[10px] font-medium uppercase tracking-wide text-slate-400">
                        {timezone}
                    </div>
                    {days.map((day) => {
                        const isToday = currentTime !== null && formatDateKey(day) === formatDateKey(currentTime)
                        const isSelected = formatDateKey(day) === formatDateKey(selectedDay)
                        const isClosed = !workDayForDate(workWeek, day)?.open
                        return (
                            <div className={`flex h-[76px] flex-col items-center justify-center gap-1 ${isClosed ? "bg-slate-100" : "bg-white"}`}
                                 key={formatDateKey(day)}>
                <span
                    className={`text-[11px] font-medium uppercase tracking-wider ${isToday ? "text-blue-600" : "text-slate-500"}`}>
                  {weekdayFormatter.format(day).replace(".", "")}
                </span>
                                <Button aria-label={`Выбрать ${formatDateKey(day)}`}
                                        className={`size-10 rounded-full p-0 text-xl font-medium tabular-nums ${isToday ? "bg-blue-600 text-white shadow-md shadow-blue-200 hover:bg-blue-700" : isSelected ? "bg-blue-100 text-blue-800 ring-2 ring-blue-300 hover:bg-blue-200" : "text-slate-800 hover:bg-slate-100"}`}
                                        onClick={() => onSelectDay(day)} type="button" variant="ghost">
                                    {day.getDate()}
                                </Button>
                                {isClosed && <span className="text-[10px] text-slate-500">Выходной</span>}
                            </div>
                        )
                    })}
                </div>

                <div className="min-h-0 flex-1 overflow-hidden" ref={viewportRef}>
                <div ref={contentRef} className="grid grid-cols-[58px_repeat(7,minmax(0,1fr))] gap-x-px bg-slate-200" style={{ minHeight: hours.length * hourHeight }}>
                    <div className="relative grid bg-white" style={{ gridTemplateRows: `repeat(${hours.length}, ${hourHeight - 1}px)`, rowGap: 1, paddingBottom: 1 }}>
                        {hours.map((hour) => (
                            <div
                                className="relative text-right"
                                key={hour}
                                style={{minHeight: hourHeight - 1}}
                            >
                <span className={`absolute right-2 text-[11px] tabular-nums text-slate-400 ${hour === displayStartHour ? "top-1" : "-top-2.5"}`}>
                  {String(hour).padStart(2, "0")}:00
                </span>
                            </div>
                        ))}
                        <span className="absolute right-2 bottom-1 text-[11px] tabular-nums text-slate-400">{displayEndHour === 24 ? "23:59" : `${String(displayEndHour).padStart(2, "0")}:00`}</span>
                    </div>

                    {days.map((day) => {
                        const dayKey = formatDateKey(day)
                        const dayRule = workDayForDate(workWeek, day)
                        const dayStart = new Date(day)
                        dayStart.setHours(displayStartHour, 0, 0, 0)
                        const dayEnd = new Date(day)
                        dayEnd.setHours(displayEndHour, 0, 0, 0)
                        const dayAppointments = appointments.filter((appointment) => {
                            const start = new Date(appointment.startAt)
                            const end = new Date(appointment.endAt)
                            return start < dayEnd && end > dayStart
                        })
                        const {layouts: appointmentLayouts, crowdedGroups} = layoutOverlappingAppointments(dayAppointments)
                        const crowdedIds = new Set(crowdedGroups.map((group) => group.id))
                        const isToday = currentTime !== null && dayKey === formatDateKey(currentTime)

                        return (
                            <div
                                className="relative grid grid-flow-row bg-slate-200"
                                data-calendar-day={dayKey}
                                onDragOver={draftMode && !draftMode.isBusy ? (event) => {
                                    if (event.dataTransfer.types.includes("application/x-clinic-draft-remainder")) {
                                        event.preventDefault()
                                        event.dataTransfer.dropEffect = "move"
                                    }
                                } : undefined}
                                onDrop={draftMode && !draftMode.isBusy ? (event) => {
                                    const key = event.dataTransfer.getData("application/x-clinic-draft-remainder")
                                    if (!key) return
                                    event.preventDefault()
                                    const minutes = displayStartHour * 60 + Math.floor((event.clientY - event.currentTarget.getBoundingClientRect().top) / hourHeight * 60 / timeStepMinutes) * timeStepMinutes
                                    if (minutes < displayStartHour * 60 || minutes >= displayEndHour * 60) return
                                    const start = new Date(day)
                                    start.setHours(0, minutes, 0, 0)
                                    draftMode.onDropRemainder(key, start)
                                } : undefined}
                                key={dayKey}
                                style={{gridTemplateRows: `repeat(${hours.length}, ${hourHeight - 1}px)`, rowGap: 1, paddingBottom: 1}}
                                onPointerDown={(event) => {
                                    if (draftMode) return
                                    if (!(event.target instanceof HTMLElement) || !event.target.closest("[data-calendar-slot]")) return
                                    const slot = event.target.closest<HTMLElement>("[data-calendar-slot]")
                                    const slotMinutes = Number(slot?.dataset.calendarSlot)
                                    if (!Number.isFinite(slotMinutes) || !slot) return
                                    const slotBounds = slot.getBoundingClientRect()
                                    const minutes = slotMinutes + Math.round(((event.clientY - slotBounds.top) / hourHeight) * 60 / timeStepMinutes) * timeStepMinutes
                                    selectionOrigin.current = {dayKey, minutes, y: event.clientY, pointerId: event.pointerId}
                                    slot?.setPointerCapture(event.pointerId)
                                }}
                                onPointerMove={(event) => {
                                    const origin = selectionOrigin.current
                                    if (!origin || origin.dayKey !== dayKey || origin.pointerId !== event.pointerId) return
                                    if (Math.abs(event.clientY - origin.y) < 6) return
                                    const bounds = event.currentTarget.getBoundingClientRect()
                                    const minutes = Math.max(displayStartHour * 60, Math.min(displayEndHour * 60, displayStartHour * 60 + Math.round(((event.clientY - bounds.top) / hourHeight) * 60 / timeStepMinutes) * timeStepMinutes))
                                    const startMinutes = Math.min(origin.minutes, minutes)
                                    setSelection({dayKey, startMinutes, endMinutes: Math.max(startMinutes + 30, origin.minutes, minutes)})
                                }}
                                onPointerUp={(event) => {
                                    const origin = selectionOrigin.current
                                    if (!origin || origin.dayKey !== dayKey || origin.pointerId !== event.pointerId) return
                                    const bounds = event.currentTarget.getBoundingClientRect()
                                    const minutes = Math.max(displayStartHour * 60, Math.min(displayEndHour * 60, displayStartHour * 60 + Math.round(((event.clientY - bounds.top) / hourHeight) * 60 / timeStepMinutes) * timeStepMinutes))
                                    const startMinutes = Math.min(origin.minutes, minutes)
                                    const endMinutes = Math.max(startMinutes + 30, origin.minutes, minutes)
                                    const dragged = Math.abs(event.clientY - origin.y) >= 6
                                    selectionOrigin.current = null
                                    setSelection(null)
                                    if (!dragged) return
                                    ignoreNextSlotClick.current = true
                                    window.setTimeout(() => { ignoreNextSlotClick.current = false }, 0)
                                    const start = new Date(day)
                                    start.setHours(0, startMinutes, 0, 0)
                                    const end = new Date(day)
                                    end.setHours(0, endMinutes, 0, 0)
                                    if (!canScheduleAt(workWeek, start, end)) {
                                        onInvalidSelection("В это время организация закрыта или действует перерыв. Проверьте её график в настройках.")
                                        return
                                    }
                                    onSelectTime(
                                        start,
                                        end,
                                        new DOMRect(
                                            bounds.left,
                                            bounds.top + ((startMinutes - displayStartHour * 60) / 60) * hourHeight,
                                            bounds.width,
                                            Math.max(1, ((endMinutes - startMinutes) / 60) * hourHeight),
                                        ),
                                    )
                                }}
                                onPointerCancel={(event) => {
                                    if (selectionOrigin.current?.pointerId !== event.pointerId) return
                                    selectionOrigin.current = null
                                    setSelection(null)
                                }}
                                onLostPointerCapture={(event) => {
                                    if (selectionOrigin.current?.pointerId !== event.pointerId) return
                                    selectionOrigin.current = null
                                    setSelection(null)
                                }}
                            >
                                {hours.map((hour) => {
                                    const slot = new Date(day)
                                    slot.setHours(hour, 0, 0, 0)
                                    const slotMinutes = hour * 60
                                    const unavailable = draftMode ? draftMode.isBusy : !Array.from({length: Math.ceil(60 / timeStepMinutes)}, (_, index) => {
                                        const start = new Date(slot)
                                        start.setMinutes(index * timeStepMinutes)
                                        return canScheduleAt(workWeek, start, new Date(start.getTime() + 50 * 60_000))
                                    }).some(Boolean)
                                    return (
                                        <Button
                                            data-calendar-slot={slotMinutes}
                                            aria-label={`${draftMode ? "Выбрать время" : "Создать запись"}: ${dayKey}, ${timeLabel(slot)}`}
                                            className={`block w-full rounded-none border-0 text-left transition-colors ${unavailable ? "cursor-not-allowed bg-slate-50 disabled:opacity-100" : "bg-white hover:bg-blue-50/70"}`}
                                            disabled={unavailable}
                                            key={hour}
                                            onClick={(event) => {
                                                if (ignoreNextSlotClick.current) {
                                                    ignoreNextSlotClick.current = false
                                                    return
                                                }
                                                const bounds = event.currentTarget.getBoundingClientRect()
                                                const offset = Math.max(0, Math.min(59, (event.clientY - bounds.top) / bounds.height * 60))
                                                const minutes = Math.floor(offset / timeStepMinutes) * timeStepMinutes
                                                const selected = new Date(slot)
                                                selected.setMinutes(minutes)
                                                if (!draftMode && !canScheduleAt(workWeek, selected, new Date(selected.getTime() + 50 * 60_000))) {
                                                    onInvalidSelection("Выберите время в рабочие часы без перерывов.")
                                                    return
                                                }
                                                onSelectTime(selected, undefined, bounds)
                                            }}
                                            style={{height: "100%"}}
                                            type="button"
                                            variant="ghost"
                                        />
                                    )
                                })}

                                {selection?.dayKey === dayKey && (
                                    <div
                                        className="pointer-events-none absolute z-30 overflow-hidden rounded-lg bg-blue-100/95 px-2 py-1 text-xs text-blue-950"
                                        style={{top: (selection.startMinutes - displayStartHour * 60) * hourHeight / 60, height: Math.max(28, (selection.endMinutes - selection.startMinutes) * hourHeight / 60), left: 5, right: 5}}
                                    >
                                        <strong className="block truncate">Новая запись</strong>
                                        <span>{String(Math.floor(selection.startMinutes / 60)).padStart(2, "0")}:{String(selection.startMinutes % 60).padStart(2, "0")} – {String(Math.floor(selection.endMinutes / 60)).padStart(2, "0")}:{String(selection.endMinutes % 60).padStart(2, "0")}</span>
                                    </div>
                                )}

                                {dayRule?.open && dayRule.breaks.map((item) => {
                                    const begin = clockMinutes(item.start)
                                    const finish = clockMinutes(item.end)
                                    const visibleBegin = Math.max(begin, displayStartHour * 60)
                                    const visibleEnd = Math.min(finish, displayEndHour * 60)
                                    if (visibleBegin >= visibleEnd) return null
                                    return (
                                        <div aria-label={`${item.name}: ${item.start}–${item.end}`} className="pointer-events-none absolute z-[5] overflow-hidden rounded-md bg-teal-100 px-1.5 py-1 text-xs text-teal-950" key={item.id}
                                            style={{top: (visibleBegin - displayStartHour * 60) / 60 * hourHeight + 2, height: Math.max(1, (visibleEnd - visibleBegin) / 60 * hourHeight - 4), left: 3, right: 3}}>
                                            <strong className="block truncate">{item.name}</strong>
                                            <span className="block truncate tabular-nums">{item.start}–{item.end}</span>
                                        </div>
                                    )
                                })}
                                {!dayRule?.open && <div className="pointer-events-none absolute inset-0 z-[4] flex items-center justify-center bg-slate-100/65"><span className="-rotate-90 text-xs font-medium text-slate-400">Выходной</span></div>}

                                {dayAppointments.map((appointment) => {
                                    const start = new Date(appointment.startAt)
                                    const end = new Date(appointment.endAt)
                                    const visibleStart = start < dayStart ? dayStart : start
                                    const visibleEnd = end > dayEnd ? dayEnd : end
                                    if (visibleEnd <= visibleStart) return null
                                    const startMinutes = visibleStart.getHours() * 60 + visibleStart.getMinutes()
                                    const endMinutes =
                                        visibleEnd.getTime() === dayEnd.getTime()
                                            ? displayEndHour * 60
                                            : visibleEnd.getHours() * 60 + visibleEnd.getMinutes()
                                    const top = Math.max(
                                        0,
                                        ((startMinutes - displayStartHour * 60) / 60) * hourHeight,
                                    )
                                    const bottom = Math.min(
                                        (displayEndHour - displayStartHour) * hourHeight,
                                        ((endMinutes - displayStartHour * 60) / 60) * hourHeight,
                                    )
                                    const height = Math.max(26, bottom - top - 3)
                                    const layout = appointmentLayouts.get(appointment.id) ?? {
                                        column: 0,
                                        columns: 1,
                                        groupId: appointment.id,
                                    }
                                    if (crowdedIds.has(layout.groupId)) return null
                                    const width = 100 / layout.columns

                                    const isMoving = draggedAppointmentId === appointment.id && dragPreview?.appointmentId === appointment.id
                                    const displayedStart = isMoving ? dragPreview.start : visibleStart
                                    const displayedEnd = isMoving ? dragPreview.end : visibleEnd
                                    const hasPatientColor = appointment.patientNumber !== undefined
                                    const isRelaxing = (appointment.procedureId && relaxingProcedureIds.has(appointment.procedureId)) || (appointment.generatedByPlanner && appointment.color === "teal")
                                    return (
                                        <Button
                                            aria-hidden={isMoving || undefined}
                                            className={`calendar-appointment-card absolute z-10 group flex-col items-start justify-start touch-none overflow-hidden rounded-lg border-0 px-2 py-1 text-left text-xs transition ${isRelaxing ? "bg-teal-100 text-teal-950 ring-2 ring-inset ring-teal-500 hover:bg-teal-200" : hasPatientColor ? "text-slate-950 hover:brightness-95" : eventColors[appointment.color]} ${appointment.status === "cancelled" ? "opacity-60 grayscale" : "cursor-grab active:cursor-grabbing"} ${isMoving ? "invisible" : ""}`}
                                            key={appointment.id}
                                            data-appointment-card
                                            onPointerDown={(event) => beginAppointmentGesture(event, appointment, "move", start < dayStart ? (dayStart.getTime() - start.getTime()) / 60_000 : 0)}
                                            onClick={(event) => {
                                                if (suppressAppointmentClick.current === appointment.id) {
                                                    event.preventDefault()
                                                    event.stopPropagation()
                                                    suppressAppointmentClick.current = null
                                                    return
                                                }
                                                event.stopPropagation()
                                                onSelectAppointment(appointment)
                                            }}
                                            style={{top, height, left: `calc(${layout.column * width}% + 4px)`, width: `calc(${width}% - 8px)`, ...(hasPatientColor && !isRelaxing ? getPatientColorStyle(appointment.patientNumber!) : {})}}
                                            type="button"
                                            variant="ghost"
                                        >
                                            <span className="calendar-appointment-content">
                                                <AppointmentTitle appointment={appointment}/>
                                                <span className="calendar-appointment-time tabular-nums">
                                                    {timeLabel(displayedStart)} – {timeLabel(displayedEnd)}
                                                </span>
                                                {appointment.room && <span className="block truncate text-[10px] opacity-80">Каб. {appointment.room}</span>}
                                                {draftMode && !draftMode.canEdit(appointment) && <span className="block truncate text-[10px] opacity-80">Только просмотр</span>}
                                            </span>
                                            {!draftMode && appointment.status !== "cancelled" && (
                                                <>
                                                    <span
                                                        aria-hidden="true"
                                                        className="absolute inset-x-0 top-0 z-20 h-2 cursor-ns-resize opacity-0 transition-opacity group-hover:opacity-100 before:absolute before:left-1/2 before:top-1 before:h-0.5 before:w-6 before:-translate-x-1/2 before:rounded-full before:bg-current before:opacity-50 hover:opacity-100"
                                                        onPointerDown={(event) => beginAppointmentGesture(event, appointment, "resize-start")}
                                                    />
                                                    <span
                                                        aria-hidden="true"
                                                        className="absolute inset-x-0 bottom-0 z-20 h-2 cursor-ns-resize opacity-0 transition-opacity group-hover:opacity-100 before:absolute before:bottom-1 before:left-1/2 before:h-0.5 before:w-6 before:-translate-x-1/2 before:rounded-full before:bg-current before:opacity-50 hover:opacity-100"
                                                        onPointerDown={(event) => beginAppointmentGesture(event, appointment, "resize-end")}
                                                    />
                                                </>
                                            )}
                                        </Button>
                                    )
                                })}

                                {crowdedGroups.map((group) => {
                                    const visibleStart = group.start < dayStart ? dayStart : group.start
                                    const visibleEnd = group.end > dayEnd ? dayEnd : group.end
                                    if (visibleEnd <= visibleStart) return null
                                    const startMinute = visibleStart.getHours() * 60 + visibleStart.getMinutes()
                                    const endMinute = visibleEnd.getTime() === dayEnd.getTime()
                                        ? displayEndHour * 60 : visibleEnd.getHours() * 60 + visibleEnd.getMinutes()
                                    const height = Math.max(27, (endMinute - startMinute) * hourHeight / 60 - 4)
                                    return (
                                        <Button
                                            key={group.id}
                                            data-appointment-cluster
                                            aria-label={`${group.appointments.length} сеансов, ${dayKey}, с ${timeLabel(visibleStart)} по ${timeLabel(visibleEnd)}. ${group.appointments.map((appointment) => appointment.title).join("; ")}. Показать список`}
                                            className="absolute z-10 flex-col items-start justify-start overflow-visible rounded-lg border-0 bg-blue-50 px-2 py-1 text-left text-xs text-blue-950 shadow-sm transition-colors hover:bg-blue-100 focus-visible:ring-2 focus-visible:ring-blue-500"
                                            style={{top: (startMinute - displayStartHour * 60) * hourHeight / 60, height, left: 4, right: 4, width: "calc(100% - 8px)"}}
                                            type="button"
                                            variant="ghost"
                                            onClick={(event) => {
                                                event.stopPropagation()
                                                const bounds = event.currentTarget.getBoundingClientRect()
                                                const width = Math.min(336, window.innerWidth - 32)
                                                const left = bounds.right + width + 12 <= window.innerWidth
                                                    ? bounds.right + 8
                                                    : Math.max(16, bounds.left - width - 8)
                                                const top = Math.max(16, Math.min(bounds.top, window.innerHeight - Math.min(440, window.innerHeight - 32)))
                                                setSelectedCluster({day: dayKey, appointments: group.appointments, left, top})
                                            }}
                                        >
                                            <span className="block w-full truncate font-semibold">{group.appointments.length} сеансов</span>
                                            {height >= 48 && <span className="block truncate tabular-nums">{timeLabel(visibleStart)}–{timeLabel(visibleEnd)}</span>}
                                            {height >= 76 && <span className="block truncate text-blue-700">Открыть список</span>}
                                        </Button>
                                    )
                                })}

                                {isToday && isCurrentTimeVisible && (
                                    <div
                                        className="pointer-events-none absolute left-0 right-0 z-10 border-t-2 border-red-500"
                                        style={{top: nowTop}}>
                                        <span className="absolute -left-1 -top-[5px] size-2.5 rounded-full bg-red-500"/>
                                    </div>
                                )}
                            </div>
                        )
                    })}
                </div>
                </div>
            </div>
        </div>
        <AppointmentClusterPanel
            cluster={draftMode && selectedCluster &&
                (!days.some(day => formatDateKey(day) === selectedCluster.day) ||
                    selectedCluster.appointments.some(item => !appointments.some(current => current.id === item.id && current.startAt === item.startAt && current.endAt === item.endAt)))
                ? null : selectedCluster}
            draftMode={draftMode}
            onClose={() => setSelectedCluster(null)}
            onEdit={(appointment) => {
                setSelectedCluster(null)
                onSelectAppointment(appointment)
            }}
            onStartDrag={(event, appointment) => {
                beginAppointmentGesture(event, appointment, "move", 0, 0, gridRootRef.current ?? event.currentTarget)
            }}
            onAssignProcedure={(appointment, day) => {
                setSelectedCluster(null)
                onAssignProcedure(appointment, day)
            }}
            onCreate={() => {
                if (!selectedCluster) return
                const anchor = new DOMRect(selectedCluster.left, selectedCluster.top, 16, 16)
                const afterGroup = new Date(Math.max(...selectedCluster.appointments.map((item) => new Date(item.endAt).getTime())))
                setSelectedCluster(null)
                onSelectTime(afterGroup, undefined, anchor)
            }}
        />
        {dragPreview && previewAppointment && typeof document !== "undefined" && createPortal(
            <div
                aria-hidden="true"
                className={`calendar-appointment-card pointer-events-none fixed z-50 flex flex-col items-start justify-start overflow-hidden rounded-lg border-0 px-2 py-1 text-left text-xs ${(previewAppointment.procedureId && relaxingProcedureIds.has(previewAppointment.procedureId)) || (previewAppointment.generatedByPlanner && previewAppointment.color === "teal") ? "bg-teal-100 text-teal-950 ring-2 ring-inset ring-teal-500" : previewAppointment.patientNumber !== undefined ? "text-slate-950" : eventColors[previewAppointment.color]} ${previewAppointment.status === "cancelled" ? "opacity-60 grayscale" : ""}`}
                style={{
                    top: dragPreview.top,
                    left: dragPreview.left,
                    height: dragPreview.height,
                    width: dragPreview.width,
                    ...(previewAppointment.patientNumber !== undefined && !(previewAppointment.procedureId && relaxingProcedureIds.has(previewAppointment.procedureId)) && !(previewAppointment.generatedByPlanner && previewAppointment.color === "teal") ? getPatientColorStyle(previewAppointment.patientNumber) : {}),
                }}
            >
                <span className="calendar-appointment-content">
                    <AppointmentTitle appointment={previewAppointment}/>
                    <span className="calendar-appointment-time tabular-nums">
                        {timeLabel(dragPreview.start)} – {timeLabel(dragPreview.end)}
                    </span>
                </span>
            </div>,
            document.body,
        )}
        </>
    )
}
