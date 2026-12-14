import type {CalendarPrintSnapshot} from "./calendar-print-report-types"
import {sortAppointments, weekdayFormatter} from "./calendar-print-report-helpers"
import {CalendarPrintAppointmentCard} from "./calendar-print-appointment-card"
import {printClasses} from "./calendar-print-classes"

type DayReportProps = {
    snapshot: CalendarPrintSnapshot
}

export const CalendarPrintDayReport = (props: DayReportProps) => {
    const {snapshot} = props
    const items = sortAppointments(snapshot.appointments)
    return <>
        <h2 className={printClasses.dayHeading}>{weekdayFormatter.format(snapshot.date)}</h2>
        {items.length ? <div className={printClasses.appointmentList}>{items.map(item => <CalendarPrintAppointmentCard appointment={item} key={item.id}/>)}</div> : <p className={printClasses.empty}>На выбранный день записей нет.</p>}
    </>
}
