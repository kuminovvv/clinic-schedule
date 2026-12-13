import type {Appointment} from "@/entities/appointment"
import {appointmentEnd, appointmentStart, formatDateLabel, formatRange, patientLabel, appointmentTitle, statusLabel} from "./calendar-print-report-helpers"
import {printClasses} from "./calendar-print-classes"

type AppointmentCardProps = {
    appointment: Appointment
    showDate?: boolean
}

export const CalendarPrintAppointmentCard = (props: AppointmentCardProps) => {
    const {appointment, showDate = false} = props
    return <article className={`${printClasses.appointmentCard} ${appointment.status === "cancelled" ? printClasses.cancelledCard : ""}`} data-pdf-appointment="true">
        <div className={`${printClasses.appointmentColumn} ${printClasses.appointmentTime}`}>{showDate && <span className={printClasses.secondary}>{formatDateLabel(new Date(appointmentStart(appointment)))}</span>}<strong>{formatRange(appointmentStart(appointment), appointmentEnd(appointment))}</strong></div>
        <div className={printClasses.appointmentColumn}><strong>{patientLabel(appointment)}</strong><span className="print:break-words">{appointmentTitle(appointment)}</span>{appointment.description && <small className={printClasses.secondary}>{appointment.description}</small>}</div>
        <div className={`${printClasses.appointmentColumn} ${printClasses.appointmentMeta}`}><span>{appointment.room?.trim() || "Без кабинета"}</span><small className={printClasses.secondary}>{statusLabel(appointment)}</small></div>
    </article>
}
