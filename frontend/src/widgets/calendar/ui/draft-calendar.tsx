import {useRef, useState} from "react"
import Link from "next/link"
import type {CalendarSettings} from "@/entities/calendar-settings"
import type {Procedure} from "@/entities/procedure"
import type {Appointment} from "@/entities/appointment"
import type {ScheduleDraft} from "@/shared/api/schedule-draft"
import {addDays, formatDateKey, formatDateTimeLocal} from "@/shared/lib/calendar-date"
import {usePageDrivenScroll} from "@/shared/lib/hooks/use-page-driven-scroll"
import {notify} from "@/shared/lib/notifications"
import {Button} from "@/shared/ui/shadcn/button"
import {composeDraftCalendar} from "../model/draft-calendar-view"
import {useDraftWeek} from "../model/use-draft-week"
import type {useScheduleDraft} from "../model/use-schedule-draft"
import {WeekGrid} from "./week-grid"
import {CalendarToolbar} from "./calendar-toolbar"
import {DraftRemainder, remainderKey, type RemainderItem} from "./draft-remainder"
import {DraftTimeDialog, type DraftTimeSelection} from "./draft-time-dialog"
import {DraftConfirmDialog, type DraftConfirmation} from "./draft-confirm-dialog"

type DraftCalendarProps = {
  draft: ScheduleDraft
  settings: CalendarSettings
  procedures: Procedure[]
  controller: ReturnType<typeof useScheduleDraft>
}

export const DraftCalendar = (props: DraftCalendarProps) => {
  const {
    draft,
    settings,
    procedures,
    controller,
  } = props
  const {isBusy, edit, publish, discard, reload} = controller
  const [date, setDate] = useState(() => new Date(draft.date + "T00:00"))
  const [selectedDay, setSelectedDay] = useState(date)
  const [patient, setPatient] = useState<number | null>(null)
  const [selection, setSelection] = useState<DraftTimeSelection | null>(null)
  const [confirmation, setConfirmation] = useState<DraftConfirmation | null>(null)
  const dragging = useRef<{key: string; revision: number} | null>(null)
  const week = useDraftWeek(date, draft.revision)
  const {trackRef, panelRef, viewportRef, contentRef, panelStyle} = usePageDrivenScroll({topOffset: 64, bottomGap: 16})
  const result = draft.result
  const items = (result.unscheduledDetails ?? []).filter((item): item is RemainderItem => Boolean(item.procedureId))
  const isDisabled = isBusy || draft.stale || !week.appointments
  const appointments = composeDraftCalendar(draft, week.appointments ?? [])
  const editableIds = new Set(result.appointments.filter(item => !item.optional).map(item => item.id))
  const canEdit = (appointment: Appointment) => editableIds.has(appointment.id)
  const patientNumbers = [...new Set([...items.map(item => item.patientNumber), ...appointments.filter(item => item.sourcePlanDate === draft.date).flatMap(item => item.patientNumber ? [item.patientNumber] : [])])].sort((a,b) => a-b)
  const visible = patient === null ? appointments : appointments.filter(item => item.sourcePlanDate !== draft.date || item.patientNumber === patient || !item.patientNumber)
  const relaxing = new Set(procedures.filter(item => item.isRelaxing).map(item => item.id))
  const selectRemainder = (item: RemainderItem, startAt = selectedDay.getHours() || selectedDay.getMinutes() ? formatDateTimeLocal(selectedDay) : formatDateKey(selectedDay) + "T09:00") => {
    if (!isDisabled) setSelection({kind: "place", item, startAt, revision: draft.revision})
  }
  const selectAppointment = (appointment: Appointment) => {
    if (!canEdit(appointment)) {
      notify.info("Запись только для просмотра", appointment.optional ? "Дополнительные сеансы рассчитываются автоматически; защищённые записи остаются неизменными." : "Эта запись относится к сохранённому календарю и защищена в режиме черновика.")
      return
    }
    const current = result.appointments.find(item => item.id === appointment.id)
    if (!isDisabled && current) setSelection({kind: "move", appointment: current, startAt: current.startAt, revision: draft.revision})
  }
  const selectTime = (start: Date) => {
    setSelectedDay(start)
    if (!isDisabled) {
      notify.info("Выбрано время " + formatDateTimeLocal(start).slice(11), "Нажмите «Выбрать время» на карточке обязательного остатка.")
    }
  }
  const moveWeek = (offset: number) => {
    setDate(value => addDays(value, offset * 7))
    setSelectedDay(value => addDays(value, offset * 7))
  }
  const closeConfirmation = () => setConfirmation(null)
  const confirm = async () => {
    if (!confirmation || confirmation.revision !== draft.revision) return
    if (confirmation.kind === "discard") await discard(confirmation.revision)
    else await publish(result.unscheduledCount > 0, confirmation.revision)
    closeConfirmation()
  }
  return <>
    <div className="container mx-auto mb-4 w-full" ref={trackRef}>
      <main ref={panelRef} style={panelStyle} className="sticky flex min-h-0 flex-col gap-2 overflow-hidden rounded-xl bg-background p-2 text-foreground">
        <header className="shrink-0 space-y-2 rounded-xl border p-3">
          <div className="flex flex-wrap items-start justify-between gap-2">
            <div>
              <h1 className="font-semibold">Черновик расписания · {draft.date.split("-").reverse().join(".")}</h1>
              <p className="text-sm">Обязательные: <strong>{result.scheduledCount} из {result.scheduledCount + result.unscheduledCount}</strong> · Осталось: <strong>{result.unscheduledCount}</strong></p>
              <p role="status" className="text-xs text-muted-foreground">{isBusy ? "Проверяем и сохраняем на сервере…" : draft.stale ? "Черновик устарел" : "Черновик сохранён на сервере. Основное расписание не изменено."}</p>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <Button variant="outline" type="button" disabled={isBusy} onClick={() => setConfirmation({kind: "discard", revision: draft.revision})}>Отменить черновик</Button>
              <Button type="button" disabled={isDisabled} onClick={() => setConfirmation({kind: "publish", revision: draft.revision})}>Сохранить расписание</Button>
              {!isBusy && <Link href={"/?date=" + draft.date} prefetch={false} className="text-sm underline">В календарь</Link>}
            </div>
          </div>
          {draft.stale && <p role="alert" className="text-sm text-destructive">Назначения, настройки или занятость изменились. Редактирование и сохранение заблокированы. Отмените черновик и выполните новый расчёт.</p>}
          {draft.stale && !isBusy && <Link href={"/schedule/patients?date=" + draft.date} className="text-sm underline">Открыть назначения</Link>}
          {!draft.stale && <p className="text-xs text-muted-foreground">{result.unscheduledCount ? "Дополнительные сеансы будут рассчитаны после размещения всех обязательных. Прежние защищённые дополнительные записи показаны только для просмотра и не входят в остаток." : `Дополнительные: размещено ${result.optionalScheduledCount}, пропущено ${result.optionalSkippedCount}. При сохранении они могут быть пересчитаны без изменения обязательных.`}</p>}
          {result.searchStatus === "infeasible" && <p className="text-xs text-muted-foreground">Полный график невозможен при текущих ограничениях: {result.infeasibilityProof}</p>}
          {result.warnings.length > 0 && <details className="text-xs"><summary className="cursor-pointer">Предупреждения · {result.warnings.length}</summary>
            <div className="max-h-24 space-y-1 overflow-y-auto pt-1">{result.warnings.map((warning,index) => <p key={index}>{warning}</p>)}</div>
          </details>}
        </header>
        <div className="min-h-0 flex-1 grid grid-rows-[minmax(0,1fr)_minmax(7rem,30%)] gap-2 lg:grid-cols-[minmax(0,1fr)_17rem] lg:grid-rows-1">
          <section className="flex min-h-0 min-w-0 flex-col overflow-hidden rounded-xl border bg-background">
            <CalendarToolbar date={date} onMoveWeek={moveWeek} onToday={() => {const today = new Date();setDate(today);setSelectedDay(today)}} patientNumbers={patientNumbers} selectedPatientNumber={patient} onSelectPatient={setPatient}/>
            {week.hasError && <p className="p-2 text-sm" role="alert">Не удалось загрузить занятость недели. <Button type="button" size="sm" variant="outline" onClick={week.retry}>Повторить</Button></p>}
            {week.isLoading && <p className="px-3 text-xs" role="status">Загружаем занятость недели…</p>}
            <div id="calendar-appointments-panel" className="min-h-0 flex-1">
              <WeekGrid date={date} selectedDay={selectedDay} appointments={visible} currentTime={null}
                relaxingProcedureIds={relaxing} onSelectDay={setSelectedDay} onSelectAppointment={selectAppointment}
                onAssignProcedure={() => undefined} onSelectTime={selectTime}
                onMoveAppointment={(id, start) => {if (!isDisabled && editableIds.has(id)) void edit({action: "move", appointmentId: id, startAt: formatDateTimeLocal(start)}, draft.revision)}}
                onInvalidSelection={message => notify.warning("Не удалось выбрать время", message)}
                timeStepMinutes={settings.timeStepMinutes} displayStartHour={settings.displayStartHour} displayEndHour={settings.displayEndHour} workWeek={settings.workWeek} viewportRef={viewportRef} contentRef={contentRef}
                draftMode={{canEdit, isBusy: isDisabled, onDropRemainder: (key, start) => {
                  const active = dragging.current
                  dragging.current = null
                  const item = items.find(value => remainderKey(value) === key)
                  if (!isDisabled && active?.key === key && active.revision === draft.revision && item) {
                    void edit({action: "place", patientNumber: item.patientNumber, procedureId: item.procedureId, startAt: formatDateTimeLocal(start)}, draft.revision)
                  }
                }}}/>
            </div>
          </section>
          <DraftRemainder items={items} procedures={procedures} isDisabled={isDisabled} onSelectAction={selectRemainder}
            onDragStartAction={key => {dragging.current = {key, revision: draft.revision}}} onDragEndAction={() => {dragging.current = null}}/>
        </div>
        {draft.stale && <Button variant="outline" type="button" disabled={isBusy} onClick={() => void reload()}>Проверить актуальность</Button>}
      </main>
    </div>
    {selection && selection.revision === draft.revision && <DraftTimeDialog selection={selection} isBusy={isBusy} isDisabled={isDisabled}
      onCloseAction={() => setSelection(null)} onEditAction={edit}/>}
    {confirmation && confirmation.revision === draft.revision && <DraftConfirmDialog confirmation={confirmation} draft={draft} isBusy={isBusy}
      onCloseAction={closeConfirmation} onConfirmAction={() => void confirm()}/>}
  </>
}
