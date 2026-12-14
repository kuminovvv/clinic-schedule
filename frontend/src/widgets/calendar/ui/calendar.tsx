"use client"

import {useState} from "react"
import {useRouter} from "next/navigation"
import {canScheduleAt, workDayForDate} from "@/entities/calendar-settings"
import {formatDateTimeLocal, formatDateKey, startOfWeek} from "@/shared/lib/calendar-date"
import {notify} from "@/shared/lib/notifications"
import {getDefaultStart} from "@/shared/lib/calendar-default-start"
import {roomKey} from "./availability"
import {useCalendarData} from "./use-calendar-data"
import {useCalendarPatientFilter, type PatientFilterOption} from "./use-calendar-patient-filter"
import {useCalendarActions, type CalendarDialogState, type PendingAppointmentMove} from "./use-calendar-actions"
import {useCalendarAvailability} from "./use-calendar-availability"
import {useCalendarPdfExport} from "./use-calendar-pdf-export"
import {useCalendarProcedures} from "./use-relaxing-procedures"
import {parseDateKey} from "./calendar-helpers"
import type {CalendarProps} from "./calendar-types"
import {CalendarContent} from "./calendar-content"

export const Calendar = (props: CalendarProps) => {
    const {initialDateKey, initialAppointments, initialSettings} = props
    const router = useRouter()
    const [selectedDate, setSelectedDate] = useState<Date>(() => parseDateKey(initialDateKey) ?? new Date())
    const [selectedDay, setSelectedDay] = useState<Date>(() => parseDateKey(initialDateKey) ?? new Date())
    const [viewMode, setViewMode] = useState<"day" | "week" | "agenda" | "rooms">("week")
    const [selectedRoom, setSelectedRoom] = useState<string | null>(null)
    const [selectedPatientKey, setSelectedPatientKey] = useState<string | null>(null)
    const [selectedPatientOptionSnapshot, setSelectedPatientOptionSnapshot] = useState<PatientFilterOption | null>(null)
    const [dialog, setDialog] = useState<CalendarDialogState | null>(null)
    const [pendingMove, setPendingMove] = useState<PendingAppointmentMove | null>(null)
    const [clearDialogOpen, setClearDialogOpen] = useState(false)
    const {
        currentTime, appointments, setAppointments, loadedWeek, isAppointmentsLoading,
        calendarSettings, savedPatientNumbers, patientCourses, patientCoursesLoading,
        patientCoursesError, setPatientCoursesReloadVersion, setReloadVersion, storageError,
        setStorageError, invalidateAppointmentsRequest,
    } = useCalendarData({initialDateKey, initialAppointments, initialSettings, selectedDate})
    const {
        patientFilterOptions, selectedPatientOption, assignablePatientNumbers,
        visibleAppointments, selectedPatientContext, filterAppointmentsByPatient,
    } = useCalendarPatientFilter({appointments, patientCourses, savedPatientNumbers, selectedPatientKey, selectedPatientOptionSnapshot})
    const {procedures, isLoading: proceduresLoading, hasError: proceduresError} = useCalendarProcedures()
    const relaxingProcedureIds = new Set(procedures.filter(item => item.isRelaxing).map(item => item.id))
    const rooms = [...new Map([...procedures, ...appointments, {room: selectedRoom ?? ""}]
        .filter(item => roomKey(item.room))
        .map(item => [roomKey(item.room), item.room!.trim()])).values()]
        .sort((first, second) => first.localeCompare(second, "ru", {numeric: true}))
    const {timeStepMinutes} = calendarSettings
    const {
        handleClearSchedule, handleSave, handleAddCourseSession, handleDelete,
        handleMoveAppointment, confirmMoveAppointment, handleDuplicate,
        isClearingSchedule, isMovingAppointment,
    } = useCalendarActions({
        appointments, setAppointments, currentTime, calendarSettings, timeStepMinutes,
        parseDateKey, setSelectedDate, setSelectedDay, setDialog, pendingMove, setPendingMove,
        setClearDialogOpen, setSelectedPatientKey, setSelectedPatientOptionSnapshot,
        setStorageError, setReloadVersion, invalidateAppointmentsRequest,
        refresh: () => router.refresh(),
    })
    const isWeekLoading = isAppointmentsLoading || loadedWeek !== formatDateKey(startOfWeek(selectedDate))
    const {
        slotPreview, setSlotPreview, availabilitySearch, setAvailabilitySearch, pendingAdditionalSession,
        possibleIntervals, previewStillAvailable, openSearch, showSlot, chooseSlot, confirmAdditionalSession, cancelAdditionalSession,
    } = useCalendarAvailability({
        appointments, calendarSettings, selectedDate, currentTime, timeStepMinutes,
        isWeekLoading, storageError, setDialog,
        setSelectedDate, setSelectedDay, setSelectedRoom, setViewMode, setPendingMove,
    })
    const handleCreate = () => {
        if (isWeekLoading || storageError === "read") {
            notify.warning("Расписание не загружено", "Повторите загрузку записей перед созданием новой записи.")
            return
        }
        const now = currentTime ?? new Date()
        const date = selectedDay.toDateString() === now.toDateString() ? now : selectedDay
        const available = getDefaultStart(date, now, calendarSettings.workWeek, timeStepMinutes, workDayForDate, canScheduleAt)
        if (!available) {
            notify.warning("Нет доступного времени", "Проверьте часы работы и перерывы организации в настройках календаря.")
            return
        }
        setDialog({
            initialStartAt: formatDateTimeLocal(available),
            initialPatientNumber: selectedPatientContext.patientNumber,
            initialCourseKey: selectedPatientContext.courseKey,
            initialCourseIdentity: selectedPatientContext.courseIdentity,
            initialPlanId: selectedPatientContext.planId,
            requireExplicitCourseSelection: selectedPatientContext.requireExplicitCourseSelection,
        })
    }
    const {isExportingPdf, printSnapshot, handleExportPdf} = useCalendarPdfExport({
        selectedDate, viewMode, selectedRoom, selectedPatientOption, isWeekLoading,
        storageError, calendarSettings, rooms, filterAppointmentsByPatient,
    })

    return <CalendarContent
        state={{
            selectedDate, selectedDay, viewMode, selectedRoom, appointments, visibleAppointments,
            patientFilterOptions, selectedPatientOption, selectedPatientContext, assignablePatientNumbers,
            procedures, proceduresLoading, proceduresError, relaxingProcedureIds, rooms, calendarSettings, currentTime, isWeekLoading,
            storageError, patientCourses, patientCoursesLoading, patientCoursesError, dialog, pendingMove,
            clearDialogOpen, availabilitySearch, slotPreview, pendingAdditionalSession, possibleIntervals, previewStillAvailable,
            isExportingPdf, isClearingSchedule, isMovingAppointment, printSnapshot,
        }}
        actions={{
            setSelectedDate, setSelectedDay, setViewMode, setSelectedRoom, setSelectedPatientKey,
            setSelectedPatientOptionSnapshot, setDialog, setPendingMove, setClearDialogOpen,
            setAvailabilitySearch, setSlotPreview, setPatientCoursesReloadVersion, setStorageError,
            setReloadVersion, openSearch, showSlot, chooseSlot, confirmAdditionalSession, cancelAdditionalSession, handleCreate, handleExportPdf,
            handleClearSchedule, handleSave, handleAddCourseSession, handleDelete, handleMoveAppointment,
            confirmMoveAppointment, handleDuplicate,
        }}
    />
}
