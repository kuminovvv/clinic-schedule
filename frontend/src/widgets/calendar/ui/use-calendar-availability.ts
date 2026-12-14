import {useState} from "react"
import type {Appointment} from "@/entities/appointment"
import type {CalendarSettings} from "@/entities/calendar-settings"
import {formatDateTimeLocal, getWeekDays} from "@/shared/lib/calendar-date"
import {findAvailableSlots} from "./availability"
import {parseDateKey} from "./calendar-helpers"
import type {AvailabilityPatientContext, AvailabilitySearch, SlotPreview} from "./calendar-types"
import type {CalendarDialogState, PendingAppointmentMove} from "./use-calendar-actions"

type UseCalendarAvailabilityProps = {
    appointments: Appointment[]
    calendarSettings: CalendarSettings
    selectedDate: Date
    currentTime: Date | null
    timeStepMinutes: number
    isWeekLoading: boolean
    storageError: "read" | "write" | null
    setDialog: (dialog: CalendarDialogState | null) => void
    setSelectedDate: (date: Date) => void
    setSelectedDay: (date: Date) => void
    setSelectedRoom: (room: string | null) => void
    setViewMode: (mode: "day" | "week" | "agenda" | "rooms") => void
    setPendingMove: (move: PendingAppointmentMove) => void
}

export const useCalendarAvailability = (props: UseCalendarAvailabilityProps) => {
    const {
        appointments, calendarSettings, selectedDate, currentTime, timeStepMinutes,
        isWeekLoading, storageError, setDialog,
        setSelectedDate, setSelectedDay, setSelectedRoom, setViewMode, setPendingMove,
    } = props
    const [slotPreview, setSlotPreview] = useState<SlotPreview | null>(null)
    const [availabilitySearch, setAvailabilitySearch] = useState<AvailabilitySearch | null>(null)
    const [pendingAdditionalSession, setPendingAdditionalSession] = useState<SlotPreview | null>(null)

    const possibleIntervals = slotPreview && !isWeekLoading && storageError !== "read" ? getWeekDays(selectedDate).flatMap(day => {
        const durationMinutes = Math.round((new Date(slotPreview.endAt).getTime() - new Date(slotPreview.startAt).getTime()) / 60_000)
        const slots = findAvailableSlots({
            appointments,
            workWeek: calendarSettings.workWeek,
            fromDate: day,
            durationMinutes,
            timeStepMinutes,
            now: currentTime ?? new Date(),
            limit: 300,
            horizonDays: 1,
            target: {
                id: slotPreview.source?.id,
                patientNumber: slotPreview.source ? slotPreview.source.patientNumber : slotPreview.patientNumber,
                sourcePlanDate: slotPreview.source?.sourcePlanDate ?? slotPreview.courseIdentity?.planDate ?? slotPreview.planDate,
                sourcePlanId: slotPreview.source?.sourcePlanId ?? slotPreview.courseIdentity?.planId ?? slotPreview.planId,
                sourceCourseId: slotPreview.source?.sourceCourseId ?? slotPreview.courseIdentity?.courseId,
                room: slotPreview.room,
            },
        })
        const intervals: {startAt: string; endAt: string}[] = []
        for (const slot of slots) {
            const startAt = formatDateTimeLocal(slot.start)
            const endAt = formatDateTimeLocal(slot.end)
            const last = intervals.at(-1)
            if (last && last.endAt >= startAt) last.endAt = endAt
            else intervals.push({startAt, endAt})
        }
        return intervals
    }) : []
    const previewStillAvailable = slotPreview !== null && possibleIntervals.some(interval => interval.startAt <= slotPreview.startAt && interval.endAt >= slotPreview.endAt)

    const openSearch = (search: AvailabilitySearch = {}) => {
        setPendingAdditionalSession(null)
        setDialog(null)
        setSlotPreview(null)
        setAvailabilitySearch(search)
    }
    const showSlot = (startAt: string, endAt: string, room: string, patientNumber?: number, procedureId?: string, patientContext?: AvailabilityPatientContext) => {
        const day = parseDateKey(startAt.slice(0, 10))
        if (!day) return
        setSlotPreview({
            startAt,
            endAt,
            room,
            procedureId,
            source: availabilitySearch?.source,
            patientNumber,
            courseKey: patientContext?.courseKey,
            courseIdentity: patientContext?.courseIdentity,
            planId: patientContext?.planId,
            planDate: patientContext?.planDate,
            arrivalDate: patientContext?.arrivalDate,
            departureDate: patientContext?.departureDate,
            isAdditional: patientContext?.isAdditional,
            requireExplicitCourseSelection: patientContext?.requireExplicitCourseSelection,
        })
        setSelectedDate(day)
        setSelectedDay(day)
        setSelectedRoom(room)
        setViewMode("rooms")
        setAvailabilitySearch(null)
    }
    const openSelectedSlot = (slot: SlotPreview, isAdditional = false) => {
        const day = parseDateKey(slot.startAt.slice(0, 10))
        if (day) {
            setSelectedDate(day)
            setSelectedDay(day)
        }
        setPendingAdditionalSession(null)
        setAvailabilitySearch(null)
        setSlotPreview(null)
        if (slot.source) {
            if (slot.source.startAt.slice(0, 16) === slot.startAt.slice(0, 16) && slot.source.endAt.slice(0, 16) === slot.endAt.slice(0, 16)) return
            setPendingMove({appointment: slot.source, startAt: slot.startAt, endAt: slot.endAt})
        } else {
            setDialog({
                initialStartAt: slot.startAt,
                initialEndAt: slot.endAt,
                initialEntryMode: slot.patientNumber == null ? "event" : "course-session",
                initialRoom: slot.room,
                initialProcedureId: slot.procedureId,
                initialPatientNumber: slot.patientNumber,
                initialCourseKey: slot.courseKey,
                initialCourseIdentity: slot.courseIdentity,
                initialPlanId: slot.planId,
                initialIsAdditional: isAdditional,
                requireExplicitCourseSelection: slot.requireExplicitCourseSelection,
            })
        }
    }
    const chooseSlot = (slot: SlotPreview) => {
        if (!slot.source && slot.isAdditional) {
            setPendingAdditionalSession(slot)
            return
        }
        openSelectedSlot(slot)
    }
    const confirmAdditionalSession = () => {
        if (pendingAdditionalSession) openSelectedSlot(pendingAdditionalSession, true)
    }
    const cancelAdditionalSession = () => setPendingAdditionalSession(null)

    return {slotPreview, setSlotPreview, availabilitySearch, setAvailabilitySearch, pendingAdditionalSession, possibleIntervals, previewStillAvailable, openSearch, showSlot, chooseSlot, confirmAdditionalSession, cancelAdditionalSession}
}
