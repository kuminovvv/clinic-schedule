import { Calendar } from "./calendar"
import { getServerData } from "@/shared/api/backend"
import type { Appointment } from "@/entities/appointment"
import type { CalendarSettings } from "@/entities/calendar-settings"
import {parseDraftSummaries} from "@/shared/api/schedule-draft"

const shiftDateKey = (dateKey: string, offset: number) => {
  const [year, month, day] = dateKey.split("-").map(Number)
  const date = new Date(Date.UTC(year, month - 1, day + offset))
  return [date.getUTCFullYear(), String(date.getUTCMonth() + 1).padStart(2, "0"), String(date.getUTCDate()).padStart(2, "0")].join("-")
}

export const CalendarPage = async ({ dateKey }: { dateKey: string }) => {
  const parsedDate = dateKey
  const [year, month, day] = parsedDate.split("-").map(Number)
  const date = new Date(Date.UTC(year, month - 1, day))
  const weekStart = shiftDateKey(parsedDate, -((date.getUTCDay() + 6) % 7))
  const weekEnd = shiftDateKey(weekStart, 7)
  const [appointments, settings, drafts, incomplete] = await Promise.all([
    getServerData<Appointment[]>(`/v1/appointments?from=${weekStart}&to=${weekEnd}`),
    getServerData<CalendarSettings>("/v1/calendar-settings"),
    getServerData<unknown>("/v1/schedule-drafts").then(parseDraftSummaries).catch(() => undefined),
    getServerData<unknown>("/v1/schedule-reports/incomplete").then(parseDraftSummaries).catch(() => undefined),
  ])
  // Reset client-side calendar selection when navigation supplies a new date.
  // Otherwise a previously mounted week and patient filter can hide new cards.
  return <Calendar key={parsedDate} initialAppointments={appointments} initialDateKey={parsedDate} initialSettings={settings} drafts={drafts} incomplete={incomplete}/>
}
