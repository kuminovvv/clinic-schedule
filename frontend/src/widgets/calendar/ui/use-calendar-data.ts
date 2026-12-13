import {useCallback, useEffect, useRef, useState} from "react"
import type {Appointment} from "@/entities/appointment"
import {CALENDAR_SETTINGS_CHANGE_EVENT, type CalendarSettings} from "@/entities/calendar-settings"
import type {PatientCourseOption} from "@/features/manage-appointment/ui/appointment-dialog"
import {addDays, formatDateKey, startOfWeek} from "@/shared/lib/calendar-date"
import {getClientData, requestBackend} from "@/shared/api/backend-client"

type DayPlanSummary = {patientNumbers: number[]}

type UseCalendarDataProps = {
    initialDateKey: string
    initialAppointments: Appointment[]
    initialSettings: CalendarSettings
    selectedDate: Date
}

const parseDateKey = (value?: string) => {
    if (!value || !/^\d{4}-\d{2}-\d{2}$/.test(value)) return null
    const [year, month, day] = value.split("-").map(Number)
    const date = new Date(year, month - 1, day)
    return formatDateKey(date) === value ? date : null
}

export const useCalendarData = (props: UseCalendarDataProps) => {
    const {initialDateKey, initialAppointments, initialSettings, selectedDate} = props
    const [currentTime, setCurrentTime] = useState<Date | null>(null)
    const [appointments, setAppointments] = useState<Appointment[]>(initialAppointments)
    const [loadedWeek, setLoadedWeek] = useState(() => formatDateKey(startOfWeek(parseDateKey(initialDateKey) ?? new Date())))
    const [isAppointmentsLoading, setIsAppointmentsLoading] = useState(true)
    const [calendarSettings, setCalendarSettings] = useState(initialSettings)
    const [savedPatientNumbers, setSavedPatientNumbers] = useState<number[]>([])
    const [patientCourses, setPatientCourses] = useState<PatientCourseOption[]>([])
    const [patientCoursesLoading, setPatientCoursesLoading] = useState(true)
    const [patientCoursesError, setPatientCoursesError] = useState(false)
    const [patientCoursesReloadVersion, setPatientCoursesReloadVersion] = useState(0)
    const [reloadVersion, setReloadVersion] = useState(0)
    const [storageError, setStorageError] = useState<"read" | "write" | null>(null)
    const settingsRequestSequence = useRef(0)
    const appointmentsRequestSequence = useRef(0)
    const invalidateAppointmentsRequest = useCallback(() => {
        appointmentsRequestSequence.current += 1
    }, [])

    useEffect(() => {
        const frame = window.requestAnimationFrame(() => setCurrentTime(new Date()))
        const intervalId = window.setInterval(() => setCurrentTime(new Date()), 15_000)
        return () => {
            window.cancelAnimationFrame(frame)
            window.clearInterval(intervalId)
        }
    }, [])

    useEffect(() => {
        let active = true
        const refreshSettings = async () => {
            const requestSequence = ++settingsRequestSequence.current
            try {
                const settings = await getClientData<CalendarSettings>("/v1/calendar-settings")
                if (active && requestSequence === settingsRequestSequence.current) setCalendarSettings(settings)
            } catch {
                return
            }
        }

        void refreshSettings()
        window.addEventListener(CALENDAR_SETTINGS_CHANGE_EVENT, refreshSettings)
        return () => {
            active = false
            window.removeEventListener(CALENDAR_SETTINGS_CHANGE_EVENT, refreshSettings)
        }
    }, [])

    useEffect(() => {
        let active = true
        getClientData<DayPlanSummary[]>("/v1/day-plans/index")
            .then((plans) => {
                if (!active) return
                const numbers = [...new Set((plans ?? []).flatMap((plan) => plan.patientNumbers ?? []))]
                    .filter((number) => Number.isInteger(number) && number > 0)
                    .sort((first, second) => first - second)
                setSavedPatientNumbers(numbers)
            })
            .catch(() => {
                if (active) setSavedPatientNumbers([])
            })
        return () => {active = false}
    }, [])

    useEffect(() => {
        let active = true
        void Promise.resolve().then(async () => {
            if (!active) return
            setPatientCoursesLoading(true)
            setPatientCoursesError(false)
            try {
                const courses = await requestBackend<PatientCourseOption[]>("/v1/day-plans/courses", "GET", undefined, {notifyOnError: false})
                if (active) setPatientCourses(courses ?? [])
            } catch {
                if (active) {setPatientCourses([]);setPatientCoursesError(true)}
            } finally {
                if (active) setPatientCoursesLoading(false)
            }
        })
        return () => {active = false}
    }, [patientCoursesReloadVersion])

    useEffect(() => {
        if (!selectedDate) return
        const requestSequence = ++appointmentsRequestSequence.current
        const start = addDays(selectedDate, -((selectedDate.getDay() + 6) % 7))
        const end = addDays(start, 7)
        const from = formatDateKey(start)
        const to = formatDateKey(end)
        void Promise.resolve().then(async () => {
            if (requestSequence !== appointmentsRequestSequence.current) return
            setIsAppointmentsLoading(true)
            setStorageError(null)
            try {
                const loadedAppointments = await getClientData<Appointment[]>(`/v1/appointments?from=${from}&to=${to}`)
                if (requestSequence !== appointmentsRequestSequence.current) return
                setAppointments(loadedAppointments)
                setLoadedWeek(from)
                // The patient filter is independent of the visible week.
                // In a week without their appointments, show an empty schedule
                // instead of silently switching to all patients.
                setStorageError(null)
            } catch {
                if (requestSequence === appointmentsRequestSequence.current) setStorageError("read")
            } finally {
                if (requestSequence === appointmentsRequestSequence.current) setIsAppointmentsLoading(false)
            }
        })
        return () => {
            if (appointmentsRequestSequence.current === requestSequence) appointmentsRequestSequence.current += 1
        }
    }, [selectedDate, reloadVersion])

    return {
        currentTime,
        appointments,
        setAppointments,
        loadedWeek,
        isAppointmentsLoading,
        calendarSettings,
        savedPatientNumbers,
        patientCourses,
        patientCoursesLoading,
        patientCoursesError,
        setPatientCoursesReloadVersion,
        setReloadVersion,
        storageError,
        setStorageError,
        invalidateAppointmentsRequest,
    }
}
