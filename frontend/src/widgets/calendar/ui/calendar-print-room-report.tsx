import {workDayForDate} from "@/entities/calendar-settings"
import {getWeekDays, formatDateKey} from "@/shared/lib/calendar-date"
import {roomKey} from "./availability"
import type {CalendarPrintSnapshot} from "./calendar-print-report-types"
import {getPrintRoomNames, shortWeekdayFormatter} from "./calendar-print-report-helpers"
import {CalendarPrintRoomCell} from "./calendar-print-room-cell"
import {printClasses} from "./calendar-print-classes"

type RoomReportProps = {
    snapshot: CalendarPrintSnapshot
}

export const CalendarPrintRoomReport = (props: RoomReportProps) => {
    const {snapshot} = props
    const days = getWeekDays(snapshot.date)
    const rooms = getPrintRoomNames(snapshot.rooms, snapshot.appointments, snapshot.roomLabel)
    return <>
        <div className={printClasses.legend}><span className={`${printClasses.legendItem} ${printClasses.free}`}>Свободно</span><span className={`${printClasses.legendItem} ${printClasses.occupied}`}>Занято</span><span className={`${printClasses.legendItem} ${printClasses.break}`}>Перерыв</span><span className={printClasses.legendNote}>Отменённые записи показаны отдельно и не блокируют время</span></div>
        {rooms.length ? <table className={printClasses.matrix} aria-label="PDF расписание по кабинетам">
            <thead className={printClasses.tableHead}><tr><th className={`${printClasses.tableCell} ${printClasses.tableHeading} ${printClasses.matrixRoomHeading}`}>Кабинет</th>{days.map(day => <th className={`${printClasses.tableCell} ${printClasses.tableHeading} ${printClasses.matrixHead}`} key={formatDateKey(day)}>{shortWeekdayFormatter.format(day)}<small className={printClasses.matrixSmall}>{workDayForDate(snapshot.workWeek, day)?.open ? `${workDayForDate(snapshot.workWeek, day)?.start}–${workDayForDate(snapshot.workWeek, day)?.end}` : "Выходной"}</small></th>)}</tr></thead>
            <tbody>{rooms.map(room => <tr className={printClasses.tableRow} key={room || "__no_room__"}><th className={`${printClasses.tableCell} ${printClasses.tableHeading} ${printClasses.matrixRoomHeading}`} scope="row">{room || "Без кабинета"}</th>{days.map(day => <CalendarPrintRoomCell date={day} room={room} snapshot={snapshot} key={formatDateKey(day)}/>)}</tr>)}</tbody>
        </table> : <p className={printClasses.empty}>Кабинетов в каталоге и записях нет.</p>}
        {snapshot.appointments.some(item => !roomKey(item.room) && item.patientNumber == null && item.status !== "cancelled") && <p className={printClasses.reportNote}>Общие назначения без кабинета отображаются как занятое время во всех кабинетах.</p>}
    </>
}
