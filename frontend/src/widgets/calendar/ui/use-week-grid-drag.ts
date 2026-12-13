import {useCallback, useRef, useState, type PointerEvent as ReactPointerEvent} from "react"
import type {Appointment} from "@/entities/appointment"
import {appointmentsShareSchedulingScope} from "@/entities/appointment"
import {canScheduleAt, clockMinutes, workDayForDate, type TimeStepMinutes, type WorkDay} from "@/entities/calendar-settings"
import {formatDateKey} from "@/shared/lib/calendar-date"
import {type AppointmentMove, type DragPreview} from "./week-grid-helpers"
import type {AppointmentCluster} from "./appointment-cluster-panel"
import type {BeginAppointmentGestureAction} from "./week-grid-types"

type UseWeekGridDragProps = {
    appointments: Appointment[]
    days: Date[]
    viewMode: "day" | "week"
    workWeek: WorkDay[]
    displayStartHour: number
    timeStepMinutes: TimeStepMinutes
    hourHeight: number
    onMoveAppointment: (id: string, start: Date, end: Date) => void
    onSelectAppointment: (appointment: Appointment) => void
    onInvalidSelection: (message: string) => void
}

export const useWeekGridDrag = (props: UseWeekGridDragProps) => {
    const {appointments, days, viewMode, workWeek, displayStartHour, timeStepMinutes, hourHeight, onMoveAppointment, onSelectAppointment, onInvalidSelection} = props
    const [draggedAppointmentId, setDraggedAppointmentId] = useState<string | null>(null)
    const [dragPreview, setDragPreview] = useState<DragPreview | null>(null)
    const [selectedCluster, setSelectedCluster] = useState<AppointmentCluster | null>(null)
    const activeMove = useRef<AppointmentMove | null>(null)
    const dragPreviewRef = useRef<DragPreview | null>(null)
    const suppressAppointmentClick = useRef<string | null>(null)
    const gridRootRef = useRef<HTMLDivElement | null>(null)

    const beginAppointmentGesture = useCallback<BeginAppointmentGestureAction>((event, appointment, mode, hiddenDuration = 0, explicitGrabOffset, captureTarget) => {
        if (appointment.status === "cancelled" || event.button !== 0) return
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
            openOnClick: explicitGrabOffset === undefined,
        }
        ;(captureTarget ?? gridRootRef.current ?? event.currentTarget).setPointerCapture(event.pointerId)
    }, [hourHeight])

    const clearPreview = useCallback(() => {
        dragPreviewRef.current = null
        setDragPreview(null)
    }, [])

    const handleMovePointer = useCallback((event: ReactPointerEvent<HTMLDivElement>) => {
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
            clearPreview()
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
        if (!targetRule?.open || !originalRule || (move.mode !== "move" && targetDayKey !== originalDayKey)) {
            clearPreview()
            return
        }

        const pointerMinutes = displayStartHour * 60 + ((event.clientY - bounds.top) / hourHeight) * 60
        const rawEdgeMinutes = pointerMinutes - move.grabOffsetMinutes
        let start: Date
        let end: Date

        if (move.mode === "resize-start") {
            const previousAppointments = appointments
                .filter((item) => item.id !== appointment.id && item.status !== "cancelled" && appointmentsShareSchedulingScope(appointment, item) && formatDateKey(new Date(item.startAt)) === originalDayKey)
                .map((item) => new Date(item.endAt))
                .filter((itemEnd) => itemEnd.getHours() * 60 + itemEnd.getMinutes() <= originalStartMinutes)
            const lowerBound = Math.max(clockMinutes(originalRule.start), ...previousAppointments.map((itemEnd) => itemEnd.getHours() * 60 + itemEnd.getMinutes()))
            const minimumStart = Math.ceil(lowerBound / timeStepMinutes) * timeStepMinutes
            const maximumStart = Math.floor((originalEndMinutes - timeStepMinutes) / timeStepMinutes) * timeStepMinutes
            if (minimumStart > maximumStart) return clearPreview()
            const snappedStart = Math.round(rawEdgeMinutes / timeStepMinutes) * timeStepMinutes
            const startMinutes = Math.max(minimumStart, Math.min(maximumStart, snappedStart))
            start = new Date(originalStart)
            start.setHours(0, startMinutes, 0, 0)
            end = originalEnd
        } else if (move.mode === "resize-end") {
            const nextAppointments = appointments
                .filter((item) => item.id !== appointment.id && item.status !== "cancelled" && appointmentsShareSchedulingScope(appointment, item) && formatDateKey(new Date(item.startAt)) === originalDayKey)
                .map((item) => new Date(item.startAt))
                .filter((itemStart) => itemStart.getHours() * 60 + itemStart.getMinutes() >= originalEndMinutes)
            const upperBound = Math.min(clockMinutes(originalRule.end), ...nextAppointments.map((itemStart) => itemStart.getHours() * 60 + itemStart.getMinutes()))
            const minimumEnd = Math.ceil((originalStartMinutes + timeStepMinutes) / timeStepMinutes) * timeStepMinutes
            const maximumEnd = Math.floor(upperBound / timeStepMinutes) * timeStepMinutes
            if (minimumEnd > maximumEnd) return clearPreview()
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
        if (!canScheduleAt(workWeek, start, end)) return clearPreview()
        const startMinutes = start.getHours() * 60 + start.getMinutes()
        const previewWidth = viewMode === "day" ? Math.min(220, bounds.width - 8) : bounds.width - 8
        const preview: DragPreview = {
            appointmentId: appointment.id,
            dayKey: targetDayKey,
            start,
            end,
            left: Math.max(bounds.left + 4, Math.min(event.clientX - previewWidth / 2, bounds.right - previewWidth - 4)),
            top: bounds.top + ((startMinutes - displayStartHour * 60) / 60) * hourHeight,
            width: previewWidth,
            height: Math.max(26, ((end.getTime() - start.getTime()) / 60_000) * hourHeight / 60 - 3),
        }
        setDraggedAppointmentId(appointment.id)
        dragPreviewRef.current = preview
        setDragPreview(preview)
    }, [appointments, clearPreview, days, displayStartHour, hourHeight, timeStepMinutes, viewMode, workWeek])

    const finishMove = useCallback((event: ReactPointerEvent<HTMLDivElement>, cancel = false) => {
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
        } else if (!cancel && move.openOnClick) {
            const appointment = appointments.find((item) => item.id === move.appointmentId)
            if (appointment) {
                suppressAppointmentClick.current = move.appointmentId
                window.setTimeout(() => { suppressAppointmentClick.current = null }, 0)
                onSelectAppointment(appointment)
            }
        }
        activeMove.current = null
        clearPreview()
        setDraggedAppointmentId(null)
    }, [appointments, clearPreview, onInvalidSelection, onMoveAppointment, onSelectAppointment])

    const previewAppointment = dragPreview
        ? appointments.find((appointment) => appointment.id === dragPreview.appointmentId)
        : undefined

    const clearTransientDrag = useCallback(() => {
        if (activeMove.current?.hasMoved) {
            suppressAppointmentClick.current = activeMove.current.appointmentId
            window.setTimeout(() => { suppressAppointmentClick.current = null }, 0)
        }
        activeMove.current = null
        clearPreview()
        setDraggedAppointmentId(null)
    }, [clearPreview])

    const consumeSuppressedAppointmentClick = useCallback((appointmentId: string) => {
        if (suppressAppointmentClick.current !== appointmentId) return false
        suppressAppointmentClick.current = null
        return true
    }, [])

    return {
        draggedAppointmentId,
        dragPreview,
        previewAppointment,
        selectedCluster,
        setSelectedCluster,
        gridRootRef,
        activeMoveRef: activeMove,
        beginAppointmentGesture,
        handleMovePointer,
        finishMove,
        clearTransientDrag,
        consumeSuppressedAppointmentClick,
    }
}
