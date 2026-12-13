import assert from "node:assert/strict"
import {getDefaultStart, isAlignedToWorkDay} from "../src/shared/lib/calendar-default-start.ts"
import {canScheduleAt, workDayForDate} from "../src/entities/calendar-settings/model/working-hours.ts"

const monday = new Date(2026, 11, 14, 0, 0, 0, 0)
const makeWeek = ({start = "09:05", end = "17:00", openMonday = true, breaks = []} = {}) =>
  Array.from({length: 7}, (_, index) => ({
    weekday: index + 1,
    open: index === 0 ? openMonday : false,
    start,
    end,
    breaks: index === 0 ? breaks : [],
  }))

const time = (date) => `${String(date.getHours()).padStart(2, "0")}:${String(date.getMinutes()).padStart(2, "0")}`
const find = (week, date, step, currentTime, duration = 50) =>
  getDefaultStart(date, currentTime, week, step, workDayForDate, canScheduleAt, duration)

for (const [step, expected] of [[5, "09:10"], [10, "09:15"], [15, "09:20"], [30, "09:35"]]) {
  const week = makeWeek()
  const result = find(week, monday, step, new Date(2026, 11, 14, 9, 6, 20))
  assert.ok(result, `expected a default start for ${step}-minute grid`)
  assert.equal(time(result), expected, `${step}-minute grid must align relative to the 09:05 workday start`)
}

assert.equal(isAlignedToWorkDay(9 * 60 + 35, 9 * 60 + 5, 30), true)
assert.equal(isAlignedToWorkDay(9 * 60 + 30, 9 * 60 + 5, 30), false)
assert.equal(isAlignedToWorkDay(9 * 60 + 4, 9 * 60 + 5, 5), false)

const breakWeek = makeWeek({start: "09:00", breaks: [{id: "lunch", name: "Перерыв", start: "09:30", end: "10:00"}]})
const afterBreak = find(breakWeek, monday, 15, new Date(2026, 11, 14, 9, 20, 0))
assert.ok(afterBreak)
assert.equal(time(afterBreak), "10:00", "default start must skip unavailable break intervals")

const nextDayWeek = makeWeek({openMonday: false})
nextDayWeek[1] = {...nextDayWeek[1], open: true}
const nextDay = find(nextDayWeek, monday, 15, new Date(2026, 11, 14, 9, 0, 0))
assert.ok(nextDay)
assert.equal(nextDay.getDate(), 15)
assert.equal(time(nextDay), "09:05")

const noSlotWeek = makeWeek({end: "10:00"})
const noSlot = find(noSlotWeek, monday, 30, new Date(2026, 11, 14, 9, 30, 0), 500)
assert.equal(noSlot, null, "must not return a start when the default duration cannot fit")

console.log("calendar default-start grid tests passed (5, 10, 15, 30 minutes, breaks, next day, no slot)")
