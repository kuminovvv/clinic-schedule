import type {CalendarPrintSnapshot} from "./calendar-print-report-types"
import {workDayForDate} from "@/entities/calendar-settings"
import {appointmentTitle, buildRoomIntervals, formatRange, patientLabel, statusLabel} from "./calendar-print-report-helpers"
import {printClasses} from "./calendar-print-classes"

type RoomCellProps = {
    date: Date
    room: string
    snapshot: CalendarPrintSnapshot
}

export const CalendarPrintRoomCell = (props: RoomCellProps) => {
    const {date, room, snapshot} = props
    const intervals = buildRoomIntervals(date, room, snapshot.appointments, snapshot.workWeek)
    const day = workDayForDate(snapshot.workWeek, date)
    return <td className={printClasses.matrixCell}>
        {!day?.open && <p className={printClasses.noEntries}>Выходной</p>}
        {intervals.map((interval, index) => interval.kind === "appointment" ? <div className={`${printClasses.interval} ${printClasses.occupied} ${interval.appointment.status === "cancelled" ? printClasses.cancelledCard : ""}`} key={`a-${interval.appointment.id}-${index}`}>
            <strong>{formatRange(interval.start, interval.end)}</strong>
            <span>{patientLabel(interval.appointment)}</span>
            <span>{appointmentTitle(interval.appointment)}</span>
            <small className={printClasses.intervalSmall}>{statusLabel(interval.appointment)}</small>
        </div> : interval.kind === "break" ? <div className={`${printClasses.interval} ${printClasses.break}`} key={`b-${interval.start}-${index}`}>
            <strong>{formatRange(interval.start, interval.end)}</strong><span>{interval.name}</span><small className={printClasses.intervalSmall}>Перерыв</small>
        </div> : <div className={`${printClasses.interval} ${printClasses.free}`} key={`f-${interval.start}-${index}`}>
            <strong>{formatRange(interval.start, interval.end)}</strong><small className={printClasses.intervalSmall}>Свободно</small>
        </div>)}
        {intervals.length === 0 && day?.open && <span className={printClasses.noEntries}>—</span>}
    </td>
}
