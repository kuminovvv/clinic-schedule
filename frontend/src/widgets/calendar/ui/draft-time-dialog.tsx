import {useState} from "react"
import {Button} from "@/shared/ui/shadcn/button"
import {Input} from "@/shared/ui/shadcn/input"
import {Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle} from "@/shared/ui/shadcn/dialog"
import {isWallTime} from "@/shared/api/draft-placement"
import type {DraftEdit} from "@/shared/api/schedule-draft"
import type {RemainderItem} from "./draft-remainder"
import type {Appointment} from "@/entities/appointment"

export type DraftTimeSelection =
  | {kind: "place"; item: RemainderItem; startAt: string; revision: number}
  | {kind: "move"; appointment: Appointment; startAt: string; revision: number}

type DraftTimeDialogProps = {
  selection: DraftTimeSelection
  isBusy: boolean
  isDisabled: boolean
  onCloseAction: () => void
  onEditAction: (edit: DraftEdit, revision: number) => Promise<boolean>
}

export const DraftTimeDialog = (props: DraftTimeDialogProps) => {
  const {
    selection,
    isBusy,
    isDisabled,
    onCloseAction,
    onEditAction,
  } = props
  const [day, setDay] = useState(selection.startAt.slice(0, 10))
  const [time, setTime] = useState(selection.startAt.slice(11, 16))
  const startAt = day + "T" + time
  const isMove = selection.kind === "move"
  const title = selection.kind === "place" ? `Пациент ${selection.item.patientNumber} · ${selection.item.procedureName}` : selection.appointment.title
  const apply = async () => {
    if (isDisabled || isBusy || !isWallTime(startAt)) return
    const edit: DraftEdit = selection.kind === "place"
      ? {action: "place", patientNumber: selection.item.patientNumber, procedureId: selection.item.procedureId, startAt}
      : {action: "move", appointmentId: selection.appointment.id, startAt}
    if (await onEditAction(edit, selection.revision)) onCloseAction()
  }
  return <Dialog open onOpenChange={open => {if (!open && !isBusy) onCloseAction()}}>
    <DialogContent showCloseButton={!isBusy}>
      <DialogHeader>
        <DialogTitle>{isMove ? "Перенести сеанс" : "Разместить обязательный сеанс"}</DialogTitle>
        <DialogDescription>{title}. Длительность и кабинет определяются назначением и каталогом. Допустимость проверит сервер.</DialogDescription>
      </DialogHeader>
      <form className="space-y-3" onSubmit={event => {event.preventDefault(); void apply()}}>
        <label className="block space-y-1">Дата<Input aria-label="Дата сеанса" type="date" value={day} onChange={event => setDay(event.target.value)} required disabled={isBusy || isDisabled}/></label>
        <label className="block space-y-1">Время начала<Input aria-label="Время начала сеанса" type="time" value={time} onChange={event => setTime(event.target.value)} required disabled={isBusy || isDisabled}/></label>
        <DialogFooter>
          <Button type="button" variant="outline" disabled={isBusy} onClick={onCloseAction}>Отмена</Button>
          <Button type="submit" disabled={isDisabled || isBusy || !isWallTime(startAt)}>{isBusy ? "Проверяем…" : isMove ? "Перенести" : "Разместить"}</Button>
        </DialogFooter>
      </form>
      {selection.kind === "move" && <Button type="button" variant="outline" disabled={isDisabled || isBusy}
        onClick={async () => {if (await onEditAction({action: "remove", appointmentId: selection.appointment.id}, selection.revision)) onCloseAction()}}>Вернуть в обязательный остаток</Button>}
    </DialogContent>
  </Dialog>
}
