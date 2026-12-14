import {useState} from "react"
import {flushSync} from "react-dom"
import type {Appointment} from "@/entities/appointment"
import type {CalendarSettings} from "@/entities/calendar-settings"
import {addDays, formatDateKey, startOfWeek} from "@/shared/lib/calendar-date"
import {requestBackend} from "@/shared/api/backend-client"
import {notify} from "@/shared/lib/notifications"
import {roomKey} from "./availability"
import type {CalendarPrintSnapshot} from "./calendar-print-report-types"
import type {PatientFilterOption} from "./use-calendar-patient-filter"

type UseCalendarPdfExportProps = {
    selectedDate: Date
    viewMode: "day" | "week" | "agenda" | "rooms"
    selectedRoom: string | null
    selectedPatientOption: PatientFilterOption | null
    isWeekLoading: boolean
    storageError: "read" | "write" | null
    calendarSettings: CalendarSettings
    rooms: string[]
    filterAppointmentsByPatient: (items: Appointment[], option: PatientFilterOption | null) => Appointment[]
}

export const useCalendarPdfExport = (props: UseCalendarPdfExportProps) => {
    const {selectedDate, viewMode, selectedRoom, selectedPatientOption, isWeekLoading, storageError, calendarSettings, rooms, filterAppointmentsByPatient} = props
    const [isExportingPdf, setIsExportingPdf] = useState(false)
    const [printSnapshot, setPrintSnapshot] = useState<CalendarPrintSnapshot | null>(null)

    const handleExportPdf = async () => {
        if (isExportingPdf) return
        if (isWeekLoading || storageError === "read") {
            notify.warning("Расписание не загружено", "Сначала дождитесь загрузки актуальных записей или повторите её.")
            return
        }
        setIsExportingPdf(true)
        const date = new Date(selectedDate)
        const mode = viewMode
        const room = selectedRoom
        const patient = mode === "rooms" ? null : selectedPatientOption
        const fromDate = mode === "day" ? date : startOfWeek(date)
        const toDate = addDays(fromDate, mode === "day" ? 1 : 7)
        const from = formatDateKey(fromDate)
        const to = formatDateKey(toDate)
        const previousTitle = document.title
        let titleRestore: (() => void) | null = null
        try {
            const latestAppointments = await requestBackend<Appointment[]>(`/v1/appointments?from=${from}&to=${to}`, "GET", undefined, {notifyOnError: false})
            if (!latestAppointments) throw new Error("The backend returned no appointment snapshot")
            const scopedAppointments = mode === "rooms"
                ? room === null ? latestAppointments : latestAppointments.filter(item => item.patientNumber == null || roomKey(item.room) === roomKey(room))
                : filterAppointmentsByPatient(latestAppointments, patient)
            const reportAppointments = scopedAppointments
                .filter(item => item.startAt.slice(0, 10) >= from && item.startAt.slice(0, 10) < to)
                .sort((first, second) => first.startAt.localeCompare(second.startAt) || (first.patientNumber ?? Infinity) - (second.patientNumber ?? Infinity) || first.id.localeCompare(second.id))
            const snapshot: CalendarPrintSnapshot = {
                date,
                viewMode: mode,
                patientLabel: patient?.label,
                roomLabel: room ?? undefined,
                appointments: reportAppointments,
                rooms,
                workWeek: calendarSettings.workWeek,
                generatedAt: new Date(),
            }
            const filenamePeriod = mode === "day" ? from : `${from}_${formatDateKey(addDays(toDate, -1))}`
            document.title = `Расписание_${filenamePeriod}`
            titleRestore = () => {
                document.title = previousTitle
                setPrintSnapshot(null)
            }
            window.addEventListener("afterprint", titleRestore, {once: true})
            flushSync(() => setPrintSnapshot(snapshot))
            window.print()
        } catch {
            if (titleRestore) window.removeEventListener("afterprint", titleRestore)
            document.title = previousTitle
            setPrintSnapshot(null)
            notify.warning("Не удалось сформировать PDF", "Не удалось получить актуальное расписание. Повторите попытку.")
        } finally {
            setIsExportingPdf(false)
        }
    }

    return {isExportingPdf, printSnapshot, handleExportPdf}
}
