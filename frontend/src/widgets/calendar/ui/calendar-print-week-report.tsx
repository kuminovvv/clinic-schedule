import type {CalendarPrintSnapshot} from "./calendar-print-report-types"
import {getWeekDays, formatDateKey} from "@/shared/lib/calendar-date"
import {appointmentEnd, appointmentStart, appointmentTitle, formatRange, patientLabel, sortAppointments, statusLabel, weekdayFormatter} from "./calendar-print-report-helpers"
import {printClasses} from "./calendar-print-classes"

type WeekReportProps = {
    snapshot: CalendarPrintSnapshot
}

export const CalendarPrintWeekReport = (props: WeekReportProps) => {
    const {snapshot} = props
    const days = getWeekDays(snapshot.date)
    return <div className={printClasses.weekDays}>
        {days.map(day => {
            const key = formatDateKey(day)
            const items = sortAppointments(snapshot.appointments.filter(item => item.startAt.slice(0, 10) === key))
            return <section className={`print-week-day ${printClasses.weekDay}`} key={key}>
                <h2 className={printClasses.weekDayHeading}>{weekdayFormatter.format(day)} <span className={printClasses.weekDayCount}>{items.length} записей</span></h2>
                {items.length ? <table className={`print-week-table ${printClasses.weekTable}`} aria-label={`Расписание на ${weekdayFormatter.format(day)}`}>
                    <colgroup><col className="print:w-[14%]"/><col className="print:w-[15%]"/><col className="print:w-[38%]"/><col className="print:w-[14%]"/><col className="print:w-[19%]"/></colgroup>
                    <thead className={printClasses.tableHead}><tr><th className={printClasses.weekHeader} scope="col">Время</th><th className={printClasses.weekHeader} scope="col">Пациент</th><th className={printClasses.weekHeader} scope="col">Процедура</th><th className={printClasses.weekHeader} scope="col">Кабинет</th><th className={printClasses.weekHeader} scope="col">Статус</th></tr></thead>
                    <tbody>{items.map((item, index) => {
                        const rowTone = item.status === "cancelled" ? "print:bg-red-50/40" : index % 2 ? "print:bg-slate-50" : ""
                        return <tr className={printClasses.tableRow} data-pdf-appointment="true" key={item.id}>
                        <td className={`${printClasses.weekCell} ${printClasses.weekTime} ${rowTone}`}>{formatRange(appointmentStart(item), appointmentEnd(item))}</td>
                        <td className={`${printClasses.weekCell} ${printClasses.weekPatient} ${item.status === "cancelled" ? printClasses.cancelledText : ""} ${rowTone}`}>{patientLabel(item)}</td>
                        <td className={`${printClasses.weekCell} ${printClasses.weekProcedure} ${item.status === "cancelled" ? printClasses.cancelledText : ""} ${rowTone}`}><strong>{appointmentTitle(item)}</strong>{item.description && <small className={printClasses.weekDescription}>{item.description}</small>}</td>
                        <td className={`${printClasses.weekCell} ${rowTone}`}>{item.room?.trim() || "Без кабинета"}</td>
                        <td className={`${printClasses.weekCell} ${rowTone}`}><span className={`${printClasses.weekStatus} ${item.status === "cancelled" ? printClasses.cancelledStatus : item.optional ? printClasses.additionalStatus : printClasses.scheduledStatus}`}>{statusLabel(item)}</span></td>
                    </tr>})}</tbody>
                </table> : <p className={printClasses.noEntries}>На этот день назначений нет.</p>}
            </section>
        })}
    </div>
}
