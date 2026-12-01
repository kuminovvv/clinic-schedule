import type {Procedure} from "@/entities/procedure"
import type {UnscheduledDetail} from "@/shared/api/schedule-feedback"
import {Button} from "@/shared/ui/shadcn/button"
import {getPatientColorStyle} from "./patient-colors"

export type RemainderItem = UnscheduledDetail & {procedureId: string}
export const remainderKey = (item: RemainderItem) => JSON.stringify([item.patientNumber, item.procedureId])

type DraftRemainderProps = {
  items: RemainderItem[]
  procedures: Procedure[]
  isDisabled: boolean
  onSelectAction: (item: RemainderItem) => void
  onDragStartAction: (key: string) => void
  onDragEndAction: () => void
}

export const DraftRemainder = (props: DraftRemainderProps) => {
  const {
    items,
    procedures,
    isDisabled,
    onSelectAction,
    onDragStartAction,
    onDragEndAction,
  } = props
  return <aside aria-label="Обязательный остаток" className="flex min-h-0 flex-col gap-3 rounded-xl border bg-background p-3 text-foreground">
    <div>
      <h2 className="font-semibold">Осталось разместить · {items.reduce((sum, item) => sum + item.missingCount, 0)}</h2>
      <p className="text-xs text-muted-foreground">Перетащите карточку на время в календаре или выберите точную дату и время. Каждое действие размещает один сеанс.</p>
    </div>
    {!items.length && <p role="status" className="text-sm">Все обязательные сеансы размещены.</p>}
    <div className="min-h-0 space-y-2 overflow-y-auto">
      {items.map(item => {
        const procedure = procedures.find(entry => entry.id === item.procedureId)
        const key = remainderKey(item)
        return <div key={key} data-draft-remainder={key}
          draggable={!isDisabled}
          onDragStart={event => {
            if (isDisabled) {event.preventDefault(); return}
            event.dataTransfer.setData("application/x-clinic-draft-remainder", key)
            event.dataTransfer.effectAllowed = "move"
            onDragStartAction(key)
          }}
          onDragEnd={onDragEndAction}
          className="rounded-lg border border-black/10 p-2 text-slate-950"
          style={getPatientColorStyle(item.patientNumber)}>
          <div className="flex items-start justify-between gap-2">
            <div className="min-w-0">
              <p className="text-xs font-medium">Пациент {item.patientNumber}</p>
              <p className="break-words text-sm font-semibold">{item.procedureName}</p>
              {procedure && <p className="text-xs">{procedure.durationMinutes + procedure.preparationMinutes} мин с подготовкой{procedure.room ? ` · Каб. ${procedure.room}` : ""}</p>}
            </div>
            <span className="rounded-full bg-white/70 px-2 text-sm tabular-nums">×{item.missingCount}</span>
          </div>
          <Button className="mt-2 w-full bg-white/80 text-slate-950 hover:bg-white" size="sm" variant="outline" type="button" disabled={isDisabled} onClick={() => onSelectAction(item)}>Выбрать время</Button>
        </div>
      })}
    </div>
  </aside>
}
