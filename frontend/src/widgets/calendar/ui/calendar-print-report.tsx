import {addDays, startOfWeek} from "@/shared/lib/calendar-date"
import type {CalendarPrintSnapshot} from "./calendar-print-report-types"
import {formatDateLabel, getPrintRoomNames, timestampFormatter, viewLabels} from "./calendar-print-report-helpers"
import {CalendarPrintDayReport} from "./calendar-print-day-report"
import {CalendarPrintWeekReport} from "./calendar-print-week-report"
import {CalendarPrintPatientReport} from "./calendar-print-patient-report"
import {CalendarPrintRoomReport} from "./calendar-print-room-report"
import {printClasses} from "./calendar-print-classes"

export type {CalendarPrintSnapshot} from "./calendar-print-report-types"

type CalendarPrintReportProps = {
    snapshot: CalendarPrintSnapshot | null
}

export const CalendarPrintReport = (props: CalendarPrintReportProps) => {
    const {snapshot} = props
    if (!snapshot) return null
    const startDate = snapshot.viewMode === "day" ? snapshot.date : startOfWeek(snapshot.date)
    const endDate = snapshot.viewMode === "day" ? snapshot.date : addDays(startDate, 6)
    const cancelledCount = snapshot.appointments.filter(item => item.status === "cancelled").length
    const scheduledCount = snapshot.appointments.length - cancelledCount
    const roomCount = getPrintRoomNames(snapshot.rooms, snapshot.appointments, snapshot.roomLabel).length
    return <section className={`${printClasses.report} [page:calendar]`} data-print-report data-testid="calendar-print-report" data-print-view={snapshot.viewMode}>
        <header className={printClasses.header}><div><h1 className={printClasses.heading}>Расписание</h1><p className={`print-report-period ${printClasses.period}`}>{snapshot.viewMode === "day" ? formatDateLabel(snapshot.date) : `${formatDateLabel(startDate)} — ${formatDateLabel(endDate)}`}</p></div><div className={printClasses.meta}><p className={printClasses.metaLine}>Представление: {viewLabels[snapshot.viewMode]}</p>{snapshot.patientLabel && <p className={printClasses.metaLine}>Фильтр: {snapshot.patientLabel}</p>}{snapshot.viewMode === "rooms" && <p className={printClasses.metaLine}>Кабинет: {snapshot.roomLabel === undefined ? "Все кабинеты" : snapshot.roomLabel || "Без кабинета"}</p>}<p className={printClasses.metaLine}>Сформировано: {timestampFormatter.format(snapshot.generatedAt)}</p></div></header>
        <div className={printClasses.summary}><span>Всего записей: {snapshot.appointments.length}</span><span>Запланировано: {scheduledCount}</span><span>Отменено: {cancelledCount}</span>{snapshot.viewMode === "rooms" && <span>Кабинетов: {roomCount}</span>}</div>
        {snapshot.viewMode === "day" && <CalendarPrintDayReport snapshot={snapshot}/>}
        {snapshot.viewMode === "week" && <CalendarPrintWeekReport snapshot={snapshot}/>}
        {snapshot.viewMode === "agenda" && <CalendarPrintPatientReport snapshot={snapshot}/>}
        {snapshot.viewMode === "rooms" && <CalendarPrintRoomReport snapshot={snapshot}/>}
        <footer className={printClasses.footer}>Документ отражает сохранённые назначения на момент формирования. Отменённые назначения сохранены в истории.</footer>
    </section>
}
