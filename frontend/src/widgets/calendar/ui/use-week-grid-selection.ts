import {useCallback, useRef, type Dispatch, type MouseEvent as ReactMouseEvent, type PointerEvent as ReactPointerEvent, type SetStateAction} from "react"
import {canScheduleAt, type TimeStepMinutes, type WorkDay} from "@/entities/calendar-settings"
import type {GridSelection, SelectionOrigin} from "./week-grid-types"

type UseWeekGridSelectionProps = {
    displayStartHour: number
    displayEndHour: number
    timeStepMinutes: TimeStepMinutes
    hourHeight: number
    workWeek: WorkDay[]
    setSelection: Dispatch<SetStateAction<GridSelection | null>>
    onSelectTime: (date: Date, endAt: Date | undefined, anchor: DOMRect) => void
    onInvalidSelection: (message: string) => void
}

export const useWeekGridSelection = (props: UseWeekGridSelectionProps) => {
    const {displayStartHour, displayEndHour, timeStepMinutes, hourHeight, workWeek, setSelection, onSelectTime, onInvalidSelection} = props
    const selectionOriginRef = useRef<SelectionOrigin | null>(null)
    const ignoreNextSlotClickRef = useRef(false)

    const onDayPointerDown = useCallback((dayKey: string, event: ReactPointerEvent<HTMLDivElement>) => {
        if (!(event.target instanceof HTMLElement) || !event.target.closest("[data-calendar-slot]")) return
        const slot = event.target.closest<HTMLElement>("[data-calendar-slot]")
        const slotMinutes = Number(slot?.dataset.calendarSlot)
        if (!Number.isFinite(slotMinutes) || !slot) return
        const slotBounds = slot.getBoundingClientRect()
        const minutes = slotMinutes + Math.round(((event.clientY - slotBounds.top) / hourHeight) * 60 / timeStepMinutes) * timeStepMinutes
        selectionOriginRef.current = {dayKey, minutes, y: event.clientY, pointerId: event.pointerId}
        slot.setPointerCapture(event.pointerId)
    }, [hourHeight, timeStepMinutes])

    const onDayPointerMove = useCallback((dayKey: string, event: ReactPointerEvent<HTMLDivElement>) => {
        const origin = selectionOriginRef.current
        if (!origin || origin.dayKey !== dayKey || origin.pointerId !== event.pointerId || Math.abs(event.clientY - origin.y) < 6) return
        const bounds = event.currentTarget.getBoundingClientRect()
        const minutes = Math.max(displayStartHour * 60, Math.min(displayEndHour * 60, displayStartHour * 60 + Math.round(((event.clientY - bounds.top) / hourHeight) * 60 / timeStepMinutes) * timeStepMinutes))
        const startMinutes = Math.min(origin.minutes, minutes)
        setSelection({dayKey, startMinutes, endMinutes: Math.max(startMinutes + 30, origin.minutes, minutes)})
    }, [displayEndHour, displayStartHour, hourHeight, setSelection, timeStepMinutes])

    const onDayPointerUp = useCallback((day: Date, dayKey: string, event: ReactPointerEvent<HTMLDivElement>) => {
        const origin = selectionOriginRef.current
        if (!origin || origin.dayKey !== dayKey || origin.pointerId !== event.pointerId) return
        const bounds = event.currentTarget.getBoundingClientRect()
        const minutes = Math.max(displayStartHour * 60, Math.min(displayEndHour * 60, displayStartHour * 60 + Math.round(((event.clientY - bounds.top) / hourHeight) * 60 / timeStepMinutes) * timeStepMinutes))
        const startMinutes = Math.min(origin.minutes, minutes)
        const endMinutes = Math.max(startMinutes + 30, origin.minutes, minutes)
        const dragged = Math.abs(event.clientY - origin.y) >= 6
        selectionOriginRef.current = null
        setSelection(null)
        if (!dragged) return
        ignoreNextSlotClickRef.current = true
        window.setTimeout(() => {ignoreNextSlotClickRef.current = false}, 0)
        const start = new Date(day)
        start.setHours(0, startMinutes, 0, 0)
        const end = new Date(day)
        end.setHours(0, endMinutes, 0, 0)
        if (!canScheduleAt(workWeek, start, end)) {
            onInvalidSelection("В это время организация закрыта или действует перерыв. Проверьте её график в настройках.")
            return
        }
        onSelectTime(start, end, new DOMRect(bounds.left, bounds.top + ((startMinutes - displayStartHour * 60) / 60) * hourHeight, bounds.width, Math.max(1, ((endMinutes - startMinutes) / 60) * hourHeight)))
    }, [displayEndHour, displayStartHour, hourHeight, onInvalidSelection, onSelectTime, setSelection, timeStepMinutes, workWeek])

    const onDayPointerCancel = useCallback((event: ReactPointerEvent<HTMLDivElement>) => {
        if (selectionOriginRef.current?.pointerId !== event.pointerId) return
        selectionOriginRef.current = null
        setSelection(null)
    }, [setSelection])

    const onSlotClick = useCallback((slot: Date, event: ReactMouseEvent<HTMLButtonElement>) => {
        if (ignoreNextSlotClickRef.current) {
            ignoreNextSlotClickRef.current = false
            return
        }
        const bounds = event.currentTarget.getBoundingClientRect()
        const offset = Math.max(0, Math.min(59, (event.clientY - bounds.top) / bounds.height * 60))
        const minutes = Math.floor(offset / timeStepMinutes) * timeStepMinutes
        const selected = new Date(slot)
        selected.setMinutes(minutes)
        if (!canScheduleAt(workWeek, selected, new Date(selected.getTime() + 50 * 60_000))) {
            onInvalidSelection("Выберите время в рабочие часы без перерывов.")
            return
        }
        onSelectTime(selected, undefined, bounds)
    }, [onInvalidSelection, onSelectTime, timeStepMinutes, workWeek])

    const clearSelection = useCallback(() => {
        selectionOriginRef.current = null
        ignoreNextSlotClickRef.current = false
        setSelection(null)
    }, [setSelection])

    return {onDayPointerDown, onDayPointerMove, onDayPointerUp, onDayPointerCancel, onSlotClick, clearSelection}
}
