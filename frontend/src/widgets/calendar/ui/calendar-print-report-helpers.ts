import type {Appointment} from "@/entities/appointment"
import {clockMinutes, workDayForDate, type WorkDay} from "@/entities/calendar-settings"
import {addDays} from "@/shared/lib/calendar-date"
import {roomKey} from "./availability"

type PrintInterval =
    | {kind: "appointment"; start: number; end: number; appointment: Appointment}
    | {kind: "free"; start: number; end: number}
    | {kind: "break"; start: number; end: number; name: string}

export const dateFormatter = new Intl.DateTimeFormat("ru-RU", {day: "2-digit", month: "2-digit", year: "numeric"})
export const weekdayFormatter = new Intl.DateTimeFormat("ru-RU", {weekday: "long", day: "numeric", month: "long"})
export const shortWeekdayFormatter = new Intl.DateTimeFormat("ru-RU", {weekday: "short", day: "numeric", month: "short"})
export const timestampFormatter = new Intl.DateTimeFormat("ru-RU", {day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit"})
export const viewLabels: Record<"day" | "week" | "agenda" | "rooms", string> = {day: "День", week: "Неделя", agenda: "По пациентам", rooms: "По кабинетам"}

export const formatDateLabel = (date: Date) => dateFormatter.format(date)
export const formatTime = (value: number) => {
    const date = new Date(value)
    return `${String(date.getHours()).padStart(2, "0")}:${String(date.getMinutes()).padStart(2, "0")}`
}
export const formatRange = (start: number, end: number) => `${formatTime(start)}–${formatTime(end)}`
export const dateStart = (date: Date) => new Date(date.getFullYear(), date.getMonth(), date.getDate()).getTime()
export const dateEnd = (date: Date) => addDays(date, 1).getTime()
export const appointmentStart = (item: Appointment) => new Date(item.startAt).getTime()
export const appointmentEnd = (item: Appointment) => new Date(item.endAt).getTime()
export const patientLabel = (item: Appointment) => item.patientNumber == null ? "Общая запись" : `Пациент ${item.patientNumber}`
export const appointmentTitle = (item: Appointment) => item.patientNumber == null ? item.title : item.title.replace(`Пациент ${item.patientNumber} · `, "")
export const statusLabel = (item: Appointment) => item.status === "cancelled" ? (item.optional ? "Отменена · дополнительная" : "Отменена") : item.optional ? "Дополнительная" : "Запланирована"
export const sortAppointments = (items: Appointment[]) => [...items].sort((a, b) => appointmentStart(a) - appointmentStart(b) || (a.patientNumber ?? Infinity) - (b.patientNumber ?? Infinity) || a.id.localeCompare(b.id))
export const getPrintRoomNames = (rooms: string[], appointments: Appointment[], roomLabel?: string) => {
    if (roomLabel !== undefined) return [roomLabel]
    const names = new Map<string, string>()
    for (const name of [...rooms, ...appointments.map(item => item.room ?? "")]) {
        const key = roomKey(name)
        if (key && !names.has(key)) names.set(key, name.trim())
    }
    return [...names.values()].sort((a, b) => a.localeCompare(b, "ru", {numeric: true}))
}

export const buildRoomIntervals = (date: Date, room: string, appointments: Appointment[], workWeek: WorkDay[]): PrintInterval[] => {
    const dayStart = dateStart(date)
    const dayEnd = dateEnd(date)
    const rule = workDayForDate(workWeek, date)
    const intervals: PrintInterval[] = []
    if (!rule?.open) {
        return appointments.flatMap(appointment => {
            if (appointment.patientNumber != null && roomKey(appointment.room) !== roomKey(room)) return []
            const start = Math.max(dayStart, appointmentStart(appointment))
            const end = Math.min(dayEnd, appointmentEnd(appointment))
            return start < end ? [{kind: "appointment" as const, start, end, appointment}] : []
        }).sort((a, b) => a.start - b.start)
    }

    const atMinute = (value: string) => dayStart + clockMinutes(value) * 60_000
    const workStart = atMinute(rule.start)
    const workEnd = atMinute(rule.end)
    const breaks = rule.breaks.flatMap(item => {
        const start = atMinute(item.start)
        const end = atMinute(item.end)
        return start < end ? [{kind: "break" as const, start, end, name: item.name}] : []
    })
    const occupied = appointments.flatMap(appointment => {
        if (appointment.status === "cancelled" || (appointment.patientNumber != null && roomKey(appointment.room) !== roomKey(room))) return []
        const start = Math.max(workStart, appointmentStart(appointment))
        const end = Math.min(workEnd, appointmentEnd(appointment))
        return start < end ? [{kind: "appointment" as const, start, end, appointment}] : []
    })
    const cancelled = appointments.flatMap(appointment => {
        if (appointment.status !== "cancelled" || (appointment.patientNumber != null && roomKey(appointment.room) !== roomKey(room))) return []
        const start = Math.max(dayStart, appointmentStart(appointment))
        const end = Math.min(dayEnd, appointmentEnd(appointment))
        return start < end ? [{kind: "appointment" as const, start, end, appointment}] : []
    })
    intervals.push(...breaks, ...occupied, ...cancelled)

    const blockers = [...breaks, ...occupied].sort((a, b) => a.start - b.start || a.end - b.end)
    let cursor = workStart
    for (const blocker of blockers) {
        if (blocker.start > cursor) intervals.push({kind: "free", start: cursor, end: blocker.start})
        cursor = Math.max(cursor, blocker.end)
    }
    if (cursor < workEnd) intervals.push({kind: "free", start: cursor, end: workEnd})
    return intervals.sort((a, b) => a.start - b.start || a.end - b.end || a.kind.localeCompare(b.kind))
}
