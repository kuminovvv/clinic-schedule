type WorkDayLike = {
  open: boolean
  start: string
  end: string
}

type WorkDayLookup<TWeek> = (week: TWeek, date: Date) => WorkDayLike | undefined
type AvailabilityCheck<TWeek> = (week: TWeek, start: Date, end: Date) => boolean

const clockMinutes = (value: string) => {
  const [hours, minutes] = value.split(":").map(Number)
  return hours * 60 + minutes
}

export const isAlignedToWorkDay = (minutes: number, workStartMinutes: number, timeStepMinutes: number) =>
  Number.isInteger(minutes) && Number.isInteger(workStartMinutes) && Number.isInteger(timeStepMinutes) &&
  timeStepMinutes > 0 && minutes >= workStartMinutes && (minutes - workStartMinutes) % timeStepMinutes === 0

export function getDefaultStart<TWeek>(
  date: Date,
  currentTime: Date,
  week: TWeek,
  timeStepMinutes: number,
  getWorkDay: WorkDayLookup<TWeek>,
  canScheduleAt: AvailabilityCheck<TWeek>,
  durationMinutes = 50,
): Date | null {
  const step = [5, 10, 15, 30].includes(timeStepMinutes) ? timeStepMinutes : 10
  const start = new Date(date)
  const sameDay = start.toDateString() === currentTime.toDateString()
  if (sameDay) start.setTime(currentTime.getTime())
  start.setSeconds(0, 0)

  for (let dayOffset = 0; dayOffset < 14; dayOffset++) {
    const rule = getWorkDay(week, start)
    if (rule?.open) {
      const opening = clockMinutes(rule.start)
      const closing = clockMinutes(rule.end)
      const nowMinutes = start.getHours() * 60 + start.getMinutes() +
        (dayOffset === 0 && sameDay && (currentTime.getSeconds() > 0 || currentTime.getMilliseconds() > 0) ? 1 : 0)
      const earliest = dayOffset === 0 && sameDay ? Math.max(opening, nowMinutes) : opening
      const firstStep = Math.max(0, Math.ceil((earliest - opening) / step))
      for (let minutes = opening + firstStep * step; minutes + durationMinutes <= closing; minutes += step) {
        const candidate = new Date(start)
        candidate.setHours(0, minutes, 0, 0)
        if (canScheduleAt(week, candidate, new Date(candidate.getTime() + durationMinutes * 60_000))) return candidate
      }
    }
    start.setDate(start.getDate() + 1)
    start.setHours(0, 0, 0, 0)
  }
  return null
}
