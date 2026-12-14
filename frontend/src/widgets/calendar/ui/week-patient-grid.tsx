import type {Appointment} from "@/entities/appointment"
import {workDayForDate, type WorkDay} from "@/entities/calendar-settings"
import {formatDateKey, getWeekDays} from "@/shared/lib/calendar-date"
import {Button} from "@/shared/ui/shadcn/button"
import {getPatientColorMarkerStyle, getPatientColorStyle} from "./patient-colors"

type Props = {
    date: Date
    appointments: Appointment[]
    workWeek: WorkDay[]
    relaxingProcedureIds: Set<string>
    onSelectAppointment: (appointment: Appointment) => void
    onSelectDay: (day: Date) => void
}

const weekday = new Intl.DateTimeFormat("ru-RU", {weekday: "short", day: "numeric", month: "short"})

export const WeekPatientGrid = (props: Props) => {
    const {
        date,
        appointments,
        workWeek,
        relaxingProcedureIds,
        onSelectAppointment,
        onSelectDay,
    } = props
    const days = getWeekDays(date)
    const dayKeys = days.map(formatDateKey)
    const byPatient = new Map<string, {patient: number | null; course: string; courseLabel: string; items: Appointment[]}>()
    for (const appointment of appointments) {
        if (!dayKeys.includes(appointment.startAt.slice(0, 10))) continue
        const patient = appointment.patientNumber ?? null
        const course = appointment.sourceCourseId || appointment.sourcePlanId || appointment.sourcePlanDate || ""
        const courseLabel = appointment.sourceCourseId
            ? "Курс лечения"
            : appointment.sourcePlanId ? "Курс лечения"
            : appointment.sourcePlanDate ? "Старая запись" : "Вне курса"
        // A patient number can be reused in another treatment plan.
        const key = `${patient ?? "general"}:${course}`
        const row = byPatient.get(key) ?? {patient, course, courseLabel, items: []}
        row.items.push(appointment)
        byPatient.set(key, row)
    }
    const patients = [...byPatient].sort(([, a], [, b]) => (a.patient ?? Infinity) - (b.patient ?? Infinity) || a.course.localeCompare(b.course))
    const compact = days.map((day, index) => !workDayForDate(workWeek, day)?.open && !appointments.some(item => item.startAt.slice(0, 10) === dayKeys[index]))
    const minWidth = 128 + compact.reduce((sum, closed) => sum + (closed ? 76 : 156), 0)
    return (
        <div className="h-full overflow-auto bg-white" data-testid="weekly-patient-grid">
            <table aria-label="Недельное расписание по пациентам" className="w-full table-fixed border-separate border-spacing-0 text-left" style={{minWidth}}>
                <colgroup>
                    <col style={{width: 128}}/>
                    {dayKeys.map((key, index) => <col key={key} style={compact[index] ? {width: 76} : undefined}/>)}
                </colgroup>
                <thead className="sticky top-0 z-30 bg-white">
                    <tr>
                        <th className="sticky left-0 z-40 border-b border-r border-slate-200 bg-white px-3 py-3 text-xs font-semibold text-slate-500" scope="col">Пациент</th>
                        {days.map((day, index) => <th className={`border-b border-r border-slate-200 px-1 py-2 text-center ${compact[index] ? "bg-slate-100" : "bg-white"}`} key={dayKeys[index]} scope="col">
                            <Button aria-label={`Открыть день ${dayKeys[index]}`} className="h-auto w-full whitespace-normal rounded-lg px-1 py-1 text-xs font-semibold capitalize" onClick={() => onSelectDay(day)} variant="ghost">{weekday.format(day)}</Button>
                            <span className="block text-[10px] font-normal text-slate-500">{!workDayForDate(workWeek, day)?.open ? "Выходной" : `${appointments.filter(item => item.status !== "cancelled" && item.startAt.slice(0, 10) === dayKeys[index]).length} зап.`}</span>
                        </th>)}
                    </tr>
                </thead>
                <tbody>
                    {patients.map(([key, {patient, courseLabel, items}]) => <tr key={key}>
                        <th className="sticky left-0 z-20 border-b border-r border-slate-200 bg-white px-3 py-3 align-top text-xs font-semibold text-slate-700" scope="row">
                            <span className="flex items-center gap-1.5">{patient !== null && <span className="size-2 shrink-0 rounded-full" style={getPatientColorMarkerStyle(patient)}/>} {patient === null ? "Общие записи" : `Пациент ${patient}`}</span>
                            {patient !== null && <span className="mt-1 block font-normal text-slate-500">{courseLabel}</span>}
                            <span className="mt-1 block font-normal text-slate-400">{items.filter(item => item.status !== "cancelled").length} зап. за неделю</span>
                        </th>
                        {days.map((day, index) => {
                            const daily = items.filter(item => item.startAt.slice(0, 10) === dayKeys[index]).sort((a, b) => a.startAt.localeCompare(b.startAt) || a.id.localeCompare(b.id))
                            return <td className={`border-b border-r border-slate-200 p-1.5 align-top ${workDayForDate(workWeek, day)?.open ? "bg-white" : "bg-slate-50"}`} key={dayKeys[index]}>
                                <div className="grid gap-1.5">
                                    {daily.map(item => {
                                        const relaxing = Boolean(item.procedureId && relaxingProcedureIds.has(item.procedureId)) || (item.generatedByPlanner && item.color === "teal")
                                        const title = patient !== null && item.title.startsWith(`Пациент ${patient} · `) ? item.title.slice(`Пациент ${patient} · `.length) : item.title
                                        return <button aria-label={`${item.title}, ${dayKeys[index]}, ${item.startAt.slice(11, 16)}–${item.endAt.slice(11, 16)}`} className={`min-w-0 cursor-pointer rounded-lg border border-slate-200/70 px-2 py-1.5 text-left text-xs text-slate-900 hover:brightness-95 ${relaxing ? "bg-teal-100" : "bg-slate-100"} ${item.status === "cancelled" ? "opacity-60 line-through" : ""}`} key={item.id} onClick={() => onSelectAppointment(item)} style={patient !== null && !relaxing ? getPatientColorStyle(patient) : undefined} type="button">
                                            <span className="block text-[11px] font-semibold tabular-nums">{item.startAt.slice(11, 16)}–{item.endAt.slice(11, 16)}</span>
                                            <span className="block break-words font-medium">{title}</span>
                                            {item.room && <span className="block break-words text-[10px] text-slate-600">Каб. {item.room}</span>}
                                            {item.status === "cancelled" && <span className="block text-[10px] text-slate-600">Отменено</span>}
                                        </button>
                                    })}
                                    {daily.length === 0 && <span aria-hidden="true" className="block py-2 text-center text-xs text-slate-300">—</span>}
                                </div>
                            </td>
                        })}
                    </tr>)}
                    {patients.length === 0 && <tr><td className="py-10 text-center text-sm text-slate-500" colSpan={8}>Нет записей на выбранной неделе.</td></tr>}
                </tbody>
            </table>
        </div>
    )
}
