import {useEffect, useLayoutEffect, useRef, useState} from "react"
import {workDayForDate} from "@/entities/calendar-settings"
import {formatDateKey, getWeekDays, HOUR_HEIGHT} from "@/shared/lib/calendar-date"
import {Button} from "@/shared/ui/shadcn/button"
import {layoutOverlappingAppointments} from "./week-grid-helpers"
import {useWeekGridDrag} from "./use-week-grid-drag"
import {useWeekGridSelection} from "./use-week-grid-selection"
import {WeekGridDay} from "./week-grid-day"
import {WeekGridOverlays} from "./week-grid-overlays"
import type {WeekGridProps} from "./week-grid-types"

const weekdayFormatter = new Intl.DateTimeFormat("ru-RU", {weekday: "short"})

export const WeekGrid = (props: WeekGridProps) => {
    const {
        viewMode, date, selectedDay, appointments, highlightedSlot, availableIntervals,
        relaxingProcedureIds, currentTime, onSelectTime, onSelectDay, onSelectAppointment,
        onAssignProcedure, onMoveAppointment, onInvalidSelection, timeStepMinutes,
        displayStartHour, displayEndHour, workWeek, viewportRef, contentRef,
    } = props
    const hours = Array.from({length: displayEndHour - displayStartHour}, (_, index) => displayStartHour + index)
    const days = viewMode === "day" ? [selectedDay] : getWeekDays(date)
    const [selection, setSelection] = useState<{dayKey: string; startMinutes: number; endMinutes: number} | null>(null)
    const headerRef = useRef<HTMLDivElement | null>(null)
    const [visibleGridHeight, setVisibleGridHeight] = useState(0)
    const hourHeight = visibleGridHeight > 0 ? Math.max(48, visibleGridHeight / hours.length) : HOUR_HEIGHT
    const {onDayPointerDown, onDayPointerMove, onDayPointerUp, onDayPointerCancel, onSlotClick, clearSelection} = useWeekGridSelection({
        displayStartHour,
        displayEndHour,
        timeStepMinutes,
        hourHeight,
        workWeek,
        setSelection,
        onSelectTime,
        onInvalidSelection,
    })
    const {
        draggedAppointmentId,
        dragPreview,
        previewAppointment,
        selectedCluster,
        setSelectedCluster,
        gridRootRef,
        activeMoveRef,
        beginAppointmentGesture,
        handleMovePointer,
        finishMove,
        clearTransientDrag,
        consumeSuppressedAppointmentClick,
    } = useWeekGridDrag({
        appointments,
        days,
        viewMode,
        workWeek,
        displayStartHour,
        timeStepMinutes,
        hourHeight,
        onMoveAppointment,
        onSelectAppointment,
        onInvalidSelection,
    })

    useLayoutEffect(() => {
        const root = gridRootRef.current
        const header = headerRef.current
        const viewport = viewportRef.current
        if (!root || !header || !viewport) return
        const measure = () => {
            const available = Math.max(viewport.clientHeight, root.clientHeight - header.offsetHeight)
            setVisibleGridHeight(previous => previous === available ? previous : available)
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
    }, [gridRootRef, viewportRef])

    useEffect(() => {
        const clearTransientInteractions = () => {
            clearTransientDrag()
            clearSelection()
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
    }, [clearSelection, clearTransientDrag])

    const appointmentsForDay = (day: Date) => {
        const start = new Date(day)
        start.setHours(displayStartHour, 0, 0, 0)
        const end = new Date(day)
        end.setHours(displayEndHour, 0, 0, 0)
        return appointments.filter(item => new Date(item.startAt) < end && new Date(item.endAt) > start)
    }
    const isCompactDay = (day: Date) => viewMode === "week" && !workDayForDate(workWeek, day)?.open && appointmentsForDay(day).length === 0
    const dayLayouts = viewMode === "day" ? layoutOverlappingAppointments(appointmentsForDay(selectedDay)).layouts : null
    const maxDayLanes = dayLayouts ? Math.max(1, ...Array.from(dayLayouts.values(), layout => layout.columns)) : 1
    const gridColumns = `58px ${days.map(day => isCompactDay(day) ? "minmax(64px, 0.38fr)" : "minmax(0, 1fr)").join(" ")}`
    const gridMinWidth = viewMode === "day" ? 58 + maxDayLanes * 152 : 58 + days.reduce((sum, day) => sum + (isCompactDay(day) ? 64 : 140), 0)
    const timezone = currentTime === null ? "" : new Intl.DateTimeFormat("ru-RU", {timeZoneName: "short"})
        .formatToParts(date).find(part => part.type === "timeZoneName")?.value ?? ""
    const nowMinutes = currentTime ? currentTime.getHours() * 60 + currentTime.getMinutes() : -1
    const isCurrentTimeVisible = currentTime !== null && nowMinutes >= displayStartHour * 60 && nowMinutes < displayEndHour * 60
    const nowTop = ((nowMinutes - displayStartHour * 60) / 60) * hourHeight

    return <>
        <div
            className="h-full overflow-x-auto overflow-y-hidden bg-white"
            ref={gridRootRef}
            onLostPointerCapture={event => finishMove(event, true)}
            onPointerCancel={event => finishMove(event, true)}
            onPointerMove={handleMovePointer}
            onPointerUp={event => {
                if (activeMoveRef.current?.pointerId === event.pointerId) handleMovePointer(event)
                finishMove(event)
            }}
        >
            <div className="flex h-full flex-col" style={{minWidth: gridMinWidth}}>
                <div className="sticky top-0 z-20 grid shrink-0 gap-x-px border-b border-slate-200 bg-slate-200" ref={headerRef} style={{gridTemplateColumns: gridColumns}}>
                    <div className="sticky left-0 z-30 flex items-end justify-center bg-white pb-3 text-[10px] font-medium uppercase tracking-wide text-slate-400">{timezone}</div>
                    {days.map(day => {
                        const isToday = currentTime !== null && formatDateKey(day) === formatDateKey(currentTime)
                        const isSelected = formatDateKey(day) === formatDateKey(selectedDay)
                        const isClosed = !workDayForDate(workWeek, day)?.open
                        return <div className={`flex h-[76px] flex-col items-center justify-center gap-1 ${isClosed ? "bg-slate-100" : "bg-white"}`} key={formatDateKey(day)}>
                            <span className={`text-[11px] font-medium uppercase tracking-wider ${isToday ? "text-blue-600" : "text-slate-500"}`}>{weekdayFormatter.format(day).replace(".", "")}</span>
                            <Button aria-label={`Выбрать ${formatDateKey(day)}`} className={`size-10 rounded-full p-0 text-xl font-medium tabular-nums ${isToday ? "bg-blue-600 text-white shadow-md shadow-blue-200 hover:bg-blue-700" : isSelected ? "bg-blue-100 text-blue-800 ring-2 ring-blue-300 hover:bg-blue-200" : "text-slate-800 hover:bg-slate-100"}`} onClick={() => onSelectDay(day)} type="button" variant="ghost">{day.getDate()}</Button>
                            {isClosed && <span className="text-[10px] text-slate-500">Выходной</span>}
                        </div>
                    })}
                </div>
                <div className="min-h-0 flex-1 overflow-hidden" ref={viewportRef}>
                    <div className="grid gap-x-px bg-slate-200" ref={contentRef} style={{minHeight: hours.length * hourHeight, gridTemplateColumns: gridColumns}}>
                        <div className="sticky left-0 z-20 grid bg-white" style={{gridTemplateRows: `repeat(${hours.length}, ${hourHeight - 1}px)`, rowGap: 1, paddingBottom: 1}}>
                            {hours.map(hour => <div className="relative text-right" key={hour} style={{minHeight: hourHeight - 1}}>
                                <span className={`absolute right-2 text-[11px] tabular-nums text-slate-400 ${hour === displayStartHour ? "top-1" : "-top-2.5"}`}>{String(hour).padStart(2, "0")}:00</span>
                            </div>)}
                            <span className="absolute right-2 bottom-1 text-[11px] tabular-nums text-slate-400">{displayEndHour === 24 ? "23:59" : `${String(displayEndHour).padStart(2, "0")}:00`}</span>
                        </div>
                        {days.map(day => {
                            const dayKey = formatDateKey(day)
                            const dayRule = workDayForDate(workWeek, day)
                            const dayAppointments = appointmentsForDay(day)
                            const {layouts, crowdedGroups} = layoutOverlappingAppointments(dayAppointments)
                            const isToday = currentTime !== null && dayKey === formatDateKey(currentTime)
                            return <WeekGridDay
                                key={dayKey}
                                day={day}
                                dayRule={dayRule}
                                dayAppointments={dayAppointments}
                                appointmentLayouts={layouts}
                                crowdedGroups={crowdedGroups}
                                hours={hours}
                                hourHeight={hourHeight}
                                viewMode={viewMode}
                                workWeek={workWeek}
                                displayStartHour={displayStartHour}
                                displayEndHour={displayEndHour}
                                timeStepMinutes={timeStepMinutes}
                                availableIntervals={availableIntervals}
                                highlightedSlot={highlightedSlot}
                                selection={selection}
                                maxDayLanes={maxDayLanes}
                                isToday={isToday}
                                nowTop={nowTop}
                                isCurrentTimeVisible={isCurrentTimeVisible}
                                draggedAppointmentId={draggedAppointmentId}
                                dragPreview={dragPreview}
                                relaxingProcedureIds={relaxingProcedureIds}
                                consumeSuppressedAppointmentClick={consumeSuppressedAppointmentClick}
                                beginAppointmentGesture={beginAppointmentGesture}
                                onSelectAppointment={onSelectAppointment}
                                setSelectedCluster={setSelectedCluster}
                                onDayPointerDown={onDayPointerDown}
                                onDayPointerMove={onDayPointerMove}
                                onDayPointerUp={onDayPointerUp}
                                onDayPointerCancel={onDayPointerCancel}
                                onSlotClick={onSlotClick}
                            />
                        })}
                    </div>
                </div>
            </div>
        </div>
        <WeekGridOverlays
            selectedCluster={selectedCluster}
            setSelectedCluster={setSelectedCluster}
            dragPreview={dragPreview}
            previewAppointment={previewAppointment}
            gridRootRef={gridRootRef}
            activeMoveRef={activeMoveRef}
            relaxingProcedureIds={relaxingProcedureIds}
            beginAppointmentGesture={beginAppointmentGesture}
            onSelectAppointment={onSelectAppointment}
            onSelectTime={onSelectTime}
            onAssignProcedure={onAssignProcedure}
        />
    </>
}
