import {createPortal} from "react-dom"
import type {Appointment} from "@/entities/appointment"
import {AppointmentClusterPanel, type AppointmentCluster} from "./appointment-cluster-panel"
import {AppointmentTitle} from "./appointment-title"
import {getPatientColorStyle} from "./patient-colors"
import {timeLabel, type AppointmentMove, type DragPreview} from "./week-grid-helpers"
import {eventColors} from "./week-grid-appointment-layer"
import type {BeginAppointmentGestureAction} from "./week-grid-types"

type WeekGridOverlaysProps = {
    selectedCluster: AppointmentCluster | null
    setSelectedCluster: (cluster: AppointmentCluster | null) => void
    dragPreview: DragPreview | null
    previewAppointment: Appointment | undefined
    gridRootRef: {current: HTMLDivElement | null}
    activeMoveRef: {current: AppointmentMove | null}
    relaxingProcedureIds: Set<string>
    beginAppointmentGesture: BeginAppointmentGestureAction
    onSelectAppointment: (appointment: Appointment) => void
    onSelectTime: (date: Date, endAt: Date | undefined, anchor: DOMRect) => void
    onAssignProcedure: (appointment: Appointment, day: string) => void
}

export const WeekGridOverlays = (props: WeekGridOverlaysProps) => {
    const {
        selectedCluster, setSelectedCluster, dragPreview, previewAppointment,
        gridRootRef, activeMoveRef, relaxingProcedureIds, beginAppointmentGesture,
        onSelectAppointment, onSelectTime, onAssignProcedure,
    } = props
    return <>
        <AppointmentClusterPanel
            cluster={selectedCluster}
            onClose={() => setSelectedCluster(null)}
            onEdit={appointment => {
                setSelectedCluster(null)
                onSelectAppointment(appointment)
            }}
            onStartDrag={(event, appointment) => {
                beginAppointmentGesture(event, appointment, "move", 0, 0, gridRootRef.current ?? event.currentTarget)
                if (event.button === 0 && activeMoveRef.current?.appointmentId === appointment.id) setSelectedCluster(null)
            }}
            onAssignProcedure={(appointment, day) => {
                setSelectedCluster(null)
                onAssignProcedure(appointment, day)
            }}
            onCreate={() => {
                if (!selectedCluster) return
                const anchor = new DOMRect(selectedCluster.left, selectedCluster.top, 16, 16)
                const afterGroup = new Date(Math.max(...selectedCluster.appointments.map(item => new Date(item.endAt).getTime())))
                setSelectedCluster(null)
                onSelectTime(afterGroup, undefined, anchor)
            }}
        />
        {dragPreview && previewAppointment && typeof document !== "undefined" && createPortal(
            <div
                aria-hidden="true"
                className={`[@container-type:size] [container-name:appointment-card] pointer-events-none fixed z-50 flex flex-col items-start justify-start overflow-hidden rounded-lg border-0 px-2 py-1 text-left text-xs ${(previewAppointment.procedureId && relaxingProcedureIds.has(previewAppointment.procedureId)) || (previewAppointment.generatedByPlanner && previewAppointment.color === "teal") ? "bg-teal-100 text-teal-950 ring-2 ring-inset ring-teal-500" : previewAppointment.patientNumber !== undefined ? "text-slate-950" : eventColors[previewAppointment.color]} ${previewAppointment.status === "cancelled" ? "opacity-60 grayscale" : ""}`}
                style={{
                    top: dragPreview.top,
                    left: dragPreview.left,
                    height: dragPreview.height,
                    width: dragPreview.width,
                    ...(previewAppointment.patientNumber !== undefined && !(previewAppointment.procedureId && relaxingProcedureIds.has(previewAppointment.procedureId)) && !(previewAppointment.generatedByPlanner && previewAppointment.color === "teal") ? getPatientColorStyle(previewAppointment.patientNumber) : {}),
                }}
            >
                <span className="flex w-full min-w-0 flex-col items-start justify-start gap-0 [@container_appointment-card_(max-height:34px)]:flex-row [@container_appointment-card_(max-height:34px)]:items-center [@container_appointment-card_(max-height:34px)]:gap-1 [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:flex-col [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:items-start [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:gap-0">
                    <AppointmentTitle appointment={previewAppointment}/>
                    <span className="block w-full min-w-0 overflow-hidden text-ellipsis whitespace-nowrap tabular-nums opacity-75 [@container_appointment-card_(max-height:34px)]:max-w-[45%] [@container_appointment-card_(max-height:34px)]:flex-none [@container_appointment-card_(max-height:34px)]:text-right [@container_appointment-card_(max-width:170px)_and_(max-height:34px)]:hidden">
                        {timeLabel(dragPreview.start)} – {timeLabel(dragPreview.end)}
                    </span>
                </span>
            </div>,
            document.body,
        )}
    </>
}
