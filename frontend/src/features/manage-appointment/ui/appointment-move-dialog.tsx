import type {Appointment} from "@/entities/appointment"
import {Button} from "@/shared/ui/shadcn/button"
import {Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle} from "@/shared/ui/shadcn/dialog"

type AppointmentMoveDialogProps = {
  appointment: Appointment | null
  startAt: string
  endAt: string
  pending: boolean
  onClose: () => void
  onConfirm: () => void
}

const dateFormatter = new Intl.DateTimeFormat("ru-RU", {weekday: "long", day: "numeric", month: "long", year: "numeric"})

const formatInterval = (startAt: string, endAt: string) => {
  const start = new Date(startAt)
  return `${dateFormatter.format(start)}, ${startAt.slice(11, 16)}–${endAt.slice(11, 16)}`
}

export const AppointmentMoveDialog = (props: AppointmentMoveDialogProps) => {
  const {appointment, startAt, endAt, pending, onClose, onConfirm} = props
  return (
    <Dialog onOpenChange={(nextOpen) => !nextOpen && !pending && onClose()} open={appointment !== null}>
      <DialogContent className="sm:max-w-lg" showCloseButton={!pending}>
        <DialogHeader>
            <p className="text-[11px] font-semibold uppercase tracking-[0.08em] text-site-muted">Проверка переноса</p>
          <DialogTitle className="text-xl font-semibold tracking-tight text-slate-950">Подтвердить новое время?</DialogTitle>
          <DialogDescription>{appointment?.title ?? "Запись"}</DialogDescription>
        </DialogHeader>

        <div className="grid gap-2 sm:grid-cols-[1fr_auto_1fr] sm:items-center">
          <div className="rounded-xl border border-slate-200 bg-slate-50/70 p-3">
            <p className="text-[11px] font-semibold uppercase tracking-wide text-slate-400">Было</p>
            <p className="mt-1 text-sm font-semibold text-slate-800">{appointment ? formatInterval(appointment.startAt, appointment.endAt) : "—"}</p>
          </div>
          <span aria-hidden="true" className="hidden text-slate-400 sm:block">→</span>
          <div className="rounded-xl border border-blue-200 bg-blue-50/60 p-3">
            <p className="text-[11px] font-semibold uppercase tracking-wide text-blue-600">Станет</p>
            <p className="mt-1 text-sm font-semibold text-blue-900">{formatInterval(startAt, endAt)}</p>
          </div>
        </div>

        <p className="text-xs leading-5 text-slate-500">
          {appointment?.sourceCourseId || appointment?.sourcePlanId || appointment?.sourcePlanDate
            ? "Это сеанс лечебного курса. Сервер повторно проверит обязательные процедуры, последовательность, интервалы, недельные лимиты и период пребывания. При нарушении правил исходное расписание сохранится."
            : "Сервер проверит рабочее время, перерывы, занятость пациента и кабинета. Если новое время конфликтует с другой записью, перенос не сохранится."}
        </p>

        <DialogFooter>
          <Button className="rounded-xl" disabled={pending} onClick={onClose} type="button" variant="outline">Оставить как есть</Button>
          <Button className="rounded-xl bg-blue-600 px-4 font-semibold text-white hover:bg-blue-700" disabled={!appointment || pending} onClick={onConfirm} type="button">
            {pending ? "Сохраняем…" : "Подтвердить перенос"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
