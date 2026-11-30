import type {ScheduleReport, UnscheduledDetail} from "@/shared/api/schedule-feedback"

export type GenerationFeedback = {
  kind: "incomplete" | "confirmation" | "validation" | "error"
  title: string
  description: string
  result?: ScheduleReport
  warnings: string[]
}

export type VersionedFeedback = {version: string; report: GenerationFeedback}

export const incompleteFeedback = (result: ScheduleReport): GenerationFeedback => ({
  kind: "incomplete",
  title: result.searchStatus === "infeasible" ? "Полный график невозможен" : "Не найден полный график",
  description: result.searchStatus === "infeasible"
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
