import {formatDateKey} from "@/shared/lib/calendar-date"

export const patientFilterTabId = (key: string) => `calendar-patient-tab-${key.replace(/[^a-zA-Z0-9_-]/g, "-")}`

export const parseDateKey = (value?: string) => {
    if (!value || !/^\d{4}-\d{2}-\d{2}$/.test(value)) return null
    const [year, month, day] = value.split("-").map(Number)
    const date = new Date(year, month - 1, day)
    return formatDateKey(date) === value ? date : null
}
