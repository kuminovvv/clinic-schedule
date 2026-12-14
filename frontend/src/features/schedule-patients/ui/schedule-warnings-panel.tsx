import {Button} from "@/shared/ui/shadcn/button"
import {Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle} from "@/shared/ui/shadcn/sheet"
import {Cancel01StrokeRoundedIcon} from "@/shared/lib/icons"
import {countScheduleIssues, type GenerationFeedback} from "../model/generation-feedback"
import {ScheduleResultDetails} from "./schedule-result-details"
import {ScheduleIssueGroups} from "./schedule-issue-groups"

type ScheduleWarningsPanelProps = {
  report?: GenerationFeedback
  stale: boolean
  blocked: boolean
  open: boolean
  busy: boolean
  validationWarnings: string[]
  selectedManualAppointmentIds: string[]
  manualSelectionDirty: boolean
  onOpenChangeAction: (open: boolean) => void
  onConfirmAction: () => void
  onManualSelectionChangeAction: (ids: string[]) => void
  onRepreviewAction: () => void
}

export const ScheduleWarningsPanel = (props: ScheduleWarningsPanelProps) => {
  const {
    report,
    stale,
    blocked,
    open,
    busy,
    validationWarnings,
    selectedManualAppointmentIds,
    manualSelectionDirty,
    onOpenChangeAction,
    onConfirmAction,
    onManualSelectionChangeAction,
    onRepreviewAction,
  } = props
  const currentReport = stale ? undefined : report
  const warnings = [...new Set([...validationWarnings, ...(currentReport?.warnings ?? [])])]
  const issueCount = countScheduleIssues(currentReport, warnings)
  const cleanPreview = currentReport?.kind === "confirmation" && issueCount === 0 && !blocked
  const canConfirm = currentReport?.kind === "confirmation" && !validationWarnings.length && !blocked && !manualSelectionDirty
  const canRepreview = (currentReport?.kind === "confirmation" || currentReport?.kind === "incomplete") && currentReport.result?.operation === "replace" &&
    manualSelectionDirty && !validationWarnings.length && !blocked
  const title = currentReport?.title ?? (stale ? "Результат расчёта устарел" : "Проверьте назначения пациентов")
  const description = currentReport?.description ?? (stale
    ? "Назначения или каталог изменились. Запустите расчёт ещё раз, чтобы получить актуальный результат."
    : "Исправьте перечисленные пункты перед расчётом.")
  if (!report && !warnings.length && !open) return null
  return <>
    <Button type="button" variant="outline" className={issueCount > 0 ? "border-amber-300 bg-amber-50 text-amber-900 hover:bg-amber-100" : "text-foreground"} onClick={() => onOpenChangeAction(true)}>
      {issueCount > 0 ? "Проверить предупреждения" : stale ? "Предпросмотр устарел" : "Открыть предпросмотр"} {issueCount > 0 && <span className="ml-1 rounded-full bg-amber-200 px-2 py-0.5 text-xs tabular-nums">{issueCount}</span>}
    </Button>
    <Sheet open={open} onOpenChange={onOpenChangeAction}>
      <SheetContent showCloseButton={false} className="gap-0 data-[side=right]:w-full data-[side=right]:sm:max-w-lg">
        <SheetHeader className="border-b pr-14">
          <p className="text-xs font-medium text-muted-foreground">{cleanPreview ? "Предпросмотр · обязательные сеансы размещены" : stale ? "Проверка расписания · результат устарел" : `Проверка расписания · замечаний: ${issueCount}`}</p>
          <SheetTitle className="text-lg">{title}</SheetTitle>
          <SheetDescription className="whitespace-pre-line">{description}</SheetDescription>
          <Button aria-label="Закрыть панель" className="absolute top-3 right-3" onClick={() => onOpenChangeAction(false)} size="icon-sm" type="button" variant="ghost"><Cancel01StrokeRoundedIcon aria-hidden="true"/></Button>
        </SheetHeader>
        <div className="min-h-0 flex-1 space-y-4 overflow-y-auto p-4">
          {blocked && <p className="rounded-lg border p-3 text-sm text-foreground">Назначения изменились в другом окне. Обновите страницу перед повторным расчётом.</p>}
          {currentReport?.result && <ScheduleResultDetails result={currentReport.result} busy={busy} manualSelectionDirty={manualSelectionDirty} selectedManualAppointmentIds={selectedManualAppointmentIds} onManualSelectionChangeAction={onManualSelectionChangeAction}/>}
          {currentReport?.kind === "incomplete" && <p className="rounded-lg border bg-muted/40 p-3 text-sm text-foreground">Расписание не сохранено. Ранее сохранённый календарь не изменён.</p>}
          {currentReport?.kind === "confirmation" && <p className="rounded-lg border bg-muted/40 p-3 text-sm text-foreground">{manualSelectionDirty ? "Предпросмотр не готов к применению. Пересчитайте его после выбора ручных назначений." : "До подтверждения расписание не сохраняется."}</p>}
          {warnings.length > 0 && <ScheduleIssueGroups warnings={warnings}/>}
          {warnings.length > 0 && <p className="text-xs text-muted-foreground">Изменения медицинских назначений и ограничений согласуйте с ответственным специалистом.</p>}
        </div>
        <SheetFooter className="border-t">
          {canRepreview && <Button disabled={busy} onClick={onRepreviewAction} type="button">{busy ? "Пересчитываем…" : "Пересчитать предпросмотр"}</Button>}
          {canConfirm && <Button disabled={busy} onClick={onConfirmAction} type="button">{busy ? "Составляем…" : "Составить расписание"}</Button>}
          <Button variant="outline" onClick={() => onOpenChangeAction(false)} type="button">{canConfirm ? "Вернуться к назначениям" : "Закрыть"}</Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  </>
}
