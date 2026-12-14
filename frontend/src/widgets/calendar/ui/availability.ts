import {sameAppointmentScope, type Appointment} from "@/entities/appointment"
import {canScheduleAt, clockMinutes, workDayForDate, type WorkDay} from "@/entities/calendar-settings"
import {addDays, formatDateKey} from "@/shared/lib/calendar-date"

export type AvailableSlot = {start: Date; end: Date}
export type AvailabilityTarget = Pick<Partial<Appointment>, "id" | "patientNumber" | "sourcePlanDate" | "sourcePlanId" | "sourceCourseId" | "room">

export const roomKey = (room?: string) => (room ?? "").trim().toLowerCase()

// Match the existing saveAppointment overlap predicate. A general appointment
// (without a patient) blocks the entire organization, even if a room is named.
export const conflictsWithTarget = (item: Appointment, target: AvailabilityTarget) =>
  item.id !== target.id && item.status !== "cancelled" && (
    target.patientNumber == null || item.patientNumber == null ||
    (target.patientNumber === item.patientNumber && sameAppointmentScope(target, item)) ||
    (roomKey(target.room) !== "" && roomKey(target.room) === roomKey(item.room))
  )

export const findAvailableSlots = ({
  appointments,
  workWeek,
  fromDate,
  durationMinutes,
  timeStepMinutes,
  now = new Date(),
  limit = 8,
  horizonDays = 14,
  target = {},
}: {
  appointments: Appointment[]
  workWeek: WorkDay[]
  fromDate: Date
  durationMinutes: number
  timeStepMinutes: number
  now?: Date
  limit?: number
  horizonDays?: number
  target?: AvailabilityTarget
}): AvailableSlot[] => {
  if (!Number.isInteger(durationMinutes) || durationMinutes < 1 || durationMinutes > 720) return []
  if (!Number.isInteger(timeStepMinutes) || timeStepMinutes < 1) return []
  const activeAppointments = appointments.filter((item) => conflictsWithTarget(item, target)).map(item => ({start: new Date(item.startAt).getTime(), end: new Date(item.endAt).getTime()}))
  const earliest = new Date(Math.max(now.getTime(), fromDate.getTime()))
  const slots: AvailableSlot[] = []

  for (let dayOffset = 0; dayOffset < horizonDays && slots.length < limit; dayOffset += 1) {
    const day = addDays(fromDate, dayOffset)
    const workDay = workDayForDate(workWeek, day)
    if (!workDay?.open) continue

    const opening = clockMinutes(workDay.start)
    const closing = clockMinutes(workDay.end)
    const isToday = formatDateKey(day) === formatDateKey(now)
    const currentMinutes = isToday ? now.getHours() * 60 + now.getMinutes() : opening
    const firstCandidate = Math.ceil(Math.max(opening, currentMinutes) / timeStepMinutes) * timeStepMinutes

    for (let minute = firstCandidate; minute + durationMinutes <= closing && slots.length < limit; minute += timeStepMinutes) {
      const start = new Date(day)
      start.setHours(0, minute, 0, 0)
      if (start < earliest) continue
      const end = new Date(start.getTime() + durationMinutes * 60_000)
      if (!canScheduleAt(workWeek, start, end)) continue

      const overlapsAppointment = activeAppointments.some((appointment) =>
        start.getTime() < appointment.end && end.getTime() > appointment.start,
      )
      if (!overlapsAppointment) slots.push({start, end})
    }
  }

  return slots
}
