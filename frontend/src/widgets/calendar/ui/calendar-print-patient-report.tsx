import type {CalendarPrintSnapshot} from "./calendar-print-report-types"
import {getWeekDays, formatDateKey} from "@/shared/lib/calendar-date"
import {appointmentEnd, appointmentStart, appointmentTitle, formatRange, shortWeekdayFormatter, sortAppointments, statusLabel} from "./calendar-print-report-helpers"
import {printClasses} from "./calendar-print-classes"

type PatientReportProps = {
    snapshot: CalendarPrintSnapshot
}

export const CalendarPrintPatientReport = (props: PatientReportProps) => {
    const {snapshot} = props
    const days = getWeekDays(snapshot.date)
    const groups = new Map<string, {patient: number | null; course: string; items: typeof snapshot.appointments}>()
    for (const item of snapshot.appointments) {
        const course = item.sourceCourseId || item.sourcePlanId || item.sourcePlanDate || ""
        const key = `${item.patientNumber ?? "general"}:${course}`
        const group = groups.get(key) ?? {patient: item.patientNumber ?? null, course, items: []}
        group.items.push(item)
        groups.set(key, group)
    }
    const rows = [...groups].sort((a, b) => (a[1].patient ?? Infinity) - (b[1].patient ?? Infinity) || a[1].course.localeCompare(b[1].course))
    return <table className={printClasses.matrix} aria-label="PDF расписание по пациентам">
        <thead className={printClasses.tableHead}><tr><th className={`${printClasses.tableCell} ${printClasses.tableHeading} ${printClasses.matrixHead}`}>Пациент / курс</th>{days.map(day => <th className={`${printClasses.tableCell} ${printClasses.tableHeading} ${printClasses.matrixHead}`} key={formatDateKey(day)}>{shortWeekdayFormatter.format(day)}</th>)}</tr></thead>
        <tbody>{rows.map(([key, group]) => <tr className={printClasses.tableRow} key={key}>
            <th className={`${printClasses.tableCell} ${printClasses.tableHeading} ${printClasses.matrixRowHead}`} scope="row">{group.patient === null ? "Общие записи" : `Пациент ${group.patient}`}<small className={printClasses.matrixSmall}>{group.patient === null ? "Вне курса" : group.course ? "Курс лечения" : "Отдельные записи"}</small></th>
            {days.map(day => {
                const dateKey = formatDateKey(day)
                const items = sortAppointments(group.items.filter(item => item.startAt.slice(0, 10) === dateKey))
                return <td className={printClasses.matrixCell} key={dateKey}>{items.length ? items.map(item => <div className={`${printClasses.interval} ${printClasses.occupied} ${item.status === "cancelled" ? printClasses.cancelledCard : ""}`} data-pdf-appointment="true" key={item.id}><strong>{formatRange(appointmentStart(item), appointmentEnd(item))}</strong><span>{appointmentTitle(item)}</span><small className={printClasses.intervalSmall}>{item.room?.trim() || "Без кабинета"} · {statusLabel(item)}</small></div>) : <span className={printClasses.noEntries}>—</span>}</td>
            })}
        </tr>)}{rows.length === 0 && <tr><td className={printClasses.empty} colSpan={8}>На выбранную неделю записей нет.</td></tr>}</tbody>
    </table>
}
