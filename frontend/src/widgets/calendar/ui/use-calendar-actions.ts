import {useState, type Dispatch, type SetStateAction} from "react"
import type {Appointment, AppointmentInput} from "@/entities/appointment"
import {canScheduleAt, type CalendarSettings} from "@/entities/calendar-settings"
import type {CourseSessionInput, PatientCourseIdentity} from "@/features/manage-appointment/ui/appointment-dialog"
import {addDays, formatDateKey, formatDateTimeLocal} from "@/shared/lib/calendar-date"
import {getClientData, sendBackendRequest} from "@/shared/api/backend-client"
import {notify} from "@/shared/lib/notifications"
import {conflictsWithTarget, findAvailableSlots} from "./availability"
import type {PatientFilterOption} from "./use-calendar-patient-filter"

export type CalendarDialogState = {
    initialStartAt: string
    initialEndAt?: string
    initialEntryMode?: "event" | "course-session"
    initialIsAdditional?: boolean
    appointment?: Appointment
    copyFrom?: Appointment
    initialRoom?: string
    initialProcedureId?: string
    initialPatientNumber?: number
    initialCourseKey?: string
    initialCourseIdentity?: PatientCourseIdentity
    initialPlanId?: string
    requireExplicitCourseSelection?: boolean
    anchor?: DOMRect
}

export type PendingAppointmentMove = {appointment: Appointment; startAt: string; endAt: string}

type UseCalendarActionsProps = {
    appointments: Appointment[]
    setAppointments: Dispatch<SetStateAction<Appointment[]>>
    currentTime: Date | null
    calendarSettings: CalendarSettings
    timeStepMinutes: number
    parseDateKey: (value?: string) => Date | null
    setSelectedDate: Dispatch<SetStateAction<Date>>
    setSelectedDay: Dispatch<SetStateAction<Date>>
    setDialog: Dispatch<SetStateAction<CalendarDialogState | null>>
    pendingMove: PendingAppointmentMove | null
    setPendingMove: Dispatch<SetStateAction<PendingAppointmentMove | null>>
    setClearDialogOpen: Dispatch<SetStateAction<boolean>>
    setSelectedPatientKey: Dispatch<SetStateAction<string | null>>
    setSelectedPatientOptionSnapshot: Dispatch<SetStateAction<PatientFilterOption | null>>
    setStorageError: Dispatch<SetStateAction<"read" | "write" | null>>
    setReloadVersion: Dispatch<SetStateAction<number>>
    invalidateAppointmentsRequest: () => void
    refresh: () => void
}

export const useCalendarActions = (props: UseCalendarActionsProps) => {
    const {
        appointments, setAppointments, currentTime, calendarSettings, timeStepMinutes, parseDateKey,
        setSelectedDate, setSelectedDay, setDialog, pendingMove, setPendingMove, setClearDialogOpen,
        setSelectedPatientKey, setSelectedPatientOptionSnapshot, setStorageError, setReloadVersion,
        invalidateAppointmentsRequest, refresh,
    } = props
    const [isClearingSchedule, setIsClearingSchedule] = useState(false)
    const [isMovingAppointment, setIsMovingAppointment] = useState(false)

    const handleClearSchedule = async () => {
        if (isClearingSchedule) return
        setIsClearingSchedule(true)
        invalidateAppointmentsRequest()
        try {
            await sendBackendRequest("/v1/schedules", "DELETE", {confirmation: "CLEAR_ALL_SCHEDULES"})
            setAppointments([])
            setSelectedPatientKey(null)
            setSelectedPatientOptionSnapshot(null)
            setDialog(null)
            setStorageError(null)
            setClearDialogOpen(false)
            notify.success("Расписание очищено", "Все записи и планы пациентов удалены. Каталог процедур сохранён.")
            refresh()
        } catch {
            // Shared API error interceptor already notifies the user.
        } finally {
            setIsClearingSchedule(false)
        }
    }

    const handleSave = async (appointmentInput: AppointmentInput, id?: string) => {
        const appointmentId = id ?? crypto.randomUUID()
        try {
            const saved = await sendBackendRequest<Appointment>(`/v1/appointments/${appointmentId}`, "PUT", {
                ...appointmentInput,
                id: appointmentId,
                generatedByPlanner: id ? appointments.find((item) => item.id === id)?.generatedByPlanner ?? false : false,
            })
            if (!saved) throw new Error("Empty appointment response")
            setAppointments((current) => id ? current.map((item) => item.id === id ? saved : item) : [...current, saved])
            setStorageError(null)
            notify.success(id ? "Запись изменена" : "Запись добавлена", "Изменения сохранены в календаре.")
            setDialog(null)
            const date = parseDateKey(saved.startAt.slice(0, 10))
            if (date) {
                setSelectedDate(date)
                setSelectedDay(date)
            }
            invalidateAppointmentsRequest()
            setReloadVersion((version) => version + 1)
        } catch {
            setStorageError("write")
        }
    }

    const handleAddCourseSession = async (input: CourseSessionInput) => {
        try {
            const saved = await sendBackendRequest<Appointment>("/v1/course-sessions", "POST", input, {notifyOnError: false})
            if (!saved) throw new Error("Empty course session response")
            setAppointments((current) => [...current, saved])
            setStorageError(null)
            notify.success("Процедура добавлена в курс", `Сеанс пациента ${input.patientNumber} сохранён в расписании. Название можно изменить.`)
            const date = parseDateKey(saved.startAt.slice(0, 10))
            if (date) {
                setSelectedDate(date)
                setSelectedDay(date)
            }
            invalidateAppointmentsRequest()
            setReloadVersion((version) => version + 1)
        } catch (error) {
            throw error
        }
    }

    const handleDelete = async (id: string) => {
        try {
            await sendBackendRequest(`/v1/appointments/${id}`, "DELETE")
            setAppointments((current) => current.map((item) => item.id === id ? {...item, status: "cancelled"} : item))
            setStorageError(null)
            notify.success("Запись отменена", "Она больше не учитывается в расписании.")
            setDialog(null)
        } catch {
            setStorageError("write")
        }
    }

    const handleMoveAppointment = async (id: string, start: Date, end: Date) => {
        const existing = appointments.find((item) => item.id === id)
        if (!existing) return
        const isValidTime = canScheduleAt(calendarSettings.workWeek, start, end)
        const hasConflict = appointments.some((appointment) =>
            conflictsWithTarget(appointment, existing) &&
            start < new Date(appointment.endAt) && end > new Date(appointment.startAt),
        )
        if (!isValidTime || hasConflict) {
            notify.warning(
                hasConflict ? "Это время уже занято" : "Время вне рабочего дня",
                hasConflict ? "Выберите свободное время или другой день." : "Выберите рабочий день и время, не пересекающееся с перерывами организации.",
            )
            return
        }
        if (existing.startAt === formatDateTimeLocal(start) && existing.endAt === formatDateTimeLocal(end)) return
        setPendingMove({appointment: existing, startAt: formatDateTimeLocal(start), endAt: formatDateTimeLocal(end)})
    }

    const confirmMoveAppointment = async () => {
        if (!pendingMove || isMovingAppointment) return
        const existing = pendingMove.appointment
        setIsMovingAppointment(true)
        try {
            const saved = await sendBackendRequest<Appointment>(`/v1/appointments/${existing.id}`, "PUT", {
                ...existing,
                startAt: pendingMove.startAt,
                endAt: pendingMove.endAt,
            })
            if (!saved) throw new Error("Empty appointment response")
            setAppointments((current) => current.map((item) => item.id === existing.id ? saved : item))
            setPendingMove(null)
            setStorageError(null)
            invalidateAppointmentsRequest()
            setReloadVersion((version) => version + 1)
            const nextDate = parseDateKey(pendingMove.startAt.slice(0, 10))
            if (nextDate) {
                setSelectedDate(nextDate)
                setSelectedDay(nextDate)
            }
            notify.success("Запись перенесена", "Новое время проверено и сохранено.")
        } catch {
            setStorageError("write")
        } finally {
            setIsMovingAppointment(false)
        }
    }

    const handleDuplicate = async (source: Appointment) => {
        const now = currentTime ?? new Date()
        const sourceStart = new Date(source.startAt)
        const sourceEnd = new Date(source.endAt)
        const durationMinutes = Math.round((sourceEnd.getTime() - sourceStart.getTime()) / 60_000)
        const fromDate = sourceStart > now ? sourceStart : now
        const from = formatDateKey(fromDate)
        const to = formatDateKey(addDays(fromDate, 14))
        let loaded: Appointment[]
        try {
            loaded = await getClientData<Appointment[]>(`/v1/appointments?from=${from}&to=${to}`)
        } catch {
            return
        }
        const slot = findAvailableSlots({
            appointments: loaded,
            workWeek: calendarSettings.workWeek,
            fromDate,
            durationMinutes,
            timeStepMinutes,
            now,
            limit: 1,
            target: {...source, id: undefined},
        })[0]
        if (!slot) {
            notify.warning("Свободное время не найдено", "Копия будет открыта с исходным временем. Выберите другую дату или время вручную.")
            setDialog({initialStartAt: source.startAt, initialEndAt: source.endAt, copyFrom: source})
            return
        }
        setDialog({initialStartAt: formatDateTimeLocal(slot.start), initialEndAt: formatDateTimeLocal(slot.end), copyFrom: source})
    }

    return {
        handleClearSchedule,
        handleSave,
        handleAddCourseSession,
        handleDelete,
        handleMoveAppointment,
        confirmMoveAppointment,
        handleDuplicate,
        isClearingSchedule,
        isMovingAppointment,
    }
}
