import {Button} from "@/shared/ui/shadcn/button"
import {Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle} from "@/shared/ui/shadcn/dialog"
import type {ScheduleDraft} from "@/shared/api/schedule-draft"

export type DraftConfirmation = {kind: "publish" | "discard"; revision: number}

type DraftConfirmDialogProps = {
  confirmation: DraftConfirmation
  draft: ScheduleDraft
  isBusy: boolean
  onCloseAction: () => void
  onConfirmAction: () => void
}

export const DraftConfirmDialog = (props: DraftConfirmDialogProps) => {
  const {
    confirmation,
    draft,
    isBusy,
    onCloseAction,
    onConfirmAction,
  } = props
  const {scheduledCount, unscheduledCount, unscheduledDetails} = draft.result
  const isDiscard = confirmation.kind === "discard"
  const isIncomplete = unscheduledCount > 0
  return <Dialog open onOpenChange={open => {if (!open && !isBusy) onCloseAction()}}>
    <DialogContent className="sm:max-w-md" showCloseButton={!isBusy}>
      <DialogHeader>
        <DialogTitle>{isDiscard ? "Отменить черновик?" : isIncomplete ? "Сохранить неполное расписание?" : "Сохранить расписание?"}</DialogTitle>
        <DialogDescription>{isDiscard
          ? "Черновик и все его изменения будут удалены. Ранее сохранённое расписание останется без изменений."
          : `Будет заменён сохранённый график этого курса. Обязательные сеансы: размещено ${scheduledCount} из ${scheduledCount + unscheduledCount}. Осталось ${unscheduledCount}.`}</DialogDescription>
      </DialogHeader>
      {!isDiscard && isIncomplete && <div className="max-h-56 space-y-1 overflow-y-auto rounded-lg border p-3 text-sm">
        {unscheduledDetails?.map(item => <p key={JSON.stringify([item.patientNumber, item.procedureId])}>Пациент {item.patientNumber} · {item.procedureName} — осталось {item.missingCount}</p>)}
      </div>}
      <DialogFooter>
        <Button type="button" disabled={isBusy} variant="outline" onClick={onCloseAction}>Вернуться</Button>
        <Button type="button" disabled={isBusy || confirmation.revision !== draft.revision || (!isDiscard && draft.stale)}
          variant={isDiscard ? "destructive" : "default"} onClick={onConfirmAction}>
          {isBusy ? "Сохраняем…" : isDiscard ? "Удалить черновик" : isIncomplete ? "Подтвердить неполное сохранение" : "Подтвердить сохранение"}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
}
