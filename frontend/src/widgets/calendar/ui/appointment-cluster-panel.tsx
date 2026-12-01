import {useEffect, type PointerEvent as ReactPointerEvent} from "react"
import {createPortal} from "react-dom"
import type {Appointment} from "@/entities/appointment"
import {Button} from "@/shared/ui/shadcn/button"

export type AppointmentCluster = {
  day: string
  appointments: Appointment[]
  left: number
  top: number
}

type AppointmentClusterPanelProps = {
  draftMode?: {canEdit: (appointment: Appointment) => boolean; isBusy: boolean}
  cluster: AppointmentCluster | null
  onClose: () => void
  onEdit: (appointment: Appointment) => void
  onStartDrag: (event: ReactPointerEvent<HTMLButtonElement>, appointment: Appointment) => void
  onCreate: (appointment: Appointment) => void
  onAssignProcedure: (appointment: Appointment, day: string) => void
}

const timeLabel = (date: string) => date.slice(11, 16)

export const AppointmentClusterPanel = (props: AppointmentClusterPanelProps) => {
  const {cluster, onClose, onEdit, onStartDrag, onCreate, onAssignProcedure, draftMode} = props
  useEffect(() => {
    if (!cluster) return
    const handlePointer = (event: PointerEvent) => {
      if (event.target instanceof Element && event.target.closest("[data-appointment-cluster-panel], [data-appointment-cluster]")) return
      onClose()
    }
    const handleKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") onClose()
    }
    document.addEventListener("pointerdown", handlePointer)
    document.addEventListener("keydown", handleKey)
    return () => {
      document.removeEventListener("pointerdown", handlePointer)
      document.removeEventListener("keydown", handleKey)
    }
  }, [cluster, onClose])

  if (!cluster || typeof document === "undefined") return null

  const first = cluster.appointments[0]
  const byCourse = new Map<string, Appointment[]>()
  for (const appointment of cluster.appointments) {
    const date = appointment.sourcePlanDate || cluster.day
    const items = byCourse.get(date) ?? []
    items.push(appointment)
    byCourse.set(date, items)
  }
  const courseAppointments = [...byCourse].sort(([a], [b]) => a.localeCompare(b)).map(([date, items]) => {
    const patients = [...new Set(items.flatMap((item) => item.patientNumber ? [item.patientNumber] : []))]
    // The representative is used only for navigation, never for editing a session.
    return {...items[0], sourcePlanDate: date, patientNumber: patients.length === 1 ? patients[0] : undefined}
  })
  return createPortal(
    <section
      aria-label="Сеансы в группе"
      className="fixed z-[60] flex w-[min(21rem,calc(100vw-2rem))] max-h-[min(35rem,80dvh)] flex-col overflow-hidden rounded-xl border border-slate-200 bg-white p-3 text-slate-900 shadow-xl"
      data-appointment-cluster-panel
      role="dialog"
      style={{left: cluster.left, top: cluster.top}}
    >
      <div className="mb-2 flex items-start justify-between gap-2">
        <div>
          <h3 className="text-sm font-semibold">{cluster.appointments.length} сеансов в группе</h3>
          <p className="text-xs text-slate-600">{draftMode ? "Доступные обязательные сеансы можно перенести. Остальные — только просмотр." : "Потяните «Перетащить» на свободное время календаря."}</p>
        </div>
        <Button aria-label="Закрыть список" className="size-7 shrink-0 rounded-md" onClick={onClose} size="icon" type="button" variant="ghost">×</Button>
      </div>
      <div className="min-h-0 space-y-2 overflow-y-auto">
        {cluster.appointments.map((appointment) => (
          <div className="flex items-center gap-2 rounded-lg border border-slate-200 p-2" key={appointment.id}>
            <button
              className="min-w-0 flex-1 cursor-pointer text-left hover:text-blue-700 focus-visible:rounded focus-visible:outline-2 focus-visible:outline-blue-500"
              onClick={() => onEdit(appointment)}
              type="button"
            >
              <span className="block truncate text-sm font-medium">{appointment.title}</span>
              <span className="text-xs text-slate-500">
                {timeLabel(appointment.startAt)}–{timeLabel(appointment.endAt)}
                {appointment.room ? ` · Каб. ${appointment.room}` : ""}
              </span>
            </button>
            {appointment.status !== "cancelled" && (!draftMode || draftMode.canEdit(appointment)) && (
              <Button
                aria-label={`Перетащить ${appointment.title}`}
                className="h-8 shrink-0 cursor-grab touch-none rounded-md px-2 text-xs active:cursor-grabbing"
                onPointerDown={(event) => onStartDrag(event, appointment)}
                disabled={draftMode?.isBusy}
                title="Удерживайте и перетащите на нужный день и время"
                type="button"
                variant="outline"
              >Перетащить</Button>
            )}
            {draftMode && !draftMode.canEdit(appointment) && <span className="text-xs text-slate-500">Только просмотр</span>}
          </div>
        ))}
      </div>
      {!draftMode && <div className="mt-3 grid shrink-0 gap-2 border-t border-slate-100 pt-3">
        <div className="grid max-h-[min(12rem,35dvh)] gap-2 overflow-y-auto">
          {courseAppointments.map((appointment) => (
            <Button className="h-auto min-h-9 rounded-lg text-xs whitespace-normal" key={appointment.sourcePlanDate} onClick={() => onAssignProcedure(appointment, cluster.day)} type="button" variant="outline">
              {appointment.patientNumber ? `Назначить процедуру пациенту ${appointment.patientNumber}` : "Открыть назначения пациентов"}
              {courseAppointments.length > 1 && ` · ${appointment.sourcePlanDate.split("-").reverse().join(".")}`}
            </Button>
          ))}
        </div>
        <Button className="h-9 rounded-lg text-xs" onClick={() => onCreate(first)} type="button" variant="ghost">
          Новая отдельная запись
        </Button>
      </div>}
    </section>,
    document.body,
  )
}
