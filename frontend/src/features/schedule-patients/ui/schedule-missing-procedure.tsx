import type {UnscheduledDetail} from "@/shared/api/schedule-feedback"

type ScheduleMissingProcedureProps = {item: UnscheduledDetail}

export const ScheduleMissingProcedure = (props: ScheduleMissingProcedureProps) => {
  const {item} = props
  return <article className="space-y-1 text-sm">
    <h4 className="font-medium text-foreground">{item.procedureName}</h4>
    <p className="text-muted-foreground">Назначено {item.requestedCount} · размещено {item.requestedCount - item.missingCount} · <strong className="text-foreground">не размещено {item.missingCount}</strong></p>
    <p className="text-foreground">{item.reasonCode === "capacity" ? "Результат поиска: " : "Ограничение: "}{item.reason || "Точная причина не установлена."}</p>
    {item.recommendation && <p className="text-muted-foreground">Что проверить: {item.recommendation}</p>}
  </article>
}
