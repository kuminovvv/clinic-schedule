import {Button} from "@/shared/ui/shadcn/button"
import {Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle} from "@/shared/ui/shadcn/dialog"
import type {SlotPreview} from "./calendar-types"

const dateLabel = (value?: string) => value
    ? new Intl.DateTimeFormat("ru-RU", {day: "numeric", month: "long", year: "numeric"}).format(new Date(`${value}T00:00`))
    : ""

type AdditionalSessionConfirmationDialogProps = {
    slot: SlotPreview | null
    onCancel: () => void
    onConfirm: () => void
}

export const AdditionalSessionConfirmationDialog = (props: AdditionalSessionConfirmationDialogProps) => {
    const {slot, onCancel, onConfirm} = props
    const open = slot !== null
    return <Dialog onOpenChange={nextOpen => !nextOpen && onCancel()} open={open}>
        <DialogContent data-testid="additional-session-confirmation" className="sm:max-w-md">
            <DialogHeader>
                <DialogTitle>Сеанс за пределами курса</DialogTitle>
                <DialogDescription>
                    Выбранное окно — {dateLabel(slot?.startAt.slice(0, 10))}. Период лечения: {dateLabel(slot?.arrivalDate)} — {dateLabel(slot?.departureDate)}.
                    Добавить этот сеанс как дополнительный к выбранному курсу? Даты лечения и плановые назначения не изменятся.
                </DialogDescription>
            </DialogHeader>
            <DialogFooter>
                <Button onClick={onCancel} type="button" variant="outline">Отмена</Button>
                <Button data-testid="additional-session-confirm" onClick={onConfirm} type="button">Добавить сеанс</Button>
            </DialogFooter>
        </DialogContent>
    </Dialog>
}
