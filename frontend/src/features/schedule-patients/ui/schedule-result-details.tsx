import type {ScheduleReport} from "@/shared/api/schedule-feedback"
import {groupUnscheduledDetails} from "../model/generation-feedback"
import {SchedulePatientRemainder} from "./schedule-patient-remainder"

type ScheduleResultDetailsProps = {result: ScheduleReport}

export const ScheduleResultDetails = (props: ScheduleResultDetailsProps) => {
  const {result} = props
  const {
    scheduledCount,
    unscheduledCount,
    optionalRequestedCount,
    optionalScheduledCount,
    optionalSkippedCount,
  } = result
  const groups = groupUnscheduledDetails(result.unscheduledDetails ?? [])
  const detailedCount = groups.reduce((sum, group) => sum + group.missingCount, 0)
  return <section aria-label="Итог расчёта" className="space-y-4">
    <div className="rounded-xl border p-3 space-y-2">
      <h3 className="font-medium text-foreground">Обязательные сеансы</h3>
      <p className="text-sm text-muted-foreground">{scheduledCount === undefined ? "Количество размещённых не указано" : <>Размещено <strong className="text-foreground tabular-nums">{scheduledCount} из {scheduledCount + unscheduledCount}</strong></>}</p>
      <p className="text-sm text-muted-foreground">Не размещено: <strong className="text-foreground tabular-nums">{unscheduledCount}</strong></p>
      {scheduledCount !== undefined && scheduledCount + unscheduledCount > 0 && <progress aria-label="Размещённые обязательные сеансы" className="h-2 w-full accent-primary" value={scheduledCount} max={scheduledCount + unscheduledCount}/>}
    </div>
    {optionalRequestedCount !== undefined && <div className="rounded-xl border p-3 text-sm space-y-1">
      <h3 className="font-medium text-foreground">Дополнительные сеансы</h3>
      {unscheduledCount > 0 ? <p className="text-muted-foreground">Назначено до {optionalRequestedCount}. Не рассчитывались: сначала требуется полный обязательный график.</p>
        : <p className="text-muted-foreground">Размещено {optionalScheduledCount ?? 0}, пропущено {optionalSkippedCount ?? 0}.</p>}
    </div>}
    {result.searchStatus === "infeasible" && result.infeasibilityProof && <section className="space-y-1">
      <h3 className="font-medium text-foreground">Доказанное ограничение</h3>
      <p className="whitespace-pre-line rounded-lg border p-3 text-sm leading-relaxed text-foreground">{result.infeasibilityProof}</p>
    </section>}
    {unscheduledCount > 0 && <section aria-label="Неразмещённые обязательные процедуры" className="space-y-2">
      <h3 className="font-medium text-foreground">Неразмещённые процедуры {groups.length > 0 && `· пациентов: ${groups.length}`}</h3>
      {detailedCount !== unscheduledCount && <p className="text-sm text-muted-foreground">Подробности получены не для всех сеансов или не совпадают с итогом. Ориентируйтесь на общий счётчик.</p>}
      {groups.map(group => <SchedulePatientRemainder key={group.patientNumber} patientNumber={group.patientNumber} items={group.items} missingCount={group.missingCount}/>)}
      <p className="text-xs text-muted-foreground">Медицинские назначения, длительность и частоту процедур изменяйте только после согласования.</p>
    </section>}
  </section>
}
