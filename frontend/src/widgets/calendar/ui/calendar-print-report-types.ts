import type {Appointment} from "@/entities/appointment"
import type {WorkDay} from "@/entities/calendar-settings"

export type CalendarPrintSnapshot = {
    date: Date
    viewMode: "day" | "week" | "agenda" | "rooms"
    patientLabel?: string
    roomLabel?: string
    appointments: Appointment[]
    rooms: string[]
    workWeek: WorkDay[]
    generatedAt: Date
}
