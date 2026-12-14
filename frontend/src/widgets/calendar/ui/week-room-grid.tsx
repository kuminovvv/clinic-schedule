import type {Appointment} from "@/entities/appointment"
import {clockMinutes, workDayForDate, type WorkDay} from "@/entities/calendar-settings"
import {addDays, formatDateKey, formatDateTimeLocal, getWeekDays} from "@/shared/lib/calendar-date"
import {roomKey} from "./availability"

type Props = {
    date: Date
    appointments: Appointment[]
    rooms: string[]
    workWeek: WorkDay[]
    onSelectRoom: (room: string, day?: Date) => void
    onSelectAppointment: (appointment: Appointment) => void
    onFindSlot: (room: string, day: Date, startAt: string, endAt: string) => void
}

type Interval = {start: number; end: number}
type RoomInterval = Interval & (
    {kind: "free"} |
    {kind: "break"; name: string; id: string} |
    {kind: "occupied"; appointment: Appointment}
)
type TimedAppointment = Interval & {appointment: Appointment}
type RoomDay = {
    date: Date
    key: string
    start: number
    end: number
    work: Interval | null
    breaks: Extract<RoomInterval, {kind: "break"}>[]
    appointments: TimedAppointment[]
    compact: boolean
}

const weekday = new Intl.DateTimeFormat("ru-RU", {weekday: "short", day: "numeric", month: "short"})
const localTime = (time: number, dayEnd: number) => time === dayEnd ? "24:00" : formatDateTimeLocal(new Date(time)).slice(11)
const rangeLabel = (interval: Interval, dayEnd: number) => `${localTime(interval.start, dayEnd)}–${localTime(interval.end, dayEnd)}`

const atMinute = (day: Date, value: string) => {
    const time = new Date(day)
    time.setHours(0, clockMinutes(value), 0, 0)
    return time.getTime()
}

const clip = (interval: Interval, bounds: Interval): Interval | null => {
    const start = Math.max(interval.start, bounds.start)
    const end = Math.min(interval.end, bounds.end)
    return start < end ? {start, end} : null
}

// Keep overlapping blockers separate for editing, but subtract their union from working time.
const getFreeIntervals = (work: Interval, blocked: Interval[]): RoomInterval[] => {
    const sorted = blocked.flatMap(item => {
        const intersection = clip(item, work)
        return intersection ? [intersection] : []
    }).sort((a, b) => a.start - b.start || a.end - b.end)
    const result: RoomInterval[] = []
    let cursor = work.start
    for (const item of sorted) {
        if (item.start > cursor) result.push({kind: "free", start: cursor, end: item.start})
        cursor = Math.max(cursor, item.end)
    }
    if (cursor < work.end) result.push({kind: "free", start: cursor, end: work.end})
    return result
}

const getRoomIntervals = (day: RoomDay, key: string): RoomInterval[] => {
    const occupied: RoomInterval[] = day.appointments
        .filter(item => item.appointment.patientNumber == null || roomKey(item.appointment.room) === key)
        .map(item => ({...item, kind: "occupied"}))
    const blocked = [...day.breaks, ...occupied]
    // Closed days may still contain historical or exceptional appointments.
    return [...blocked, ...(day.work ? getFreeIntervals(day.work, blocked) : [])]
        .sort((a, b) => a.start - b.start || a.end - b.end)
}

const buildDay = (date: Date, workWeek: WorkDay[], appointments: TimedAppointment[]): RoomDay => {
    const start = date.getTime()
    const end = addDays(date, 1).getTime()
    const rule = workDayForDate(workWeek, date)
    const opening = rule?.open ? atMinute(date, rule.start) : NaN
    const closing = rule?.open ? atMinute(date, rule.end) : NaN
    const work = opening < closing ? clip({start: opening, end: closing}, {start, end}) : null
    const breaks = work && rule ? rule.breaks.flatMap((item) => {
        const range = clip({start: atMinute(date, item.start), end: atMinute(date, item.end)}, work)
        return range ? [{...range, kind: "break" as const, id: item.id, name: item.name}] : []
    }) : []
    const daily = appointments.flatMap(item => {
        const range = clip(item, {start, end})
        return range ? [{...range, appointment: item.appointment}] : []
    })
    return {date, key: formatDateKey(date), start, end, work, breaks, appointments: daily, compact: !work && !daily.length}
}

export const WeekRoomGrid = (props: Props) => {
    const {date, appointments, rooms, workWeek, onSelectRoom, onSelectAppointment, onFindSlot} = props
    // Round occupied bounds outward to minutes, so minute-based search cannot offer
    // a slot that overlaps a legacy appointment with nonzero seconds.
    const active: TimedAppointment[] = appointments.flatMap(appointment => {
        if (appointment.status === "cancelled") return []
        const start = new Date(appointment.startAt).getTime()
        const end = new Date(appointment.endAt).getTime()
        return start < end ? [{
            start: Math.floor(start / 60_000) * 60_000,
            end: Math.ceil(end / 60_000) * 60_000,
            appointment,
        }] : []
    })
    const days = getWeekDays(date).map(day => buildDay(day, workWeek, active))
    const roomNames = new Map<string, string>()
    for (const name of [...rooms, ...days.flatMap(day => day.appointments.map(item => item.appointment.room ?? ""))]) {
        const key = roomKey(name)
        if (key && !roomNames.has(key)) roomNames.set(key, name.trim())
    }
    const rows = [...roomNames].sort(([, a], [, b]) => a.localeCompare(b, "ru", {numeric: true}))
    const minWidth = 128 + days.reduce((sum, day) => sum + (day.compact ? 76 : 148), 0)

    return (
        <div className="flex h-full min-h-0 flex-col bg-white" data-testid="weekly-room-grid">
            <div className="flex shrink-0 flex-wrap items-center gap-x-4 gap-y-1 border-b border-slate-200 px-3 py-2 text-xs text-slate-600">
                <span className="flex items-center gap-1.5"><span className="size-2.5 rounded-sm border border-emerald-300 bg-emerald-50"/>Свободно · поиск времени</span>
                <span className="flex items-center gap-1.5"><span className="size-2.5 rounded-sm border border-blue-200 bg-blue-50"/>Занято · открыть запись</span>
                <span className="flex items-center gap-1.5"><span className="size-2.5 rounded-sm border border-slate-300 bg-slate-100"/>Перерыв</span>
            </div>
            <div className="min-h-0 flex-1 overflow-auto">
                <table aria-label="Недельное расписание по кабинетам" className="w-full table-fixed border-separate border-spacing-0 text-left" style={{minWidth}}>
                    <colgroup>
                        <col style={{width: 128}}/>
                        {days.map(day => <col key={day.key} style={day.compact ? {width: 76} : undefined}/>)}
                    </colgroup>
                    <thead className="sticky top-0 z-30 bg-white">
                        <tr>
                            <th className="sticky left-0 z-40 border-b border-r border-slate-200 bg-white px-3 py-3 text-xs font-semibold text-slate-600" scope="col">Кабинет</th>
                            {days.map(day => <th className={`border-b border-r border-slate-200 px-1 py-2 text-center ${day.work ? "bg-white" : "bg-slate-100"}`} key={day.key} scope="col">
                                <span className="block text-xs font-semibold capitalize text-slate-800">{weekday.format(day.date)}</span>
                                <span className="mt-1 block text-[11px] font-normal tabular-nums text-slate-500">{day.work ? rangeLabel(day.work, day.end) : "Выходной"}</span>
                            </th>)}
                        </tr>
                    </thead>
                    <tbody>
                        {rows.map(([key, room]) => <tr key={key}>
                            <th className="sticky left-0 z-20 border-b border-r border-slate-200 bg-white p-2 align-top" scope="row">
                                <button aria-label={`Открыть расписание кабинета ${room}`} className="w-full cursor-pointer break-words rounded-lg px-2 py-2 text-left text-xs font-semibold text-slate-800 hover:bg-blue-50 hover:text-blue-700" onClick={() => onSelectRoom(room)} type="button">{room}<span className="mt-1 block text-[11px] font-normal text-slate-500">Расписание →</span></button>
                            </th>
                            {days.map(day => {
                                const intervals = getRoomIntervals(day, key)
                                return <td className={`border-b border-r border-slate-200 p-1.5 align-top ${day.work ? "bg-white" : "bg-slate-50"}`} key={day.key}>
                                    {!day.compact && <button aria-label={`Кабинет ${room}, ${day.key}: открыть день`} className="mb-1 w-full cursor-pointer rounded-md px-1 py-1 text-right text-[11px] font-medium text-slate-500 hover:bg-blue-50 hover:text-blue-700" onClick={() => onSelectRoom(room, day.date)} type="button">Открыть день →</button>}
                                    {!day.work && <span className="block px-1 py-2 text-center text-[11px] text-slate-500">Закрыто</span>}
                                    <div className="grid gap-1.5">
                                        {intervals.map(interval => {
                                            const range = rangeLabel(interval, day.end)
                                            if (interval.kind === "free") return <button aria-label={`Кабинет ${room}, ${day.key}: свободно ${range}, найти время`} className="min-w-0 cursor-pointer rounded-lg border border-emerald-200 bg-emerald-50 px-2 py-1.5 text-left text-xs text-emerald-900 hover:bg-emerald-100" data-room-interval="free" key={`free-${interval.start}`} onClick={() => onFindSlot(room, day.date, formatDateTimeLocal(new Date(interval.start)), formatDateTimeLocal(new Date(interval.end)))} type="button">
                                                <span className="block whitespace-nowrap font-semibold tabular-nums">{range}</span>
                                                <span className="block text-[11px]">Свободно</span>
                                            </button>
                                            if (interval.kind === "break") return <div className="min-w-0 rounded-lg border border-slate-200 bg-slate-100 px-2 py-1.5 text-xs text-slate-600" data-room-interval="break" key={`break-${interval.id}`}>
                                                <span className="block whitespace-nowrap font-medium tabular-nums">{range}</span>
                                                <span className="block break-words text-[11px]">{interval.name}</span>
                                            </div>
                                            const item = interval.appointment
                                            const general = item.patientNumber == null
                                            const outsideWork = !day.work || interval.start < day.work.start || interval.end > day.work.end
                                            return <button aria-label={`Кабинет ${room}, ${day.key}: занято ${range}, ${item.title}${general ? ", все кабинеты" : ""}`} className="min-w-0 cursor-pointer rounded-lg border border-blue-200 bg-blue-50 px-2 py-1.5 text-left text-xs text-blue-950 hover:bg-blue-100" data-room-interval="occupied" key={`occupied-${item.id}`} onClick={() => onSelectAppointment(item)} type="button">
                                                <span className="block whitespace-nowrap font-semibold tabular-nums">{range}</span>
                                                <span className="block break-words">{item.title}</span>
                                                {general && <span className="block text-[11px] text-blue-700">Все кабинеты</span>}
                                                {outsideWork && <span className="block text-[11px] text-amber-800">Вне рабочих часов</span>}
                                            </button>
                                        })}
                                    </div>
                                </td>
                            })}
                        </tr>)}
                        {!rows.length && <tr><td className="py-10 text-center text-sm text-slate-500" colSpan={8}>Нет кабинетов в каталоге и записях выбранной недели.</td></tr>}
                    </tbody>
                </table>
            </div>
        </div>
    )
}
