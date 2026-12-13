import type {ScheduleReport, UnscheduledDetail} from "@/shared/api/schedule-feedback"

export type GenerationFeedback = {
  kind: "incomplete" | "confirmation" | "validation" | "error"
  title: string
  description: string
  result?: ScheduleReport
  warnings: string[]
}

export type VersionedFeedback = {version: number; identityKey: string; report: GenerationFeedback}

export const isGenerationFeedbackStale = (notice: VersionedFeedback | null, version: number, identityKey: string): boolean =>
  notice !== null && (notice.version !== version || notice.identityKey !== identityKey)

export const warningDetailsHint = 'Подробности — в «Проверить предупреждения».'

export const shortPlanIssue = (issue: string): string => {
  const lines = issue.split("\n")
  const limit = lines.find(line => line.startsWith("Максимум за "))
  const requested = lines.find(line => line.startsWith("Назначено: "))
  const first = lines[0].split(/\.\s+(?=[А-ЯЁ])/)[0].replace(/\.$/, "")
  return [first + ".", requested, limit, warningDetailsHint].filter(Boolean).join("\n")
}

export const countScheduleIssues = (report: GenerationFeedback | undefined, warnings: string[]): number => {
  const missing = report?.result?.unscheduledCount ?? 0
  const remainder = missing > 0 ? Math.max(1, report?.result?.unscheduledDetails?.length ?? 0) : 0
  const general = (report?.kind === "error" || report?.kind === "validation" || report?.result?.selectionRequired) && !remainder && !warnings.length ? 1 : 0
  return warnings.length + remainder + general
}

export const confirmationFeedback = (result: ScheduleReport): GenerationFeedback => {
  const firstSchedule = result.preservedCount === 0 && result.removedCount === 0
  return {
    kind: "confirmation",
    title: result.selectionRequired ? "Конфликт ручных назначений" : firstSchedule ? "Предпросмотр нового расписания" : "Предпросмотр расписания",
    description: result.selectionRequired
      ? "Измените выбор сохраняемых ручных назначений и повторите расчёт."
      : firstSchedule ? "Проверьте рассчитанные сеансы перед сохранением." : "Проверьте, какие записи будут добавлены, сохранены и заменены.",
    result,
    warnings: result.warnings ?? [],
  }
}

export const incompleteFeedback = (result: ScheduleReport): GenerationFeedback => ({
  kind: "incomplete",
  title: result.selectionRequired ? "Конфликт ручных назначений" : result.searchStatus === "infeasible" ? "Полный график невозможен" : "Не найден полный график",
  description: result.selectionRequired ? "Измените выбор сохраняемых ручных назначений и повторите расчёт." : result.searchStatus === "infeasible"
    ? "Полный график невозможен при текущих ограничениях."
    : "Поиск завершился без полного решения. Невозможность не доказана.",
  result,
  warnings: result.warnings ?? [],
})

export const groupUnscheduledDetails = (details: UnscheduledDetail[]) => {
  const groups = new Map<number, UnscheduledDetail[]>()
  for (const detail of details) {
    const items = groups.get(detail.patientNumber) ?? []
    items.push(detail)
    groups.set(detail.patientNumber, items)
  }
  return [...groups].sort(([a], [b]) => a - b).map(([patientNumber, items]) => ({
    patientNumber, items, missingCount: items.reduce((sum, item) => sum + item.missingCount, 0),
  }))
}

export const groupPatientWarnings = (warnings: string[]) => {
  const groups = new Map<number, string[]>()
  const other: string[] = []
  for (const warning of warnings) {
    const match = warning.match(/^Пациент (\d+):\s*([\s\S]+)$/)
    if (!match) { other.push(warning); continue }
    const patient = Number(match[1])
    const items = groups.get(patient) ?? []
    items.push(match[2])
    groups.set(patient, items)
  }
  return {other, patients: [...groups].sort(([a], [b]) => a - b)}
}
