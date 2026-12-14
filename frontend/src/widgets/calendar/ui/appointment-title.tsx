import type {Appointment} from "@/entities/appointment"

type AppointmentTitleProps = {
    appointment: Appointment
}

export const AppointmentTitle = (props: AppointmentTitleProps) => {
    const {appointment} = props
    const separatorIndex = appointment.title.indexOf(" · ")
    const hasProcedureLabel = appointment.patientNumber != null && appointment.procedureId && separatorIndex >= 0
    const cancelledPrefix = appointment.status === "cancelled" ? "Отменено · " : ""

    if (!hasProcedureLabel) {
        return <span className="block w-full min-w-0 overflow-hidden text-ellipsis whitespace-nowrap font-semibold [@container_appointment-card_(max-width:170px)_and_(min-height:35px)]:whitespace-normal [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:flex [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:flex-col [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:gap-0 [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:whitespace-normal [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:text-[9px] [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:leading-[10px]">{cancelledPrefix}{appointment.title}</span>
    }

    return (
        <span className="block w-full min-w-0 overflow-hidden text-ellipsis whitespace-nowrap font-semibold [@container_appointment-card_(max-width:170px)_and_(min-height:35px)]:flex [@container_appointment-card_(max-width:170px)_and_(min-height:35px)]:flex-col [@container_appointment-card_(max-width:170px)_and_(min-height:35px)]:items-start [@container_appointment-card_(max-width:170px)_and_(min-height:35px)]:gap-px [@container_appointment-card_(max-width:170px)_and_(min-height:35px)]:whitespace-normal [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:flex [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:flex-col [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:gap-0 [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:whitespace-normal [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:text-[9px] [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:leading-[10px]">
            <span className="block w-full overflow-hidden text-ellipsis whitespace-nowrap [@container_appointment-card_(max-width:170px)_and_(min-height:35px)]:block [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:block">{cancelledPrefix}{appointment.title.slice(0, separatorIndex)}</span>
            <span className="before:content-['_·_'] [@container_appointment-card_(max-width:170px)_and_(min-height:35px)]:block [@container_appointment-card_(max-width:170px)_and_(min-height:35px)]:w-full [@container_appointment-card_(max-width:170px)_and_(min-height:35px)]:overflow-hidden [@container_appointment-card_(max-width:170px)_and_(min-height:35px)]:text-ellipsis [@container_appointment-card_(max-width:170px)_and_(min-height:35px)]:whitespace-nowrap [@container_appointment-card_(max-width:170px)_and_(min-height:35px)]:text-[10px] [@container_appointment-card_(max-width:170px)_and_(min-height:35px)]:font-medium [@container_appointment-card_(max-width:170px)_and_(min-height:35px)]:leading-[1.1] [@container_appointment-card_(max-width:170px)_and_(min-height:35px)]:before:content-none [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:block [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:w-full [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:overflow-hidden [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:text-ellipsis [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:whitespace-nowrap [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:text-[8px] [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:leading-[9px] [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:before:content-none">{appointment.title.slice(separatorIndex + 3)}</span>
        </span>
    )
}
