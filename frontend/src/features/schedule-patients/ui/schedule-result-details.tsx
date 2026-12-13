import type {ScheduleReport} from "@/shared/api/schedule-feedback"
import {groupUnscheduledDetails} from "../model/generation-feedback"
import {SchedulePatientRemainder} from "./schedule-patient-remainder"

type ScheduleResultDetailsProps = {
  result: ScheduleReport
  busy: boolean
  manualSelectionDirty: boolean
  selectedManualAppointmentIds: string[]
  onManualSelectionChangeAction: (ids: string[]) => void
}

export const ScheduleResultDetails = (props: ScheduleResultDetailsProps) => {
  const {result, busy, manualSelectionDirty, selectedManualAppointmentIds, onManualSelectionChangeAction} = props
  const selectedManualSet = new Set(selectedManualAppointmentIds)
  const {
    scheduledCount,
    unscheduledCount,
    optionalRequestedCount,
    optionalScheduledCount,
    optionalSkippedCount,
  } = result
  const groups = groupUnscheduledDetails(result.unscheduledDetails ?? [])
  const detailedCount = groups.reduce((sum, group) => sum + group.missingCount, 0)
  const hasManualSelection = result.operation === "replace" && (result.selectableAppointments?.length ?? 0) > 0
  const canShowDiff = !manualSelectionDirty && unscheduledCount === 0
  const appointmentLabel = (item: NonNullable<ScheduleReport["appointments"]>[number]) => item.patientNumber && !item.title.startsWith(`Пациент ${item.patientNumber} ·`) ? `Пациент ${item.patientNumber} · ${item.title}` : item.title
  const slotLabel = (startAt: string, endAt: string) => `${startAt.replace("T", " ")}–${endAt.slice(11, 16)}`
  const renderAppointments = (items: NonNullable<ScheduleReport["appointments"]>, label: string) => items.length > 0 && <details className="rounded-lg border p-3">
    <summary className="cursor-pointer text-sm font-medium">{label} · {items.length}</summary>
    <ul className="mt-3 max-h-64 space-y-2 overflow-y-auto text-sm">
      {items.map(item => <li key={item.id} className="flex flex-wrap justify-between gap-x-3 gap-y-1 border-b pb-2 last:border-0">
        <span className="min-w-0 flex-1">{appointmentLabel(item)}</span>
        <span className="shrink-0 text-muted-foreground tabular-nums">{slotLabel(item.startAt, item.endAt)}{item.room ? ` · ${item.room}` : ""}</span>
      </li>)}
    </ul>
  </details>
  return <section aria-label="Итог расчёта" className="space-y-4">
    {result.operation && (canShowDiff || hasManualSelection) && <section aria-label="Предпросмотр изменений расписания" className="space-y-3 rounded-xl border bg-muted/30 p-3">
      <h3 className="font-medium text-foreground">{canShowDiff ? "Предпросмотр изменений" : "Выбор сохраняемых назначений"}</h3>
      {canShowDiff && <div className="grid grid-cols-3 gap-3 text-sm">
        <div><p className="text-muted-foreground">Добавить</p><p className="text-lg font-semibold tabular-nums">{result.addedCount ?? result.appointments?.length ?? 0}</p></div>
        <div><p className="text-muted-foreground">Сохранить</p><p className="text-lg font-semibold tabular-nums">{result.preservedCount ?? result.preservedAppointments?.length ?? 0}</p></div>
        <div><p className="text-muted-foreground">Удалить</p><p className="text-lg font-semibold tabular-nums">{result.removedCount ?? result.removedAppointments?.length ?? 0}</p></div>
      </div>}
      {hasManualSelection && <section className="space-y-2 rounded-lg border bg-background p-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h4 className="text-sm font-medium">Ручные назначения · выбрано для сохранения {selectedManualSet.size} из {result.selectableAppointments?.length ?? 0}</h4>
          <div className="flex gap-2 text-xs">
            <button type="button" disabled={busy} className="text-primary underline underline-offset-2 disabled:opacity-50" onClick={() => onManualSelectionChangeAction((result.selectableAppointments ?? []).map(item => item.id))}>Выбрать все</button>
            <button type="button" disabled={busy} className="text-primary underline underline-offset-2 disabled:opacity-50" onClick={() => onManualSelectionChangeAction([])}>Снять все</button>
          </div>
        </div>
        {result.selectionRequired && <p role="alert" className="text-xs text-amber-700">Не удалось сохранить текущий набор ручных сеансов: {result.selectionConflict || "обнаружен конфликт с новым расписанием"} Снимите отметку у конфликтующих сеансов и пересчитайте предпросмотр.</p>}
        <p className="text-xs text-muted-foreground">Снятые отметки разрешают планировщику удалить эти записи и заново разместить соответствующие сеансы.</p>
        <div className="max-h-64 space-y-2 overflow-y-auto pr-1">
          {(result.selectableAppointments ?? []).map(item => <label key={item.id} className="flex cursor-pointer items-start gap-3 rounded-lg border p-2 text-sm hover:bg-muted/40">
            <input
              type="checkbox"
              disabled={busy}
              checked={selectedManualSet.has(item.id)}
              onChange={event => onManualSelectionChangeAction(event.target.checked
                ? [...selectedManualAppointmentIds, item.id]
                : selectedManualAppointmentIds.filter(id => id !== item.id))}
              className="mt-1 size-4 shrink-0 accent-primary"
            />
            <span className="min-w-0 flex-1">
              <span className="block font-medium">{appointmentLabel(item)}</span>
              <span className="block text-xs text-muted-foreground tabular-nums">{slotLabel(item.startAt, item.endAt)}{item.room ? ` · ${item.room}` : ""}</span>
            </span>
          </label>)}
        </div>
        {manualSelectionDirty && <p role="status" className="text-xs text-muted-foreground">После изменения выбора нажмите «Пересчитать предпросмотр». Применить старый расчёт нельзя.</p>}
      </section>}
      {canShowDiff && renderAppointments(result.appointments ?? [], "Новые сеансы")}
      {canShowDiff && renderAppointments(result.preservedAppointments ?? [], "Сохраняемые записи")}
      {canShowDiff && renderAppointments(result.removedAppointments ?? [], "Записи, которые будут удалены")}
    </section>}
    {!manualSelectionDirty && <div className="rounded-xl border p-3 space-y-2">
      <h3 className="font-medium text-foreground">Обязательные сеансы</h3>
      <p className="text-sm text-muted-foreground">{scheduledCount === undefined ? "Количество размещённых не указано" : <>Размещено <strong className="text-foreground tabular-nums">{scheduledCount} из {scheduledCount + unscheduledCount}</strong></>}</p>
      <p className="text-sm text-muted-foreground">{unscheduledCount === 0 ? "Все обязательные сеансы размещены." : <>Не размещено: <strong className="text-foreground tabular-nums">{unscheduledCount}</strong></>}</p>
      {scheduledCount !== undefined && scheduledCount + unscheduledCount > 0 && <progress aria-label="Размещённые обязательные сеансы" className="h-2 w-full accent-primary" value={scheduledCount} max={scheduledCount + unscheduledCount}/>}
    </div>}
    {!manualSelectionDirty && optionalRequestedCount !== undefined && optionalRequestedCount > 0 && <div className="rounded-xl border p-3 text-sm space-y-1">
      <h3 className="font-medium text-foreground">Дополнительные сеансы</h3>
      {unscheduledCount > 0 ? <p className="text-muted-foreground">Назначено до {optionalRequestedCount}. Не рассчитывались: сначала требуется полный обязательный график.</p>
        : <><p className="text-muted-foreground">Размещено <strong className="text-foreground tabular-nums">{optionalScheduledCount ?? 0} из {optionalRequestedCount}</strong>.</p>{(optionalSkippedCount ?? 0) > 0 && <p className="text-muted-foreground">Не размещено: {optionalSkippedCount}. Дополнительные сеансы заполняют доступные окна между обязательными процедурами пациента с учётом ограничений. Их отсутствие не блокирует сохранение.</p>}</>}
    </div>}
    {!manualSelectionDirty && result.searchStatus === "infeasible" && result.infeasibilityProof && <section className="space-y-1">
      <h3 className="font-medium text-foreground">Доказанное ограничение</h3>
      <p className="whitespace-pre-line rounded-lg border p-3 text-sm leading-relaxed text-foreground">{result.infeasibilityProof}</p>
    </section>}
    {!manualSelectionDirty && unscheduledCount > 0 && <section aria-label="Неразмещённые обязательные процедуры" className="space-y-2">
      <h3 className="font-medium text-foreground">Неразмещённые процедуры {groups.length > 0 && `· пациентов: ${groups.length}`}</h3>
      {detailedCount !== unscheduledCount && <p className="text-sm text-muted-foreground">Подробности получены не для всех сеансов или не совпадают с итогом. Ориентируйтесь на общий счётчик.</p>}
      {groups.map(group => <SchedulePatientRemainder key={group.patientNumber} patientNumber={group.patientNumber} items={group.items} missingCount={group.missingCount}/>)}
      <p className="text-xs text-muted-foreground">Медицинские назначения, длительность и частоту процедур изменяйте только после согласования.</p>
    </section>}
  </section>
}
